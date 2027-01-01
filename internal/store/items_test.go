package store

import (
	"database/sql"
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
		f := seedForge(t, s)
		d := seedDataset(t, f)
		if a, sk, err := f.AddItems(ctx, d.ID, []Item{item(1), item(2), item(3)}); err != nil || a != 3 || sk != 0 {
			t.Fatalf("first add: %d %d %v", a, sk, err)
		}
		a, sk, err := f.AddItems(ctx, d.ID, []Item{item(2), item(3), item(4)})
		if err != nil || a != 1 || sk != 2 {
			t.Fatalf("second add: added=%d skipped=%d err=%v", a, sk, err)
		}
	})
}

// A rater's queue holds every item they haven't labeled or skipped, however
// many others have labeled it: everyone selected labels every MR once.
func TestQueueHasEveryItemTheRaterHasntDone(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		const A, B, C, D = 1, 2, 3, 4
		f.AddItems(ctx, d.ID, []Item{item(A), item(B), item(C), item(D)})
		must(t, f.SetLabel(ctx, d.ID, 42, A, 1, "low", t0))
		must(t, f.Skip(ctx, d.ID, 42, B, 1, t0, ""))
		must(t, f.SetLabel(ctx, d.ID, 42, C, 2, "low", t0))
		must(t, f.SetLabel(ctx, d.ID, 42, C, 3, "high", t0))

		q1, err := f.Queue(ctx, d.ID, 1, 20)
		must(t, err)
		if !eq(iids(q1), []int64{D, C}) {
			t.Errorf("rater 1 queue = %v, want [4 3] (fewest labels first)", iids(q1))
		}
		q4, err := f.Queue(ctx, d.ID, 4, 20)
		must(t, err)
		got := iids(q4)
		if len(got) != 4 || got[2] != A || got[3] != C {
			t.Errorf("rater 4 queue = %v, want B and D, then A, then C", got)
		}
		q4, _ = f.Queue(ctx, d.ID, 4, 2)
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
		f := seedForge(t, s)
		d := seedDataset(t, f)
		var items []Item
		for i := int64(1); i <= 20; i++ {
			items = append(items, item(i))
		}
		f.AddItems(ctx, d.ID, items)
		first := map[int64]bool{}
		for rater := int64(1); rater <= 3; rater++ {
			q, err := f.Queue(ctx, d.ID, rater, 1)
			must(t, err)
			first[q[0].MRIID] = true
		}
		if len(first) != 3 {
			t.Fatalf("raters 1-3 start on %d distinct items, want 3", len(first))
		}
		again, _ := f.Queue(ctx, d.ID, 1, 20)
		again2, _ := f.Queue(ctx, d.ID, 1, 20)
		if !eq(iids(again), iids(again2)) || len(again) != 20 {
			t.Fatal("a rater's order must be stable and complete")
		}
	})
}

func TestSetLabelUpdatesOwn(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		f.AddItems(ctx, d.ID, []Item{item(1)})
		must(t, f.SetLabel(ctx, d.ID, 42, 1, 100, "low", t0))
		must(t, f.SetLabel(ctx, d.ID, 42, 1, 100, "high", t0))
		var rows []ExportRow
		must(t, f.ExportRows(ctx, d.ID, func(r ExportRow) error { rows = append(rows, r); return nil }))
		if len(rows) != 1 || rows[0].Key != "high" {
			t.Fatalf("rows = %+v", rows)
		}
	})
}

func TestSetLabelRejectsRetiredAndUnknown(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		f.AddItems(ctx, d.ID, []Item{item(1)})
		must(t, f.SetKeyRetired(ctx, d.ID, "low", true))
		if err := f.SetLabel(ctx, d.ID, 42, 1, 100, "low", t0); !errors.Is(err, ErrConflict) {
			t.Errorf("retired key err = %v", err)
		}
		if err := f.SetLabel(ctx, d.ID, 42, 1, 100, "nope", t0); !errors.Is(err, ErrConflict) {
			t.Errorf("unknown key err = %v", err)
		}
		if err := f.SetLabel(ctx, d.ID, 42, 99, 100, "high", t0); !errors.Is(err, ErrNotFound) {
			t.Errorf("unknown item err = %v", err)
		}
	})
}

func TestEveryRaterLabelsAnItemConcurrently(t *testing.T) {
	run := func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		f.AddItems(ctx, d.ID, []Item{item(1)})
		var wg sync.WaitGroup
		for r := int64(1); r <= 10; r++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := f.SetLabel(ctx, d.ID, 42, 1, r, "low", t0); err != nil {
					t.Errorf("rater %d: %v", r, err)
				}
			}()
		}
		wg.Wait()
		var n int
		f.ExportRows(ctx, d.ID, func(ExportRow) error { n++; return nil })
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
		f := seedForge(t, s)
		d := seedDataset(t, f)
		if err := f.Skip(ctx, d.ID, 42, 9, 1, t0, ""); !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v", err)
		}
		f.AddItems(ctx, d.ID, []Item{item(1)})
		must(t, f.Skip(ctx, d.ID, 42, 1, 1, t0, ""))
		must(t, f.Skip(ctx, d.ID, 42, 1, 1, t0, "")) // idempotent
	})
}

