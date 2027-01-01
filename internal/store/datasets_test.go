package store

import (
	"database/sql"
	"errors"
	"reflect"
	"testing"
)

func TestCreateGetDataset(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		in := Dataset{
			Name:             "risk",
			OwnerID:          7,
			SourceProjectIDs: []int64{42, 43},
			Keys:             []Key{{Key: "zeta"}, {Key: "alpha"}, {Key: "mid"}},
			Members:          []Member{{Kind: "group", Ref: "acme/eng"}, {Kind: "user", Ref: "1234"}},
		}
		created, err := f.CreateDataset(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if len(created.ID) != 32 {
			t.Fatalf("id = %q", created.ID)
		}
		got, err := f.GetDataset(ctx, created.ID)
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
		if _, err := f.GetDataset(ctx, "nope"); !errors.Is(err, ErrNotFound) {
			t.Errorf("missing dataset err = %v", err)
		}
	})
}

// A change that fails halfway is undone whole: here the second label, after
// the dataset itself was written.
func TestFailedWriteIsUndone(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		if _, err := f.CreateDataset(ctx, Dataset{Name: "twice", Keys: []Key{{Key: "low"}, {Key: "low"}}}); err == nil {
			t.Fatal("two labels with the same name were accepted")
		}
		if all, err := f.ListDatasets(ctx); err != nil || len(all) != 0 {
			t.Errorf("datasets after = %+v, %v, want none", all, err)
		}
	})
}

func TestListAndUpdateDataset(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		d.Name = "renamed"
		d.SourceProjectIDs = []int64{1}
		d.Members = []Member{{Kind: "user", Ref: "9"}}
		if err := f.UpdateDataset(ctx, d); err != nil {
			t.Fatal(err)
		}
		all, err := f.ListDatasets(ctx)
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
		f := seedForge(t, s)
		d := seedDataset(t, f)
		if err := f.AddKey(ctx, d.ID, "critical"); err != nil {
			t.Fatal(err)
		}
		if err := f.AddKey(ctx, d.ID, "critical"); !errors.Is(err, ErrConflict) {
			t.Fatalf("duplicate key err = %v", err)
		}
		got, _ := f.GetDataset(ctx, d.ID)
		if got.Keys[3].Key != "critical" {
			t.Fatalf("new key not appended: %v", got.Keys)
		}
	})
}

func TestRetireKey(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		if err := f.SetKeyRetired(ctx, d.ID, "low", true); err != nil {
			t.Fatal(err)
		}
		got, _ := f.GetDataset(ctx, d.ID)
		if !got.Keys[0].Retired {
			t.Fatal("low not retired")
		}
		if err := f.SetKeyRetired(ctx, d.ID, "nope", true); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown key err = %v", err)
		}
	})
}

func TestDeleteKeyUsed(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		f.AddItems(ctx, d.ID, []Item{item(1)})
		if err := f.SetLabel(ctx, d.ID, 42, 1, 100, "low", t0); err != nil {
			t.Fatal(err)
		}
		if err := f.DeleteKey(ctx, d.ID, "low"); !errors.Is(err, ErrConflict) {
			t.Fatalf("delete used key err = %v", err)
		}
		if err := f.DeleteKey(ctx, d.ID, "high"); err != nil {
			t.Fatal(err)
		}
		got, _ := f.GetDataset(ctx, d.ID)
		if len(got.Keys) != 2 {
			t.Fatalf("keys after delete = %v", got.Keys)
		}
		if err := f.DeleteKey(ctx, d.ID, "high"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("delete missing key err = %v", err)
		}
	})
}

