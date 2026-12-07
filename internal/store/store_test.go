package store

import (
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
		defer s.Close()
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
