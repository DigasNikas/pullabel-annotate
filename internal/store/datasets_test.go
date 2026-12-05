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
			RatersPerMR:      3,
			ExcludeAuthors:   true,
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
		if got.Name != "risk" || got.OwnerID != 7 || got.RatersPerMR != 3 || !got.ExcludeAuthors {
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
		d := seedDataset(t, s, 2)
		d.Name = "renamed"
		d.RatersPerMR = 4
		d.SourceProjectIDs = []int64{1}
		d.Members = []Member{{Kind: "user", Ref: "9"}}
		if err := s.UpdateDataset(ctx, d); err != nil {
			t.Fatal(err)
		}
		all, err := s.ListDatasets(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(all) != 1 || all[0].Name != "renamed" || all[0].RatersPerMR != 4 ||
			!reflect.DeepEqual(all[0].Members, d.Members) || len(all[0].Keys) != 3 {
			t.Fatalf("list = %+v", all)
		}
	})
}

func TestAddKeyDuplicate(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d := seedDataset(t, s, 1)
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
		d := seedDataset(t, s, 1)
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
		d := seedDataset(t, s, 1)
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
