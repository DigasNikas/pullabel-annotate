package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/forge"
)

var ctx = context.Background()

// eachStore runs fn against a fresh SQLite store and, when
// PULLABEL_TEST_POSTGRES_URL is set, a fresh Postgres schema.
func eachStore(t *testing.T, fn func(t *testing.T, s *Store)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) { fn(t, openSQLiteMem(t)) })
	if os.Getenv("PULLABEL_TEST_POSTGRES_URL") != "" {
		t.Run("postgres", func(t *testing.T) { fn(t, openPostgres(t)) })
	}
}

func openSQLiteMem(t *testing.T) *Store {
	t.Helper()
	s, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func sqliteFileDSN(t *testing.T) string {
	return "sqlite://" + filepath.Join(t.TempDir(), "pullabel.db")
}

// postgresDSN creates an empty schema and returns a DSN whose search_path
// points at it. It connects as an ordinary role, pullabel_app, because row-level
// security doesn't apply to the superuser in PULLABEL_TEST_POSTGRES_URL.
func postgresDSN(t *testing.T) string {
	t.Helper()
	const role = "pullabel_app"
	admin := postgresAdmin(t)
	// This fails when it's there already, or another package's tests add it now.
	admin.Exec("CREATE ROLE " + role + " LOGIN PASSWORD '" + role + "'")
	b := make([]byte, 6)
	rand.Read(b)
	schema := "t_" + hex.EncodeToString(b)
	if _, err := admin.Exec("CREATE SCHEMA " + schema + " AUTHORIZATION " + role); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec("DROP SCHEMA " + schema + " CASCADE") })
	u, err := url.Parse(os.Getenv("PULLABEL_TEST_POSTGRES_URL"))
	must(t, err)
	u.User = url.UserPassword(role, role)
	q := u.Query()
	q.Set("search_path", schema)
	q.Set("application_name", schema) // tells this test's connections from others
	u.RawQuery = q.Encode()
	return u.String()
}

// postgresAdmin connects as the superuser in PULLABEL_TEST_POSTGRES_URL, and
// skips the test without one.
func postgresAdmin(t *testing.T) *sql.DB {
	t.Helper()
	base := os.Getenv("PULLABEL_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("PULLABEL_TEST_POSTGRES_URL not set")
	}
	admin, err := sql.Open("pgx", base)
	must(t, err)
	t.Cleanup(func() { admin.Close() })
	return admin
}

