package store

import (
	"errors"
	"path/filepath"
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

// Listing reads every dataset's keys, members and progress in a fixed number
// of queries, and each dataset gets its own.
func TestListDatasetsWithProgress(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		a := seedDataset(t, s, "low", "high")
		b := seedDataset(t, s, "yes")
		b.Members = []Member{{Kind: "group", Ref: "acme"}, {Kind: "user", Ref: "7"}}
		must(t, s.UpdateDataset(ctx, b))
		empty := seedDataset(t, s, "x")
		s.AddItems(ctx, a.ID, []Item{item(1), item(2), item(3)})
		s.AddItems(ctx, b.ID, []Item{item(1)})
		must(t, s.SetLabel(ctx, a.ID, 42, 1, 7, "low", t0))
		must(t, s.SetLabel(ctx, a.ID, 42, 2, 7, "high", t0))
		must(t, s.SetLabel(ctx, a.ID, 42, 1, 8, "low", t0))
		must(t, s.SetLabel(ctx, b.ID, 42, 1, 8, "yes", t0))

		all, err := s.ListDatasets(ctx)
		must(t, err)
		byID := map[string]Dataset{}
		for _, d := range all {
			byID[d.ID] = d
		}
		if len(byID[a.ID].Keys) != 2 || len(byID[b.ID].Keys) != 1 || byID[b.ID].Keys[0].Key != "yes" {
			t.Errorf("keys: a=%v b=%v", byID[a.ID].Keys, byID[b.ID].Keys)
		}
		if !reflect.DeepEqual(byID[b.ID].Members, b.Members) || len(byID[a.ID].Members) != 0 {
			t.Errorf("members: a=%v b=%v", byID[a.ID].Members, byID[b.ID].Members)
		}

		progress, err := s.ProgressAll(ctx, 7)
		must(t, err)
		for _, d := range []Dataset{a, b, empty} {
			want, err := s.Progress(ctx, d.ID, 7)
			must(t, err)
			if progress[d.ID] != want {
				t.Errorf("%s: ProgressAll = %+v, Progress = %+v", d.Name, progress[d.ID], want)
			}
		}
		if progress[a.ID] != (Progress{Items: 3, Mine: 2, Raters: 2}) {
			t.Errorf("a = %+v", progress[a.ID])
		}
	})
}

func TestDatasetHiddenParts(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		d, err := s.CreateDataset(ctx, Dataset{Name: "r", OwnerID: 1, HiddenParts: []string{"title", "forge_links"}})
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.GetDataset(ctx, d.ID)
		if err != nil || !reflect.DeepEqual(got.HiddenParts, []string{"title", "forge_links"}) {
			t.Fatalf("hidden = %v, err %v", got.HiddenParts, err)
		}
		got.HiddenParts = []string{"commits"}
		if err := s.UpdateDataset(ctx, got); err != nil {
			t.Fatal(err)
		}
		if got, _ = s.GetDataset(ctx, d.ID); !reflect.DeepEqual(got.HiddenParts, []string{"commits"}) {
			t.Fatalf("after update hidden = %v", got.HiddenParts)
		}
		plain, err := s.CreateDataset(ctx, Dataset{Name: "p", OwnerID: 1})
		if err != nil {
			t.Fatal(err)
		}
		if got, _ = s.GetDataset(ctx, plain.ID); got.HiddenParts == nil || len(got.HiddenParts) != 0 {
			t.Fatalf("default hidden = %#v, want []string{}", got.HiddenParts)
		}
	})
}

// Datasets from before the setting show raters everything.
func TestHiddenPartsMigrationKeepsDatasets(t *testing.T) {
	dsn := "sqlite://" + filepath.Join(t.TempDir(), "p.db")
	old, err := openAt(ctx, dsn, len(migrations)-1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.db.ExecContext(ctx, `INSERT INTO datasets (id, name, owner_id, source_project_ids, created_at)
		VALUES ('d1', 'old', 1, '[]', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	old.Close()
	s, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.GetDataset(ctx, "d1")
	if err != nil || got.HiddenParts == nil || len(got.HiddenParts) != 0 {
		t.Fatalf("hidden = %#v, err %v", got.HiddenParts, err)
	}
}
