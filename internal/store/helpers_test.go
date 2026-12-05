package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

// postgresDSN creates an empty schema and returns a DSN whose search_path points at it.
func postgresDSN(t *testing.T) string {
	t.Helper()
	base := os.Getenv("PULLABEL_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("PULLABEL_TEST_POSTGRES_URL not set")
	}
	b := make([]byte, 6)
	rand.Read(b)
	schema := "t_" + hex.EncodeToString(b)
	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		admin.Exec("DROP SCHEMA " + schema + " CASCADE")
		admin.Close()
	})
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return base + sep + "search_path=" + schema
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

func seedDataset(t *testing.T, s *Store, ratersPerMR int, keys ...string) Dataset {
	t.Helper()
	if len(keys) == 0 {
		keys = []string{"low", "medium", "high"}
	}
	var ks []Key
	for _, k := range keys {
		ks = append(ks, Key{Key: k})
	}
	d, err := s.CreateDataset(ctx, Dataset{
		Name:             "risk",
		OwnerID:          1,
		RatersPerMR:      ratersPerMR,
		SourceProjectIDs: []int64{42},
		Keys:             ks,
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func item(iid int64) Item {
	return Item{ProjectID: 42, MRIID: iid, MergeSHA: "abcdef1", SampledBy: "random"}
}