func TestProgress(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		f.AddItems(ctx, d.ID, []Item{item(1), item(2), item(3)})
		must(t, f.SetLabel(ctx, d.ID, 42, 1, 1, "low", t0))
		must(t, f.SetLabel(ctx, d.ID, 42, 1, 2, "low", t0))
		must(t, f.SetLabel(ctx, d.ID, 42, 2, 1, "low", t0))
		// Skips aren't labels, and rater 3 has only skipped.
		must(t, f.Skip(ctx, d.ID, 42, 3, 1, t0, ""))
		must(t, f.Skip(ctx, d.ID, 42, 3, 3, t0, ""))
		for rater, want := range map[int64]Progress{
			1: {Items: 3, Mine: 2, Raters: 2, Left: 0},
			3: {Items: 3, Mine: 0, Raters: 2, Left: 2},
			9: {Items: 3, Mine: 0, Raters: 2, Left: 3},
		} {
			p, err := f.Progress(ctx, d.ID, rater)
			must(t, err)
			if p != want {
				t.Errorf("rater %d: %+v, want %+v", rater, p, want)
			}
			if queue, err := f.Queue(ctx, d.ID, rater, 10); err != nil || len(queue) != p.Left {
				t.Errorf("rater %d: %d MRs in the queue (%v), %d left", rater, len(queue), err, p.Left)
			}
		}
	})
}

func TestExportRowsOrder(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		f.AddItems(ctx, d.ID, []Item{item(2), item(1)})
		must(t, f.SetLabel(ctx, d.ID, 42, 2, 5, "low", t0))
		must(t, f.SetLabel(ctx, d.ID, 42, 1, 9, "high", t0))
		must(t, f.SetLabel(ctx, d.ID, 42, 1, 3, "medium", t0))
		var rows []ExportRow
		must(t, f.ExportRows(ctx, d.ID, func(r ExportRow) error { rows = append(rows, r); return nil }))
		want := []struct{ iid, rater int64 }{{1, 3}, {1, 9}, {2, 5}}
		if len(rows) != 3 {
			t.Fatalf("rows = %+v", rows)
		}
		for i, w := range want {
			if rows[i].MRIID != w.iid || rows[i].RaterID != w.rater {
				t.Errorf("row %d = %+v, want iid %d rater %d", i, rows[i], w.iid, w.rater)
			}
		}
		if rows[0].SampledBy != "random" || rows[0].MergeSHA != "abcdef1" || rows[0].HeadSHA != "1111111" || !rows[0].At.Equal(t0) {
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
		f := seedForge(t, s)
		d := seedDataset(t, f)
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
				a, _, err := f.AddItems(ctx, d.ID, items)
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
		p, err := f.Progress(ctx, d.ID, 1)
		must(t, err)
		if p.Items != 20 {
			t.Errorf("items = %d", p.Items)
		}
	})
}

// Skips are part of the export, so "looked and passed" differs from "not reached yet".
func TestExportIncludesSkips(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		f.AddItems(ctx, d.ID, []Item{item(1), item(2)})
		must(t, f.SetLabel(ctx, d.ID, 42, 1, 3, "low", t0))
		must(t, f.Skip(ctx, d.ID, 42, 1, 9, t0.Add(time.Minute), ""))
		must(t, f.Skip(ctx, d.ID, 42, 2, 5, t0.Add(2*time.Minute), ""))
		var rows []ExportRow
		must(t, f.ExportRows(ctx, d.ID, func(r ExportRow) error { rows = append(rows, r); return nil }))
		if len(rows) != 3 {
			t.Fatalf("rows = %+v", rows)
		}
		if rows[0].Skipped || rows[0].Key != "low" || rows[0].RaterID != 3 || !rows[0].At.Equal(t0) {
			t.Errorf("label row = %+v", rows[0])
		}
		if !rows[1].Skipped || rows[1].Key != "" || rows[1].RaterID != 9 || !rows[1].At.Equal(t0.Add(time.Minute)) {
			t.Errorf("skip row = %+v", rows[1])
		}
		if !rows[2].Skipped || rows[2].MRIID != 2 || rows[2].MergeSHA != "abcdef1" || rows[2].SampledBy != "random" {
			t.Errorf("second skip row = %+v", rows[2])
		}
	})
}

func TestItemKeysListsTheDatasetsMRs(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		if keys, err := f.ItemKeys(ctx, d.ID); err != nil || len(keys) != 0 {
			t.Fatalf("empty dataset: %v %v", keys, err)
		}
		f.AddItems(ctx, d.ID, []Item{item(3), item(1)})
		f.AddItems(ctx, d.ID, []Item{item(2)})
		keys, err := f.ItemKeys(ctx, d.ID)
		want := []ItemKey{{42, 3}, {42, 1}, {42, 2}}
		if err != nil || !slices.Equal(keys, want) {
			t.Fatalf("got %v %v, want %v", keys, err, want)
		}
	})
}

