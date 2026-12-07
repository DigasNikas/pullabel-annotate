package store

import (
	"errors"
	"reflect"
	"testing"
)

func TestCreateGetDataset(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		in := Dataset{
			Name:             "risk",
			OwnerID:          7,
			SourceProjectIDs: []int64{42, 43},
			Keys:             []Key{{Key: "zeta"}, {Key: "alpha"}, {Key: "mid"}},
			Members:          []Member{{Kind: "group", Ref: "acme/eng"}, {Kind: "user", Ref: "1234"}},
		}
		created, err := s.CreateDataset(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if len(created.ID) != 32 {
			t.Fatalf("id = %q", created.ID)
		}
		got, err := s.GetDataset(ctx, created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != "risk" || got.OwnerID != 7 {
			t.Errorf("scalar fields: %+v", got)
		}
		if !reflect.DeepEqual(got.SourceProjectIDs, []int64{42, 43}) {
			t.Errorf("sources = %v", got.SourceProjectIDs)
		}
		if !reflect.DeepEqual(got.Keys, in.Keys) {
			t.Errorf("keys = %v (insertion order must be kept)", got.Keys)
		}
		if !reflect.DeepEqual(got.Members, in.Members) {
			t.Errorf("members = %v", got.Members)
		}
		if got.CreatedAt.IsZero() {
			t.Error("created_at not set")
		}
		if _, err := s.GetDataset(ctx, "nope"); !errors.Is(err, ErrNotFound) {
			t.Errorf("missing dataset err = %v", err)
		}
	})
}

func TestListAndUpdateDataset(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		d.Name = "renamed"
		d.SourceProjectIDs = []int64{1}
		d.Members = []Member{{Kind: "user", Ref: "9"}}
		if err := s.UpdateDataset(ctx, d); err != nil {
			t.Fatal(err)
		}
		all, err := s.ListDatasets(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(all) != 1 || all[0].Name != "renamed" ||
			!reflect.DeepEqual(all[0].Members, d.Members) || len(all[0].Keys) != 3 {
			t.Fatalf("list = %+v", all)
		}
	})
}

func TestAddKeyDuplicate(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		if err := s.AddKey(ctx, d.ID, "critical"); err != nil {
			t.Fatal(err)
		}
		if err := s.AddKey(ctx, d.ID, "critical"); !errors.Is(err, ErrConflict) {
			t.Fatalf("duplicate key err = %v", err)
		}
		got, _ := s.GetDataset(ctx, d.ID)
		if got.Keys[3].Key != "critical" {
			t.Fatalf("new key not appended: %v", got.Keys)
		}
	})
}

func TestRetireKey(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		if err := s.SetKeyRetired(ctx, d.ID, "low", true); err != nil {
			t.Fatal(err)
		}
		got, _ := s.GetDataset(ctx, d.ID)
		if !got.Keys[0].Retired {
			t.Fatal("low not retired")
		}
		if err := s.SetKeyRetired(ctx, d.ID, "nope", true); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown key err = %v", err)
		}
	})
}

func TestDeleteKeyUsed(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		s.AddItems(ctx, d.ID, []Item{item(1)})
		if err := s.SetLabel(ctx, d.ID, 42, 1, 100, "low", t0); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteKey(ctx, d.ID, "low"); !errors.Is(err, ErrConflict) {
			t.Fatalf("delete used key err = %v", err)
		}
		if err := s.DeleteKey(ctx, d.ID, "high"); err != nil {
			t.Fatal(err)
		}
		got, _ := s.GetDataset(ctx, d.ID)
		if len(got.Keys) != 2 {
			t.Fatalf("keys after delete = %v", got.Keys)
		}
		if err := s.DeleteKey(ctx, d.ID, "high"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("delete missing key err = %v", err)
		}
	})
}

func TestDeleteDatasetRemovesEverythingInIt(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s)
		other := seedDataset(t, s)
		for _, ds := range []string{d.ID, other.ID} {
			if _, _, err := s.AddItems(ctx, ds, []Item{item(1), item(2)}, Event{Kind: "mrs_added"}); err != nil {
				t.Fatal(err)
			}
			if err := s.SetLabel(ctx, ds, 42, 1, 9, "low", t0); err != nil {
				t.Fatal(err)
			}
			if err := s.Skip(ctx, ds, 42, 2, 9, t0, ""); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.DeleteDataset(ctx, d.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.GetDataset(ctx, d.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("get after delete: %v", err)
		}
		for _, table := range []string{"items", "labels", "skips", "label_keys", "dataset_members", "dataset_events"} {
			var n int
			if err := s.db.QueryRowContext(ctx, s.q("SELECT COUNT(*) FROM "+table+" WHERE dataset_id = ?"), d.ID).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 0 {
				t.Errorf("%s still has %d rows for the deleted dataset", table, n)
			}
		}
		rows := 0
		if err := s.ExportRows(ctx, other.ID, func(ExportRow) error { rows++; return nil }); err != nil || rows != 2 {
			t.Fatalf("other dataset touched: %d rows, %v", rows, err)
		}
		if err := s.DeleteDataset(ctx, d.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("second delete: %v", err)
		}
	})
}
