package store

import (
	"database/sql"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The store's queries all filter by forge. These tests use ones that don't, as
// a mistake would: on Postgres, row-level security still keeps forges apart.

// forgesSeen returns the forges whose rows a query without a filter sees.
func forgesSeen(t *testing.T, db querier, table string) []string {
	t.Helper()
	rows, err := db.QueryContext(ctx, "SELECT DISTINCT forge_id FROM "+table+" ORDER BY forge_id")
	must(t, err)
	defer rows.Close()
	seen := []string{}
	for rows.Next() {
		var id string
		must(t, rows.Scan(&id))
		seen = append(seen, id)
	}
	must(t, rows.Err())
	return seen
}

func TestUnfilteredQuerySeesOneForge(t *testing.T) {
	dsn := postgresDSN(t)
	s, err := Open(ctx, dsn)
	must(t, err)
	defer s.Close()
	// Someone connecting as Pullabel's role, without saying for which forge.
	other, err := sql.Open("pgx", dsn)
	must(t, err)
	defer other.Close()
	a, b := seedForge(t, s), seedForge(t, s)
	seedEverything(t, a)
	seedEverything(t, b)
	both := []string{a.id, b.id}
	slices.Sort(both)
	for _, table := range tables(t, s) {
		if table == "forges" {
			continue
		}
		must(t, s.Forge("*").read(ctx, func(db querier) error {
			if got := forgesSeen(t, db, table); !reflect.DeepEqual(got, both) {
				t.Errorf("%s: for every forge, it sees %v, want %v", table, got, both)
			}
			return nil
		}))
		must(t, a.read(ctx, func(db querier) error {
			if got := forgesSeen(t, db, table); !reflect.DeepEqual(got, []string{a.id}) {
				t.Errorf("%s: reading for %s, it sees %v", table, a.id, got)
			}
			return nil
		}))
		must(t, a.write(ctx, func(tx *sql.Tx) error {
			if got := forgesSeen(t, tx, table); !reflect.DeepEqual(got, []string{a.id}) {
				t.Errorf("%s: writing for %s, it sees %v", table, a.id, got)
			}
			return nil
		}))
		if got := forgesSeen(t, other, table); len(got) != 0 {
			t.Errorf("%s: for no forge in particular, it sees %v, want none", table, got)
		}
	}
}

func TestCannotWriteToAnotherForge(t *testing.T) {
	s := openPostgres(t)
	a, b := seedForge(t, s), seedForge(t, s)
	seedEverything(t, a)
	seedEverything(t, b)
	before := rowsOf(t, s, b.id)
	for what, query := range map[string]string{
		"a new dataset":   "INSERT INTO datasets (forge_id, id, name, owner_id, source_project_ids, hidden_parts, created_at) VALUES (?, 'new', 'new', 1, '[]', '[]', '')",
		"its own session": "UPDATE sessions SET forge_id = ?",
	} {
		err := a.write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, s.q(query), b.id)
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "row-level security") {
			t.Errorf("giving another forge %s: %v, want it refused", what, err)
		}
	}
	// Without a filter, these reach its own rows only.
	must(t, a.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE items SET merge_sha = 'changed'"); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM sessions")
		return err
	}))
	if after := rowsOf(t, s, b.id); !reflect.DeepEqual(after, before) {
		t.Errorf("the other forge's rows changed\nbefore: %v\nafter:  %v", before, after)
	}
	if own := rowsOf(t, s, a.id); len(own["sessions"]) != 0 || !strings.Contains(own["items"][0], "changed") {
		t.Errorf("its own rows didn't: %v", own)
	}
}

// unprotected lists the tables row-level security doesn't cover. forges is
// fine without: it has no forge_id, and everyone may read the connections.
func unprotected(t *testing.T, s *Store) []string {
	t.Helper()
	out := []string{}
	for _, table := range tables(t, s) {
		var enabled, forced bool
		must(t, s.db.QueryRowContext(ctx, "SELECT relrowsecurity, relforcerowsecurity FROM pg_class WHERE oid = $1::regclass", table).Scan(&enabled, &forced))
		if !enabled || !forced {
			out = append(out, table)
		}
	}
	return out
}

func TestEveryTableIsProtected(t *testing.T) {
	if got := unprotected(t, openPostgres(t)); !reflect.DeepEqual(got, []string{"forges"}) {
		t.Errorf("unprotected tables: %v, want only forges", got)
	}
}

// A connection goes back to the pool after each transaction, and may serve
// another forge next.
func TestSettingDoesNotOutliveTheTransaction(t *testing.T) {
	s := openPostgres(t)
	s.db.SetMaxOpenConns(1)
	f := seedForge(t, s)
	seedEverything(t, f)
	failed := errors.New("failed")
	for what, run := range map[string]func() error{
		"a read":         func() error { return f.read(ctx, func(querier) error { return nil }) },
		"a write":        func() error { return f.write(ctx, func(*sql.Tx) error { return nil }) },
		"a failed write": func() error { return f.write(ctx, func(*sql.Tx) error { return failed }) },
	} {
		if err := run(); err != nil && err != failed {
			t.Fatal(err)
		}
		if got := forgesSeen(t, s.db, "datasets"); len(got) != 0 {
			t.Errorf("after %s, the connection still sees %v", what, got)
		}
	}
}

// Migrations run for every forge, and the tables they add are protected.
func TestNextMigration(t *testing.T) {
	s := openPostgres(t)
	a, b := seedForge(t, s), seedForge(t, s)
	seedEverything(t, a)
	seedEverything(t, b)
	released := migrations
	t.Cleanup(func() { migrations = released })
	migrations = append(slices.Clone(released),
		"UPDATE datasets SET name = 'changed'; CREATE TABLE notes (forge_id TEXT NOT NULL REFERENCES forges(id) ON DELETE CASCADE, body TEXT NOT NULL)")
	must(t, s.Migrate(ctx))
	for _, f := range []*ForgeStore{a, b} {
		if all, err := f.ListDatasets(ctx); err != nil || len(all) != 1 || all[0].Name != "changed" {
			t.Errorf("%s: %+v, %v, want the migration's change", f.id, all, err)
		}
	}
	if got := unprotected(t, s); !reflect.DeepEqual(got, []string{"forges"}) {
		t.Errorf("unprotected tables: %v, want only forges", got)
	}
}

func TestBypassesRowSecurity(t *testing.T) {
	bypasses := func(what string, s *Store, want bool) {
		t.Helper()
		if got, err := s.BypassesRowSecurity(ctx); err != nil || got != want {
			t.Errorf("%s: %v, %v, want %v", what, got, err, want)
		}
	}
	bypasses("SQLite", openSQLiteMem(t), false)
	bypasses("an ordinary role", openPostgres(t), false)
	admin := postgresAdmin(t)
	admin.SetMaxOpenConns(1) // so that SET ROLE applies to every query
	for _, can := range []string{"SUPERUSER", "BYPASSRLS"} {
		role := "pullabel_" + newID()[:8]
		run := func(query string) {
			if _, err := admin.ExecContext(ctx, query); err != nil {
				t.Errorf("%s: %v", query, err)
			}
		}
		run("CREATE ROLE " + role + " " + can)
		run("SET ROLE " + role)
		bypasses("a role with "+can, &Store{db: admin, d: postgres}, true)
		run("RESET ROLE")
		run("DROP ROLE " + role)
	}
}
