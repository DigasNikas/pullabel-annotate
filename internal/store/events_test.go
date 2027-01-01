package store

import (
	"testing"
	"time"
)

var rita = Actor{ID: 11, Username: "rita.alves"}

// Changes and their history entries are written together, newest first.
func TestDatasetHistory(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d, err := f.CreateDataset(ctx, Dataset{Name: "risk", OwnerID: 11, SourceProjectIDs: []int64{42}, Keys: []Key{{Key: "low"}}},
			Event{At: t0, By: rita, Kind: "created", Detail: map[string]any{"name": "risk"}})
		must(t, err)
		must(t, f.AddKey(ctx, d.ID, "high", Event{At: t0.Add(time.Minute), By: rita, Kind: "label_added", Detail: map[string]any{"key": "high"}}))
		search := map[string]any{"sampling": "random", "requested": 2}
		_, _, err = f.AddItems(ctx, d.ID, []Item{item(1), item(2)}, Event{At: t0.Add(2 * time.Minute), By: rita, Kind: "mrs_added", Detail: search})
		must(t, err)
		// Adding the same MRs again: nothing new, and the entry says so.
		_, _, err = f.AddItems(ctx, d.ID, []Item{item(2)}, Event{At: t0.Add(3 * time.Minute), By: rita, Kind: "mrs_added", Detail: map[string]any{}})
		must(t, err)
		d.Name = "risk 2"
		must(t, f.UpdateDataset(ctx, d, Event{At: t0.Add(4 * time.Minute), By: rita, Kind: "renamed"}))
		must(t, f.DeleteKey(ctx, d.ID, "high", Event{At: t0.Add(4 * time.Minute), By: rita, Kind: "label_deleted"}))
		must(t, f.SetKeyRetired(ctx, d.ID, "low", true, Event{At: t0.Add(4 * time.Minute), By: rita, Kind: "label_retired", Detail: map[string]any{"key": "low"}}))

		evs, err := f.ListEvents(ctx, d.ID)
		must(t, err)
		var kinds []string
		for _, e := range evs {
			kinds = append(kinds, e.Kind)
		}
		want := []string{"label_retired", "label_deleted", "renamed", "mrs_added", "mrs_added", "label_added", "created"}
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
		first, again := evs[4].Detail, evs[3].Detail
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
		f := seedForge(t, s)
		d := seedDataset(t, f)
		if err := f.AddKey(ctx, d.ID, "low", Event{At: t0, By: rita, Kind: "label_added", Detail: map[string]any{"key": "low"}}); err == nil {
			t.Fatal("duplicate key accepted")
		}
		evs, err := f.ListEvents(ctx, d.ID)
		must(t, err)
		if len(evs) != 0 {
			t.Fatalf("events = %+v", evs)
		}
	})
}