func openPostgres(t *testing.T) *Store {
	t.Helper()
	s, err := Open(ctx, postgresDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

var t0 = time.Date(2026, 11, 30, 14, 2, 11, 0, time.UTC)

// addForge adds a GitLab connection with a slug of its own.
func addForge(t *testing.T, s *Store) forge.Conn {
	t.Helper()
	c, err := s.AddForge(ctx, forge.Conn{
		Slug: "forge-" + newID()[:8], Name: "GitLab", Kind: "gitlab", URL: "https://gitlab.example.com",
		ClientID: "client-1", AllowedGroups: []string{"*"},
	})
	must(t, err)
	return c
}

// seedForge adds a forge and returns the store for it.
func seedForge(t *testing.T, s *Store) *ForgeStore {
	t.Helper()
	return s.Forge(addForge(t, s).ID)
}

func seedDataset(t *testing.T, f *ForgeStore, keys ...string) Dataset {
	t.Helper()
	if len(keys) == 0 {
		keys = []string{"low", "medium", "high"}
	}
	var ks []Key
	for _, k := range keys {
		ks = append(ks, Key{Key: k})
	}
	d, err := f.CreateDataset(ctx, Dataset{
		Name:             "risk",
		OwnerID:          1,
		SourceProjectIDs: []int64{42},
		Keys:             ks,
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// seedEverything puts at least one row in every table for a forge: a dataset
// with a rater and history, MR 1 labeled and MR 2 skipped by rater 7, and a
// session for alice.
func seedEverything(t *testing.T, f *ForgeStore) Dataset {
	t.Helper()
	d, err := f.CreateDataset(ctx, Dataset{
		Name: "risk", OwnerID: 1, SourceProjectIDs: []int64{42},
		Keys:    []Key{{Key: "low"}, {Key: "high"}},
		Members: []Member{{Kind: "user", Ref: "7"}},
	}, Event{At: t0, By: rita, Kind: "created"})
	must(t, err)
	_, _, err = f.AddItems(ctx, d.ID, []Item{item(1), item(2)})
	must(t, err)
	must(t, f.SetLabel(ctx, d.ID, 42, 1, 7, "low", t0))
	must(t, f.Skip(ctx, d.ID, 42, 2, 7, t0, SkipNoAccess))
	must(t, f.CreateSession(ctx, Session{ID: sessionOf(f), UserID: 7, Username: "alice", ExpiresAt: t0.Add(time.Hour)}))
	return d
}

// sessionOf is the cookie value of the session seedEverything made on f.
func sessionOf(f *ForgeStore) string { return "cookie-" + f.id }

func item(iid int64) Item {
	return Item{ProjectID: 42, MRIID: iid, MergeSHA: "abcdef1", HeadSHA: "1111111", SampledBy: "random"}
}

// past runs plain SQL on every forge's rows, past the store's own queries.
func past(s *Store, fn func(tx *sql.Tx) error) error { return s.Forge("*").write(ctx, fn) }

// tables lists the tables with forges' data, so that one added later can't be
// missed by a test. schema_version and admin_sessions have none.
func tables(t *testing.T, s *Store) []string {
	t.Helper()
	query := "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name"
	if s.d == postgres {
		query = "SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() ORDER BY table_name"
	}
	rows, err := s.db.QueryContext(ctx, query)
	must(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		must(t, rows.Scan(&name))
		if name != "schema_version" && name != "admin_sessions" {
			out = append(out, name)
		}
	}
	must(t, rows.Err())
	return out
}

// rowsOf returns what the database holds for one forge: the rows of every
// table, each as text, by table.
func rowsOf(t *testing.T, s *Store, forgeID string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, table := range tables(t, s) {
		column := "forge_id"
		if table == "forges" {
			column = "id"
		}
		must(t, past(s, func(tx *sql.Tx) error {
			rows, err := tx.QueryContext(ctx, s.q("SELECT * FROM "+table+" WHERE "+column+" = ?"), forgeID)
			if err != nil {
				return err
			}
			defer rows.Close()
			columns, err := rows.Columns()
			if err != nil {
				return err
			}
			for rows.Next() {
				values, pointers := make([]any, len(columns)), make([]any, len(columns))
				for i := range values {
					pointers[i] = &values[i]
				}
				if err := rows.Scan(pointers...); err != nil {
					return err
				}
				out[table] = append(out[table], fmt.Sprint(values))
			}
			return rows.Err()
		}))
		slices.Sort(out[table])
	}
	return out
}

// copyRows gives one forge everything another has, under the same IDs.
func copyRows(t *testing.T, s *Store, from, to string) {
	t.Helper()
	// Tables whose rows others point at come first.
	order := []string{"datasets", "items"}
	for _, table := range tables(t, s) {
		if table != "forges" && !slices.Contains(order, table) {
			order = append(order, table)
		}
	}
	for _, table := range order {
		must(t, past(s, func(tx *sql.Tx) error {
			rows, err := tx.QueryContext(ctx, "SELECT * FROM "+table+" WHERE 1 = 0")
			if err != nil {
				return err
			}
			columns, err := rows.Columns()
			rows.Close()
			if err != nil {
				return err
			}
			rest := strings.Join(slices.DeleteFunc(columns, func(c string) bool { return c == "forge_id" }), ", ")
			_, err = tx.ExecContext(ctx, s.q("INSERT INTO "+table+" (forge_id, "+rest+") SELECT '"+to+"', "+rest+" FROM "+table+" WHERE forge_id = ?"), from)
			return err
		}))
	}
}
