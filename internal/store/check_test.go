package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Check looks without changing anything: no file is created, nothing migrated.
func TestCheck(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "p.db")
	s, err := Open(ctx, "sqlite://"+existing)
	must(t, err)
	s.Close()
	before, _ := os.ReadDir(dir)

	if detail, err := Check(ctx, "sqlite://"+existing); err != nil || !strings.Contains(detail, existing) {
		t.Errorf("existing file: %q, %v", detail, err)
	}
	fresh := filepath.Join(dir, "new.db")
	if detail, err := Check(ctx, "sqlite://"+fresh); err != nil || !strings.Contains(detail, "created") {
		t.Errorf("new file in an existing directory: %q, %v", detail, err)
	}
	if _, err := Check(ctx, "sqlite://"+filepath.Join(dir, "missing", "p.db")); err == nil {
		t.Error("a directory that doesn't exist must fail")
	}
	if _, err := Check(ctx, "postgres://u:p@127.0.0.1:1/none?connect_timeout=2"); err == nil {
		t.Error("a Postgres nobody answers on must fail")
	}
	if _, err := Check(ctx, "mysql://x"); err == nil {
		t.Error("an unsupported URL must fail")
	}
	after, _ := os.ReadDir(dir)
	if len(after) != len(before) {
		t.Errorf("Check changed the directory: %d entries before, %d after", len(before), len(after))
	}
}

// forgeSlugs lists the slugs in a database through Peek.
func forgeSlugs(t *testing.T, dsn string) []string {
	t.Helper()
	s, err := Peek(ctx, dsn)
	must(t, err)
	defer s.Close()
	forges, err := s.Forges(ctx)
	must(t, err)
	slugs := []string{}
	for _, c := range forges {
		slugs = append(slugs, c.Slug)
	}
	return slugs
}

// fileNames lists what's in a directory.
func fileNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	must(t, err)
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// Peek reads what's there. It doesn't create a database, or leave anything
// beside one.
func TestPeekSQLite(t *testing.T) {
	dir := t.TempDir()
	for _, none := range []string{"new.db", "missing/new.db"} {
		if got := forgeSlugs(t, "sqlite://"+filepath.Join(dir, none)); len(got) != 0 {
			t.Errorf("%s: forges %v", none, got)
		}
	}
	if got := fileNames(t, dir); len(got) != 0 {
		t.Errorf("peeking at no database made %v", got)
	}

	path := filepath.Join(dir, "p.db")
	s, err := Open(ctx, "sqlite://"+path)
	must(t, err)
	one := addForge(t, s)
	// The server has it open, and the forge may be only in the file beside it.
	if got := forgeSlugs(t, "sqlite://"+path); !slices.Equal(got, []string{one.Slug}) {
		t.Errorf("while it's in use: %v, want %v", got, one.Slug)
	}
	two := addForge(t, s) // peeking doesn't get in its way
	s.Close()

	before, err := os.ReadFile(path)
	must(t, err)
	if got := forgeSlugs(t, "sqlite://"+path); len(got) != 2 || !slices.Contains(got, two.Slug) {
		t.Errorf("after: %v, want %v and %v", got, one.Slug, two.Slug)
	}
	if got := fileNames(t, dir); !slices.Equal(got, []string{"p.db"}) {
		t.Errorf("files after = %v, want only p.db", got)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Error("peeking changed the database")
	}
}

func TestPeekPostgres(t *testing.T) {
	dsn := postgresDSN(t)
	if got := forgeSlugs(t, dsn); len(got) != 0 {
		t.Errorf("an empty database has forges %v", got)
	}
	s, err := openAt(ctx, dsn, 0)
	must(t, err)
	defer s.Close()
	if got := tables(t, s); len(got) != 0 {
		t.Errorf("peeking made the tables %v", got)
	}
	// Opened now, and still without a migration.
	if got := forgeSlugs(t, dsn); len(got) != 0 || len(tables(t, s)) != 0 {
		t.Errorf("before the first migration: forges %v, tables %v", got, tables(t, s))
	}
	must(t, s.Migrate(ctx))
	one := addForge(t, s)
	if got := forgeSlugs(t, dsn); !slices.Equal(got, []string{one.Slug}) {
		t.Errorf("forges = %v, want %v", got, one.Slug)
	}
}

func TestPeekRefusesANewerSchema(t *testing.T) {
	dsns := map[string]func(*testing.T) string{"sqlite": sqliteFileDSN}
	if os.Getenv("PULLABEL_TEST_POSTGRES_URL") != "" {
		dsns["postgres"] = postgresDSN
	}
	for name, newDSN := range dsns {
		t.Run(name, func(t *testing.T) {
			dsn := newDSN(t)
			s, err := Open(ctx, dsn)
			must(t, err)
			defer s.Close()
			_, err = s.db.Exec("INSERT INTO schema_version VALUES (99)")
			must(t, err)
			if _, err := Peek(ctx, dsn); !errors.Is(err, ErrNewerSchema) {
				t.Errorf("err = %v, want ErrNewerSchema", err)
			}
		})
	}
	if _, err := Peek(ctx, "postgres://u:p@127.0.0.1:1/none?connect_timeout=2"); err == nil {
		t.Error("a Postgres nobody answers on must fail")
	}
}
