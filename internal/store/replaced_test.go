package store

import (
	"testing"
	"time"
)

// A changed or taken-back answer is kept, with when and how it was replaced,
// for the export's history. The plain export still has current answers only.
func TestReplacedAnswersAreKept(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		s.AddItems(ctx, d.ID, []Item{item(1)})
		at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
		must(t, s.SetLabel(ctx, d.ID, 42, 1, 3, "low", at(0)))
		must(t, s.SetLabel(ctx, d.ID, 42, 1, 3, "low", at(1)))  // the same key again: no change
		must(t, s.SetLabel(ctx, d.ID, 42, 1, 3, "high", at(2))) // relabel
		must(t, s.Skip(ctx, d.ID, 42, 1, 3, at(3), ""))         // label to skip
		must(t, s.Skip(ctx, d.ID, 42, 1, 3, at(4), ""))         // skipping twice: no change
		must(t, s.DeleteSkip(ctx, d.ID, 42, 1, 3, at(5)))       // taken back
		must(t, s.SetLabel(ctx, d.ID, 42, 1, 3, "medium", at(6)))
		must(t, s.DeleteLabel(ctx, d.ID, 42, 1, 9, at(7))) // nothing to take back

		var current, all []ExportRow
		must(t, s.ExportRows(ctx, d.ID, func(r ExportRow) error { current = append(current, r); return nil }))
		if len(current) != 1 || current[0].Key != "medium" || current[0].ReplacedAt != nil {
			t.Fatalf("current = %+v", current)
		}
		must(t, s.ExportHistory(ctx, d.ID, func(r ExportRow) error { all = append(all, r); return nil }))
		type row struct {
			key      string
			skipped  bool
			replaced time.Time
			by       string
		}
		want := []row{
			{"low", false, at(2), "label"},
			{"high", false, at(3), "skip"},
			{"", true, at(5), "take_back"},
			{"medium", false, time.Time{}, ""},
		}
		if len(all) != len(want) {
			t.Fatalf("history = %+v", all)
		}
		for i, w := range want {
			r := all[i]
			var replaced time.Time
			if r.ReplacedAt != nil {
				replaced = *r.ReplacedAt
			}
			if r.Key != w.key || r.Skipped != w.skipped || !replaced.Equal(w.replaced) || r.ReplacedBy != w.by || r.RaterID != 3 {
				t.Errorf("row %d = %+v, want %+v", i, r, w)
			}
		}
		// The replaced "low" carries the time it was last given.
		if !all[0].LabeledAt.Equal(at(1)) {
			t.Errorf("low labeled at %v", all[0].LabeledAt)
		}
	})
}
