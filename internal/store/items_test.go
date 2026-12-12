package store

import (
	"errors"
	"os"
	"slices"
	"sync"
	"testing"
	"time"
)

func iids(items []Item) []int64 {
	var out []int64
	for _, it := range items {
		out = append(out, it.MRIID)
	}
	return out
}

func eq(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestAddItemsSkipsDuplicates(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		if a, sk, err := s.AddItems(ctx, d.ID, []Item{item(1), item(2), item(3)}); err != nil || a != 3 || sk != 0 {
			t.Fatalf("first add: %d %d %v", a, sk, err)
		}
		a, sk, err := s.AddItems(ctx, d.ID, []Item{item(2), item(3), item(4)})
		if err != nil || a != 1 || sk != 2 {
			t.Fatalf("second add: added=%d skipped=%d err=%v", a, sk, err)
		}
	})
}

// A rater's queue holds every item they haven't labeled or skipped, however
// many others have labeled it: everyone selected labels every MR once.
func TestQueueHasEveryItemTheRaterHasntDone(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		const A, B, C, D = 1, 2, 3, 4
		s.AddItems(ctx, d.ID, []Item{item(A), item(B), item(C), item(D)})
		must(t, s.SetLabel(ctx, d.ID, 42, A, 1, "low", t0))
		must(t, s.Skip(ctx, d.ID, 42, B, 1, t0, ""))
		must(t, s.SetLabel(ctx, d.ID, 42, C, 2, "low", t0))
		must(t, s.SetLabel(ctx, d.ID, 42, C, 3, "high", t0))

		q1, err := s.Queue(ctx, d.ID, 1, 20)
		must(t, err)
		if !eq(iids(q1), []int64{D, C}) {
			t.Errorf("rater 1 queue = %v, want [4 3] (fewest labels first)", iids(q1))
		}
		q4, err := s.Queue(ctx, d.ID, 4, 20)
		must(t, err)
		got := iids(q4)
		if len(got) != 4 || got[2] != A || got[3] != C {
			t.Errorf("rater 4 queue = %v, want B and D, then A, then C", got)
		}
		q4, _ = s.Queue(ctx, d.ID, 4, 2)
		if len(q4) != 2 {
			t.Errorf("limit not applied: %v", iids(q4))
		}
		if q4[0].MergeSHA != "abcdef1" || q4[0].ProjectID != 42 {
			t.Errorf("queue item fields = %+v", q4[0])
		}
	})
}

// Raters starting together must not all get the same items first, or with
// raters_per_mr=1 most of their work collides and is thrown away.
func TestQueueOrderDiffersPerRater(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		var items []Item
		for i := int64(1); i <= 20; i++ {
			items = append(items, item(i))
		}
		s.AddItems(ctx, d.ID, items)
		first := map[int64]bool{}
		for rater := int64(1); rater <= 3; rater++ {
			q, err := s.Queue(ctx, d.ID, rater, 1)
			must(t, err)
			first[q[0].MRIID] = true
		}
		if len(first) != 3 {
			t.Fatalf("raters 1-3 start on %d distinct items, want 3", len(first))
		}
		again, _ := s.Queue(ctx, d.ID, 1, 20)
		again2, _ := s.Queue(ctx, d.ID, 1, 20)
		if !eq(iids(again), iids(again2)) || len(again) != 20 {
			t.Fatal("a rater's order must be stable and complete")
		}
	})
}

func TestSetLabelUpdatesOwn(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		s.AddItems(ctx, d.ID, []Item{item(1)})
		must(t, s.SetLabel(ctx, d.ID, 42, 1, 100, "low", t0))
		must(t, s.SetLabel(ctx, d.ID, 42, 1, 100, "high", t0))
		var rows []ExportRow
		must(t, s.ExportRows(ctx, d.ID, func(r ExportRow) error { rows = append(rows, r); return nil }))
		if len(rows) != 1 || rows[0].Key != "high" {
			t.Fatalf("rows = %+v", rows)
		}
	})
}

func TestSetLabelRejectsRetiredAndUnknown(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		s.AddItems(ctx, d.ID, []Item{item(1)})
		must(t, s.SetKeyRetired(ctx, d.ID, "low", true))
		if err := s.SetLabel(ctx, d.ID, 42, 1, 100, "low", t0); !errors.Is(err, ErrConflict) {
			t.Errorf("retired key err = %v", err)
		}
		if err := s.SetLabel(ctx, d.ID, 42, 1, 100, "nope", t0); !errors.Is(err, ErrConflict) {
			t.Errorf("unknown key err = %v", err)
		}
		if err := s.SetLabel(ctx, d.ID, 42, 99, 100, "high", t0); !errors.Is(err, ErrNotFound) {
			t.Errorf("unknown item err = %v", err)
		}
	})
}

