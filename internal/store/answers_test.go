package store

import (
	"reflect"
	"testing"
	"time"
)

// Raters see their own answers again, newest first, and nobody else's.
func TestAnswers(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		f.AddItems(ctx, d.ID, []Item{item(1), item(2), item(3)})
		must(t, f.SetLabel(ctx, d.ID, 42, 1, 7, "low", t0))
		must(t, f.Skip(ctx, d.ID, 42, 2, 7, t0.Add(time.Minute), ""))
		must(t, f.SetLabel(ctx, d.ID, 42, 3, 8, "high", t0))
		got, err := f.Answers(ctx, d.ID, 7)
		must(t, err)
		want := []Answer{
			{ProjectID: 42, MRIID: 2, MergeSHA: "abcdef1", Skipped: true, At: t0.Add(time.Minute)},
			{ProjectID: 42, MRIID: 1, MergeSHA: "abcdef1", Key: "low", At: t0},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("answers = %+v, want %+v", got, want)
		}
	})
}

// Taking back a label leaves a skip alone, and the reverse: the page may be
// showing an answer that has since changed in another tab.
func TestTakingBackAnAnswer(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		f.AddItems(ctx, d.ID, []Item{item(1), item(2)})
		must(t, f.SetLabel(ctx, d.ID, 42, 1, 7, "low", t0))
		must(t, f.Skip(ctx, d.ID, 42, 2, 7, t0, ""))
		must(t, f.SetLabel(ctx, d.ID, 42, 1, 8, "low", t0))
		left := func() (out []int64) {
			t.Helper()
			answers, err := f.Answers(ctx, d.ID, 7)
			must(t, err)
			for _, a := range answers {
				out = append(out, a.MRIID)
			}
			return out
		}
		must(t, f.DeleteSkip(ctx, d.ID, 42, 1, 7))
		must(t, f.DeleteLabel(ctx, d.ID, 42, 2, 7))
		if got := left(); !eq(got, []int64{1, 2}) {
			t.Errorf("answers left = %v, want both", got)
		}
		must(t, f.DeleteLabel(ctx, d.ID, 42, 1, 7))
		if got := left(); !eq(got, []int64{2}) {
			t.Errorf("answers left = %v, want the skip", got)
		}
		must(t, f.DeleteSkip(ctx, d.ID, 42, 2, 7))
		if got := left(); len(got) != 0 {
			t.Errorf("answers left = %v, want none", got)
		}
		if others, err := f.Answers(ctx, d.ID, 8); err != nil || len(others) != 1 {
			t.Errorf("the other rater's answers = %v, %v, want their label", others, err)
		}
	})
}

// The report lists every MR, also those nobody has got to.
func TestReport(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		f.AddItems(ctx, d.ID, []Item{item(3), item(1), item(2)})
		must(t, f.SetLabel(ctx, d.ID, 42, 1, 7, "low", t0))
		must(t, f.SetLabel(ctx, d.ID, 42, 1, 8, "high", t0))
		must(t, f.Skip(ctx, d.ID, 42, 1, 9, t0, ""))
		must(t, f.Skip(ctx, d.ID, 42, 2, 7, t0, SkipNoAccess))
		got, err := f.Report(ctx, d.ID)
		must(t, err)
		want := Report{
			Items: 3,
			Raters: []RaterProgress{
				{RaterID: 7, Labeled: 1, Skipped: 1},
				{RaterID: 8, Labeled: 1},
				{RaterID: 9, Skipped: 1},
			},
			MRs: []MRProgress{ // in the order they were added
				{ProjectID: 42, MRIID: 3, MergeSHA: "abcdef1"},
				{ProjectID: 42, MRIID: 1, MergeSHA: "abcdef1", Labels: 2, Skips: 1},
				{ProjectID: 42, MRIID: 2, MergeSHA: "abcdef1", Skips: 1, NoAccess: 1},
			},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("report = %+v, want %+v", got, want)
		}
	})
}