func TestDeleteDatasetRemovesEverythingInIt(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d := seedDataset(t, f)
		other := seedDataset(t, f)
		for _, ds := range []string{d.ID, other.ID} {
			if _, _, err := f.AddItems(ctx, ds, []Item{item(1), item(2)}, Event{Kind: "mrs_added"}); err != nil {
				t.Fatal(err)
			}
			if err := f.SetLabel(ctx, ds, 42, 1, 9, "low", t0); err != nil {
				t.Fatal(err)
			}
			if err := f.Skip(ctx, ds, 42, 2, 9, t0, ""); err != nil {
				t.Fatal(err)
			}
		}
		if err := f.DeleteDataset(ctx, d.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.GetDataset(ctx, d.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("get after delete: %v", err)
		}
		for _, table := range []string{"items", "answers", "label_keys", "dataset_members", "dataset_events"} {
			var n int
			must(t, past(s, func(tx *sql.Tx) error {
				return tx.QueryRowContext(ctx, s.q("SELECT COUNT(*) FROM "+table+" WHERE dataset_id = ?"), d.ID).Scan(&n)
			}))
			if n != 0 {
				t.Errorf("%s still has %d rows for the deleted dataset", table, n)
			}
		}
		rows := 0
		if err := f.ExportRows(ctx, other.ID, func(ExportRow) error { rows++; return nil }); err != nil || rows != 2 {
			t.Fatalf("other dataset touched: %d rows, %v", rows, err)
		}
		if err := f.DeleteDataset(ctx, d.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("second delete: %v", err)
		}
	})
}

// Listing reads every dataset's keys, members and progress in a fixed number
// of queries, and each dataset gets its own.
func TestListDatasetsWithProgress(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		a := seedDataset(t, f, "low", "high")
		b := seedDataset(t, f, "yes")
		b.Members = []Member{{Kind: "group", Ref: "acme"}, {Kind: "user", Ref: "7"}}
		must(t, f.UpdateDataset(ctx, b))
		empty := seedDataset(t, f, "x")
		f.AddItems(ctx, a.ID, []Item{item(1), item(2), item(3)})
		f.AddItems(ctx, b.ID, []Item{item(1)})
		must(t, f.SetLabel(ctx, a.ID, 42, 1, 7, "low", t0))
		must(t, f.SetLabel(ctx, a.ID, 42, 2, 7, "high", t0))
		must(t, f.SetLabel(ctx, a.ID, 42, 1, 8, "low", t0))
		must(t, f.SetLabel(ctx, b.ID, 42, 1, 8, "yes", t0))
		must(t, f.Skip(ctx, b.ID, 42, 1, 7, t0, ""))
		must(t, f.Skip(ctx, a.ID, 42, 3, 9, t0, ""))

		all, err := f.ListDatasets(ctx)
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

		progress, err := f.ProgressAll(ctx, 7)
		must(t, err)
		for _, d := range []Dataset{a, b, empty} {
			want, err := f.Progress(ctx, d.ID, 7)
			must(t, err)
			if progress[d.ID] != want {
				t.Errorf("%s: ProgressAll = %+v, Progress = %+v", d.Name, progress[d.ID], want)
			}
		}
		if progress[a.ID] != (Progress{Items: 3, Mine: 2, Raters: 2, Left: 1}) {
			t.Errorf("a = %+v", progress[a.ID])
		}
		if progress[b.ID] != (Progress{Items: 1, Mine: 0, Raters: 1, Left: 0}) {
			t.Errorf("b = %+v", progress[b.ID])
		}
	})
}

func TestDatasetHiddenParts(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		d, err := f.CreateDataset(ctx, Dataset{Name: "r", OwnerID: 1, HiddenParts: []string{"title", "forge_links"}})
		if err != nil {
			t.Fatal(err)
		}
		got, err := f.GetDataset(ctx, d.ID)
		if err != nil || !reflect.DeepEqual(got.HiddenParts, []string{"title", "forge_links"}) {
			t.Fatalf("hidden = %v, err %v", got.HiddenParts, err)
		}
		got.HiddenParts = []string{"commits"}
		if err := f.UpdateDataset(ctx, got); err != nil {
			t.Fatal(err)
		}
		if got, _ = f.GetDataset(ctx, d.ID); !reflect.DeepEqual(got.HiddenParts, []string{"commits"}) {
			t.Fatalf("after update hidden = %v", got.HiddenParts)
		}
		plain, err := f.CreateDataset(ctx, Dataset{Name: "p", OwnerID: 1})
		if err != nil {
			t.Fatal(err)
		}
		if got, _ = f.GetDataset(ctx, plain.ID); got.HiddenParts == nil || len(got.HiddenParts) != 0 {
			t.Fatalf("default hidden = %#v, want []string{}", got.HiddenParts)
		}
	})
}
