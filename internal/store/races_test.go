package store

import (
	"database/sql"
	"errors"
	"testing"
	"time"
)

// Changes that meet, on Postgres. On SQLite they can't: it has one writer at a
// time (see sqlitePragmas).

// change is one that runs beside others.
type change struct {
	done chan struct{}
	err  error
}

// start runs fn, and returns when it has ended or waits for another's lock.
func start(t *testing.T, s *Store, fn func() error) *change {
	t.Helper()
	waiting := func() (n int) {
		t.Helper()
		must(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pg_stat_activity
			WHERE application_name = current_setting('application_name') AND wait_event_type = 'Lock'`).Scan(&n))
		return n
	}
	before := waiting()
	c := &change{done: make(chan struct{})}
	go func() {
		defer close(c.done)
		c.err = fn()
	}()
	for range 2000 {
		select {
		case <-c.done:
			return c
		case <-time.After(5 * time.Millisecond):
			if waiting() > before {
				return c
			}
		}
	}
	t.Fatal("the change neither ended nor waited")
	return nil
}

func (c *change) end(t *testing.T) error {
	t.Helper()
	select {
	case <-c.done:
		return c.err
	case <-time.After(10 * time.Second):
		t.Fatal("the change is still waiting")
		return nil
	}
}

// holding begins a transaction that has run query, which others then wait for.
func holding(t *testing.T, f *ForgeStore, query string) *sql.Tx {
	t.Helper()
	tx, err := f.begin(ctx, nil)
	must(t, err)
	t.Cleanup(func() { tx.Rollback() })
	_, err = tx.ExecContext(ctx, query)
	must(t, err)
	return tx
}

// A label in an answer that's being saved can't be deleted: the export would
// have a label the dataset doesn't.
func TestDeletingALabelWhileItsUsed(t *testing.T) {
	s := openPostgres(t)
	f := seedForge(t, s)
	d := seedDataset(t, f)
	_, _, err := f.AddItems(ctx, d.ID, []Item{item(1)})
	must(t, err)

	// The answer gets as far as its MR, past looking up the label.
	mr := holding(t, f, "SELECT 1 FROM items FOR UPDATE")
	answer := start(t, s, func() error { return f.SetLabel(ctx, d.ID, 42, 1, 7, "low", t0) })
	deletion := start(t, s, func() error { return f.DeleteKey(ctx, d.ID, "low") })
	must(t, mr.Rollback())
	if err := answer.end(t); err != nil {
		t.Errorf("labeling: %v", err)
	}
	if err := deletion.end(t); !errors.Is(err, ErrConflict) {
		t.Errorf("deleting the label: %v, want ErrConflict", err)
	}
}

// The same the other way round: the label goes first.
func TestUsingALabelWhileItsDeleted(t *testing.T) {
	s := openPostgres(t)
	f := seedForge(t, s)
	d := seedDataset(t, f)
	_, _, err := f.AddItems(ctx, d.ID, []Item{item(1)})
	must(t, err)

	deletion := holding(t, f, "DELETE FROM label_keys WHERE key = 'low'")
	answer := start(t, s, func() error { return f.SetLabel(ctx, d.ID, 42, 1, 7, "low", t0) })
	must(t, deletion.Commit())
	if err := answer.end(t); !errors.Is(err, ErrConflict) {
		t.Errorf("labeling: %v, want ErrConflict", err)
	}
}

func TestAddingALabelTwiceAtOnce(t *testing.T) {
	s := openPostgres(t)
	f := seedForge(t, s)
	d := seedDataset(t, f)
	first := holding(t, f, "INSERT INTO label_keys (forge_id, dataset_id, key, position) VALUES ('"+f.id+"', '"+d.ID+"', 'new', 3)")
	second := start(t, s, func() error { return f.AddKey(ctx, d.ID, "new") })
	must(t, first.Commit())
	if err := second.end(t); !errors.Is(err, ErrConflict) {
		t.Errorf("the second: %v, want ErrConflict", err)
	}
}

// datasetChanges are the changes to a dataset with MR 1 and the label "low".
// Each is recorded in its history, or belongs to an MR.
var datasetChanges = map[string]func(f *ForgeStore, id string) error{
	"add MRs": func(f *ForgeStore, id string) error {
		_, _, err := f.AddItems(ctx, id, []Item{item(2)}, Event{At: t0, By: rita, Kind: "mrs_added"})
		return err
	},
	"label an MR": func(f *ForgeStore, id string) error { return f.SetLabel(ctx, id, 42, 1, 7, "high", t0) },
	"skip an MR":  func(f *ForgeStore, id string) error { return f.Skip(ctx, id, 42, 1, 7, t0, "") },
	"change its settings": func(f *ForgeStore, id string) error {
		return f.UpdateDataset(ctx, Dataset{ID: id, Name: "new", Members: []Member{{Kind: "user", Ref: "9"}}}, Event{At: t0, By: rita, Kind: "renamed"})
	},
	"add a label": func(f *ForgeStore, id string) error {
		return f.AddKey(ctx, id, "new", Event{At: t0, By: rita, Kind: "label_added"})
	},
	"retire a label": func(f *ForgeStore, id string) error {
		return f.SetKeyRetired(ctx, id, "low", true, Event{At: t0, By: rita, Kind: "label_retired"})
	},
	"delete a label": func(f *ForgeStore, id string) error {
		return f.DeleteKey(ctx, id, "low", Event{At: t0, By: rita, Kind: "label_deleted"})
	},
}

// A change to a dataset that's being deleted finds no dataset, rather than
// fail halfway.
func TestChangingADatasetWhileItsDeleted(t *testing.T) {
	s := openPostgres(t)
	for name, fn := range datasetChanges {
		t.Run(name, func(t *testing.T) {
			f := seedForge(t, s)
			d := seedDataset(t, f)
			_, _, err := f.AddItems(ctx, d.ID, []Item{item(1)})
			must(t, err)
			deletion := holding(t, f, "DELETE FROM datasets")
			c := start(t, s, func() error { return fn(f, d.ID) })
			must(t, deletion.Commit())
			if err := c.end(t); !errors.Is(err, ErrNotFound) {
				t.Errorf("%v, want ErrNotFound", err)
			}
		})
	}
}

// The other way round: the deletion waits for the change, and takes what it
// wrote along. Neither waits for the other.
func TestDeletingADatasetWhileItsChanged(t *testing.T) {
	s := openPostgres(t)
	for name, fn := range datasetChanges {
		t.Run(name, func(t *testing.T) {
			f := seedForge(t, s)
			d := seedDataset(t, f)
			_, _, err := f.AddItems(ctx, d.ID, []Item{item(1)})
			must(t, err)
			// Both get as far as the label or the MR, if they use it.
			held := holding(t, f, "SELECT 1 FROM label_keys WHERE key = 'low' FOR UPDATE")
			_, err = held.ExecContext(ctx, "SELECT 1 FROM items FOR UPDATE")
			must(t, err)
			c := start(t, s, func() error { return fn(f, d.ID) })
			deletion := start(t, s, func() error { return f.DeleteDataset(ctx, d.ID) })
			must(t, held.Rollback())
			if err := c.end(t); err != nil {
				t.Errorf("the change: %v", err)
			}
			if err := deletion.end(t); err != nil {
				t.Errorf("the deletion: %v", err)
			}
			if got := rowsOf(t, s, f.id); len(got) != 1 || len(got["forges"]) != 1 {
				t.Errorf("left: %v, want only the forge", got)
			}
		})
	}
}
