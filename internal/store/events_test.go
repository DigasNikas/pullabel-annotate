package store

import (
	"testing"
	"time"
)

var rita = Actor{ID: 11, Username: "rita.alves"}

// Changes and their history entries are written together, newest first.
func TestDatasetHistory(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d, err := s.CreateDataset(ctx, Dataset{Name: "risk", OwnerID: 11, SourceProjectIDs: []int64{42}, Keys: []Key{{Key: "low"}}},
			Event{At: t0, By: rita, Kind: "created", Detail: map[string]any{"name": "risk"}})
		must(t, err)
		must(t, s.AddKey(ctx, d.ID, "high", Event{At: t0.Add(time.Minute), By: rita, Kind: "label_added", Detail: map[string]any{"key": "high"}}))
		search := map[string]any{"sampling": "random", "requested": 2}
		_, _, err = s.AddItems(ctx, d.ID, []Item{item(1), item(2)}, Event{At: t0.Add(2 * time.Minute), By: rita, Kind: "mrs_added", Detail: search})
		must(t, err)
		// Adding the same MRs again: nothing new, and the entry says so.
		_, _, err = s.AddItems(ctx, d.ID, []Item{item(2)}, Event{At: t0.Add(3 * time.Minute), By: rita, Kind: "mrs_added", Detail: map[string]any{}})
		must(t, err)
		must(t, s.SetKeyRetired(ctx, d.ID, "low", true, Event{At: t0.Add(4 * time.Minute), By: rita, Kind: "label_retired", Detail: map[string]any{"key": "low"}}))

		evs, err := s.ListEvents(ctx, d.ID)
		must(t, err)
		var kinds []string
		for _, e := range evs {
			kinds = append(kinds, e.Kind)
		}
		want := []string{"label_retired", "mrs_added", "mrs_added", "label_added", "created"}
		if len(kinds) != len(want) {
			t.Fatalf("kinds = %v, want %v", kinds, want)
		}
		for i := range want {
			if kinds[i] != want[i] {
				t.Fatalf("kinds = %v, want %v", kinds, want)
			}
		}
		if evs[0].By != rita || !evs[0].At.Equal(t0.Add(4*time.Minute)) {
			t.Errorf("newest event = %+v", evs[0])
		}
		first, again := evs[2].Detail, evs[1].Detail
		if first["added"] != float64(2) || first["already_in_dataset"] != float64(0) || first["sampling"] != "random" {
			t.Errorf("first import detail = %v", first)
		}
		if again["added"] != float64(0) || again["already_in_dataset"] != float64(1) {
			t.Errorf("second import detail = %v", again)
		}
	})
}

// A change that fails leaves no history entry behind.
func TestFailedChangeRecordsNothing(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		if err := s.AddKey(ctx, d.ID, "low", Event{At: t0, By: rita, Kind: "label_added", Detail: map[string]any{"key": "low"}}); err == nil {
			t.Fatal("duplicate key accepted")
		}
		evs, err := s.ListEvents(ctx, d.ID)
		must(t, err)
		if len(evs) != 0 {
			t.Fatalf("events = %+v", evs)
		}
	})
}

// A database created by the first release gains the history table and keeps its data.
func TestMigrateFromVersion1(t *testing.T) {
	dsn := sqliteFileDSN(t)
	s, err := openAt(ctx, dsn, 1)
	must(t, err)
	d := seedOldDataset(t, s)
	s.Close()

	s, err = Open(ctx, dsn)
	must(t, err)
	defer s.Close()
	must(t, s.Migrate(ctx))
	if _, err := s.GetDataset(ctx, d.ID); err != nil {
		t.Fatalf("dataset lost: %v", err)
	}
	must(t, s.AddKey(ctx, d.ID, "new", Event{At: t0, By: rita, Kind: "label_added", Detail: map[string]any{"key": "new"}}))
	evs, err := s.ListEvents(ctx, d.ID)
	must(t, err)
	if len(evs) != 1 {
		t.Fatalf("events = %+v", evs)
	}
}

// Skips recorded before skip times existed are kept, and exported without a time.
func TestMigrateKeepsOldSkips(t *testing.T) {
	dsn := sqliteFileDSN(t)
	s, err := openAt(ctx, dsn, 2)
	must(t, err)
	d := seedOldDataset(t, s)
	// Written by hand: AddItems writes columns version 2 doesn't have.
	if _, err := s.db.ExecContext(ctx, `INSERT INTO items (dataset_id, project_id, mr_iid, merge_sha, sampled_by, added_at, seq)
		VALUES (?, 42, 1, 'abcdef1', 'random', '2026-01-01T00:00:00Z', 1)`, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO skips (dataset_id, project_id, mr_iid, rater_id) VALUES (?, 42, 1, 7)", d.ID); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s, err = Open(ctx, dsn)
	must(t, err)
	defer s.Close()
	var rows []ExportRow
	must(t, s.ExportRows(ctx, d.ID, func(r ExportRow) error { rows = append(rows, r); return nil }))
	if len(rows) != 1 || !rows[0].Skipped || rows[0].SkippedAt != nil {
		t.Fatalf("rows = %+v", rows)
	}
}
