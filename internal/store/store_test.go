package store

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestRebind(t *testing.T) {
	got := rebind(postgres, "a=? AND b=? AND c='?'")
	if want := "a=$1 AND b=$2 AND c='?'"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if got := rebind(sqlite, "a=?"); got != "a=?" {
		t.Fatalf("sqlite rebind changed query: %q", got)
	}
}

func schemaVersionRows(t *testing.T, s *Store) (n, version int) {
	t.Helper()
	if err := s.db.QueryRow("SELECT COUNT(*), COALESCE(MAX(version),0) FROM schema_version").Scan(&n, &version); err != nil {
		t.Fatal(err)
	}
	return
}

func TestMigrateIdempotent(t *testing.T) {
	dsn := sqliteFileDSN(t)
	for i := 0; i < 2; i++ {
		s, err := Open(ctx, dsn)
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		n, v := schemaVersionRows(t, s)
		// One row per migration step, applied once.
		if n != len(migrations) || v != len(migrations) {
			t.Fatalf("schema_version rows=%d version=%d, want %d", n, v, len(migrations))
		}
		s.Close()
	}
}

func TestMigrateConcurrent(t *testing.T) {
	dsn := postgresDSN(t)
	var wg sync.WaitGroup
	errs := make(chan error, 5)
	stores := make(chan *Store, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := Open(ctx, dsn)
			if err != nil {
				errs <- err
				return
			}
			stores <- s
		}()
	}
	wg.Wait()
	close(errs)
	close(stores)
	for err := range errs {
		t.Fatal(err)
	}
	var first *Store
	for s := range stores {
		if first == nil {
			first = s
		}
		t.Cleanup(func() { s.Close() })
	}
	if n, _ := schemaVersionRows(t, first); n != len(migrations) {
		t.Fatalf("schema_version rows = %d, want %d", n, len(migrations))
	}
}

func TestPing(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		if err := s.Ping(ctx); err != nil {
			t.Fatal(err)
		}
		s.Close()
		if err := s.Ping(ctx); err == nil {
			t.Fatal("ping after close should fail")
		}
	})
}

// A migration is run as written: semicolons in comments and string literals
// don't split it, and a failing statement rolls the whole step back.
func TestMigrationsRunWhole(t *testing.T) {
	orig := migrations
	t.Cleanup(func() { migrations = orig })
	migrations = append(append([]string{}, orig...), `-- A comment; with a semicolon.
CREATE TABLE semi (v TEXT NOT NULL DEFAULT 'a;b');
INSERT INTO semi DEFAULT VALUES;`)
	dsns := map[string]func(*testing.T) string{"sqlite": sqliteFileDSN}
	if os.Getenv("PULLABEL_TEST_POSTGRES_URL") != "" {
		dsns["postgres"] = postgresDSN
	}
	for name, dsn := range dsns {
		t.Run(name, func(t *testing.T) {
			s, err := Open(ctx, dsn(t))
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			var v string
			if err := s.db.QueryRow("SELECT v FROM semi").Scan(&v); err != nil || v != "a;b" {
				t.Fatalf("v = %q, %v", v, err)
			}
		})
	}

	migrations = append(append([]string{}, orig...), "CREATE TABLE half (v TEXT);\nNOT SQL;")
	s, err := openAt(ctx, "sqlite::memory:", len(orig))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Migrate(ctx); err == nil || !strings.Contains(err.Error(), "migration "+strconv.Itoa(len(migrations))) {
		t.Fatalf("broken migration: err = %v", err)
	}
	if _, err := s.db.Exec("SELECT * FROM half"); err == nil {
		t.Error("the failed migration's first statement stayed")
	}
	if _, v := schemaVersionRows(t, s); v != len(orig) {
		t.Errorf("version = %d after a failed migration", v)
	}
}

// A database that can't be written to fails when it's opened, not when the first
// person signs in. That's how one looks that root made for a server with a user
// of its own.
func TestOpenNeedsToWrite(t *testing.T) {
	dsn := sqliteFileDSN(t)
	s, err := Open(ctx, dsn)
	must(t, err)
	must(t, s.Close())
	// Tests run as root, which may write to any file. SQLite doesn't write to one
	// with a write format, its 19th byte, that it doesn't know.
	f, err := os.OpenFile(strings.TrimPrefix(dsn, "sqlite://"), os.O_RDWR, 0)
	must(t, err)
	_, err = f.WriteAt([]byte{3}, 18)
	must(t, err)
	must(t, f.Close())
	if s, err := Open(ctx, dsn); err == nil {
		s.Close()
		t.Error("opened a database that can't be written to")
	}
	if _, err := Peek(ctx, dsn); err != nil {
		t.Errorf("looking at it: %v", err)
	}
}

// A database that this version can't use isn't touched, and the error says what
// it is. Those from before forge connections counted their migrations from 1
// too, so the number alone doesn't tell.
func TestOtherVersionsAreRefused(t *testing.T) {
	dsns := map[string]func(*testing.T) string{"sqlite": sqliteFileDSN}
	if os.Getenv("PULLABEL_TEST_POSTGRES_URL") != "" {
		dsns["postgres"] = postgresDSN
	}
	for name, newDSN := range dsns {
		for what, c := range map[string]struct {
			setup string
			want  error
		}{
			"from later":                   {"CREATE TABLE forges (id TEXT); INSERT INTO schema_version VALUES (1), (99)", ErrNewerSchema},
			"from 0.6":                     {"INSERT INTO schema_version VALUES (1), (2), (3), (4), (5), (6), (7), (8)", ErrOldSchema},
			"from before, as far as today": {"INSERT INTO schema_version VALUES (" + strconv.Itoa(len(migrations)) + ")", ErrOldSchema},
		} {
			t.Run(name+" "+what, func(t *testing.T) {
				dsn := newDSN(t)
				s, err := openAt(ctx, dsn, 0)
				must(t, err)
				defer s.Close()
				_, err = s.db.Exec("CREATE TABLE datasets (id TEXT PRIMARY KEY); INSERT INTO datasets VALUES ('kept'); " + c.setup)
				must(t, err)
				before := tables(t, s)
				for how, open := range map[string]func(context.Context, string) (*Store, error){"open": Open, "peek": Peek} {
					opened, err := open(ctx, dsn)
					if !errors.Is(err, c.want) {
						t.Errorf("%s: %v, want %v", how, err, c.want)
					}
					if err == nil {
						opened.Close()
					}
				}
				if got := tables(t, s); !slices.Equal(got, before) {
					t.Errorf("tables after = %v, want %v", got, before)
				}
				var id string
				if err := s.db.QueryRow("SELECT id FROM datasets").Scan(&id); err != nil || id != "kept" {
					t.Errorf("its data: %q, %v", id, err)
				}
			})
		}
	}
}