// A rater has one answer per MR, a label or a skip, whatever they do.
func TestOneAnswerPerRater(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		f.AddItems(ctx, d.ID, []Item{item(1)})
		at := func(minutes int) time.Time { return t0.Add(time.Duration(minutes) * time.Minute) }
		label := func(key string, minutes int) {
			t.Helper()
			must(t, f.SetLabel(ctx, d.ID, 42, 1, 7, key, at(minutes)))
		}
		skip := func(reason string, minutes int) {
			t.Helper()
			must(t, f.Skip(ctx, d.ID, 42, 1, 7, at(minutes), reason))
		}
		// want checks the only answer there is, and how the report counts it.
		want := func(what, key string, minutes int, noAccess bool) {
			t.Helper()
			var rows []ExportRow
			must(t, f.ExportRows(ctx, d.ID, func(r ExportRow) error { rows = append(rows, r); return nil }))
			if len(rows) != 1 || rows[0].Key != key || rows[0].Skipped != (key == "") || !rows[0].At.Equal(at(minutes)) {
				t.Errorf("%s: rows = %+v, want one, %q at minute %d", what, rows, key, minutes)
			}
			wantMR := MRProgress{ProjectID: 42, MRIID: 1, MergeSHA: "abcdef1"}
			if key != "" {
				wantMR.Labels = 1
			} else {
				wantMR.Skips = 1
			}
			if noAccess {
				wantMR.NoAccess = 1
			}
			r, err := f.Report(ctx, d.ID)
			must(t, err)
			if len(r.MRs) != 1 || r.MRs[0] != wantMR {
				t.Errorf("%s: report = %+v, want %+v", what, r.MRs, wantMR)
			}
			if len(r.Raters) != 1 || r.Raters[0] != (RaterProgress{RaterID: 7, Labeled: wantMR.Labels, Skipped: wantMR.Skips}) {
				t.Errorf("%s: raters = %+v", what, r.Raters)
			}
		}
		label("low", 1)
		want("a label", "low", 1, false)
		skip(SkipNoAccess, 2)
		want("a skip replaces a label", "", 2, true)
		label("high", 3)
		want("a label replaces a skip, and its reason", "high", 3, false)
		skip("", 4)
		want("a skip without a reason", "", 4, false)
		skip(SkipNoAccess, 5)
		want("skipping again keeps the first time and takes the reason", "", 4, true)
		skip("", 6)
		want("skipping again without one keeps the reason", "", 4, true)
		skip("another", 7)
		want("skipping again takes the later reason", "", 4, false)

		var n int
		must(t, past(s, func(tx *sql.Tx) error { return tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM answers").Scan(&n) }))
		if n != 1 {
			t.Errorf("%d rows in answers, want 1", n)
		}
	})
}

// An export can take a while, and raters go on labeling meanwhile. On SQLite
// that needs reads to stay out of transactions: those take the write lock.
func TestLabelDuringExport(t *testing.T) {
	run := func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		f.AddItems(ctx, d.ID, []Item{item(1), item(2)})
		must(t, f.SetLabel(ctx, d.ID, 42, 1, 7, "low", t0))
		rows := 0
		must(t, f.ExportRows(ctx, d.ID, func(ExportRow) error {
			rows++
			done := make(chan error, 1)
			go func() { done <- f.SetLabel(ctx, d.ID, 42, 2, 8, "high", t0) }()
			select {
			case err := <-done:
				return err
			case <-time.After(5 * time.Second): // SQLite waits 10 s for the lock
				return errors.New("labeling waited for the export")
			}
		}))
		if rows == 0 {
			t.Fatal("nothing exported, so nothing was labeled meanwhile")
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

// Every forge's search gives the head commit; not every one gives the base.
func TestItemsKeepTheirCommits(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		with := item(1)
		with.BaseSHA = "2222222"
		f.AddItems(ctx, d.ID, []Item{with, item(2)})
		base := map[int64]string{1: "2222222", 2: ""}
		q, err := f.Queue(ctx, d.ID, 7, 20)
		must(t, err)
		for _, it := range q {
			if it.HeadSHA != "1111111" || it.BaseSHA != base[it.MRIID] {
				t.Errorf("queue: MR %d has head %q and base %q", it.MRIID, it.HeadSHA, it.BaseSHA)
			}
		}
		must(t, f.SetLabel(ctx, d.ID, 42, 1, 7, "low", t0))
		must(t, f.SetLabel(ctx, d.ID, 42, 2, 7, "low", t0))
		rows := 0
		must(t, f.ExportRows(ctx, d.ID, func(r ExportRow) error {
			if rows++; r.HeadSHA != "1111111" || r.BaseSHA != base[r.MRIID] {
				t.Errorf("export: MR %d has head %q and base %q", r.MRIID, r.HeadSHA, r.BaseSHA)
			}
			return nil
		}))
		if len(q) != 2 || rows != 2 {
			t.Errorf("%d in the queue and %d exported, want 2 and 2", len(q), rows)
		}
	})
}