func TestEveryRaterLabelsAnItemConcurrently(t *testing.T) {
	run := func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		s.AddItems(ctx, d.ID, []Item{item(1)})
		var wg sync.WaitGroup
		for r := int64(1); r <= 10; r++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := s.SetLabel(ctx, d.ID, 42, 1, r, "low", t0); err != nil {
					t.Errorf("rater %d: %v", r, err)
				}
			}()
		}
		wg.Wait()
		var n int
		s.ExportRows(ctx, d.ID, func(ExportRow) error { n++; return nil })
		if n != 10 {
			t.Fatalf("labels = %d, want 10", n)
		}
	}
	t.Run("sqlite-file", func(t *testing.T) {
		s, err := Open(ctx, sqliteFileDSN(t))
		must(t, err)
		defer s.Close()
		run(t, s)
	})
	if os.Getenv("PULLABEL_TEST_POSTGRES_URL") != "" {
		t.Run("postgres", func(t *testing.T) { run(t, openPostgres(t)) })
	}
}
func TestSkipUnknownItem(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		if err := s.Skip(ctx, d.ID, 42, 9, 1, t0, ""); !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v", err)
		}
		s.AddItems(ctx, d.ID, []Item{item(1)})
		must(t, s.Skip(ctx, d.ID, 42, 1, 1, t0, ""))
		must(t, s.Skip(ctx, d.ID, 42, 1, 1, t0, "")) // idempotent
	})
}

func TestProgress(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		s.AddItems(ctx, d.ID, []Item{item(1), item(2), item(3)})
		must(t, s.SetLabel(ctx, d.ID, 42, 1, 1, "low", t0))
		must(t, s.SetLabel(ctx, d.ID, 42, 1, 2, "low", t0))
		must(t, s.SetLabel(ctx, d.ID, 42, 2, 1, "low", t0))
		p, err := s.Progress(ctx, d.ID, 1)
		must(t, err)
		if p != (Progress{Items: 3, Mine: 2, Raters: 2}) {
			t.Fatalf("progress = %+v", p)
		}
	})
}

func TestExportRowsOrder(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		s.AddItems(ctx, d.ID, []Item{item(2), item(1)})
		must(t, s.SetLabel(ctx, d.ID, 42, 2, 5, "low", t0))
		must(t, s.SetLabel(ctx, d.ID, 42, 1, 9, "high", t0))
		must(t, s.SetLabel(ctx, d.ID, 42, 1, 3, "medium", t0))
		var rows []ExportRow
		must(t, s.ExportRows(ctx, d.ID, func(r ExportRow) error { rows = append(rows, r); return nil }))
		want := []struct{ iid, rater int64 }{{1, 3}, {1, 9}, {2, 5}}
		if len(rows) != 3 {
			t.Fatalf("rows = %+v", rows)
		}
		for i, w := range want {
			if rows[i].MRIID != w.iid || rows[i].RaterID != w.rater {
				t.Errorf("row %d = %+v, want iid %d rater %d", i, rows[i], w.iid, w.rater)
			}
		}
		if rows[0].SampledBy != "random" || rows[0].MergeSHA != "abcdef1" || !rows[0].LabeledAt.Equal(t0) {
			t.Errorf("row fields = %+v", rows[0])
		}
	})
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Two owners adding overlapping MRs at once must both succeed.
func TestAddItemsConcurrent(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		var items []Item
		for i := int64(1); i <= 20; i++ {
			items = append(items, item(i))
		}
		var wg sync.WaitGroup
		var mu sync.Mutex
		added := 0
		errs := make(chan error, 8)
		for g := 0; g < 8; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				a, _, err := s.AddItems(ctx, d.ID, items)
				if err != nil {
					errs <- err
					return
				}
				mu.Lock()
				added += a
				mu.Unlock()
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Errorf("AddItems: %v", err)
		}
		if added != 20 {
			t.Errorf("added %d in total, want 20", added)
		}
		p, err := s.Progress(ctx, d.ID, 1)
		must(t, err)
		if p.Items != 20 {
			t.Errorf("items = %d", p.Items)
		}
	})
}

// Skips are part of the export, so "looked and passed" differs from "not reached yet".
func TestExportIncludesSkips(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		s.AddItems(ctx, d.ID, []Item{item(1), item(2)})
		must(t, s.SetLabel(ctx, d.ID, 42, 1, 3, "low", t0))
		must(t, s.Skip(ctx, d.ID, 42, 1, 9, t0.Add(time.Minute), ""))
		must(t, s.Skip(ctx, d.ID, 42, 2, 5, t0.Add(2*time.Minute), ""))
		var rows []ExportRow
		must(t, s.ExportRows(ctx, d.ID, func(r ExportRow) error { rows = append(rows, r); return nil }))
		if len(rows) != 3 {
			t.Fatalf("rows = %+v", rows)
		}
		if rows[0].Skipped || rows[0].Key != "low" || rows[0].RaterID != 3 {
			t.Errorf("label row = %+v", rows[0])
		}
		if !rows[1].Skipped || rows[1].Key != "" || rows[1].RaterID != 9 || rows[1].SkippedAt == nil || !rows[1].SkippedAt.Equal(t0.Add(time.Minute)) {
			t.Errorf("skip row = %+v", rows[1])
		}
		if !rows[2].Skipped || rows[2].MRIID != 2 || rows[2].MergeSHA != "abcdef1" || rows[2].SampledBy != "random" {
			t.Errorf("second skip row = %+v", rows[2])
		}
	})
}

func TestItemKeysListsTheDatasetsMRs(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		if keys, err := s.ItemKeys(ctx, d.ID); err != nil || len(keys) != 0 {
			t.Fatalf("empty dataset: %v %v", keys, err)
		}
		s.AddItems(ctx, d.ID, []Item{item(3), item(1)})
		s.AddItems(ctx, d.ID, []Item{item(2)})
		keys, err := s.ItemKeys(ctx, d.ID)
		want := []ItemKey{{42, 3}, {42, 1}, {42, 2}}
		if err != nil || !slices.Equal(keys, want) {
			t.Fatalf("got %v %v, want %v", keys, err, want)
		}
	})
}
