// Package store persists datasets, label keys, MR references and labels in
// Postgres or SQLite. It never stores MR content.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

type dialect int

const (
	sqlite dialect = iota
	postgres
)

//go:embed schema.sql
var schemaSQL string

//go:embed history.sql
var historySQL string

//go:embed skip_times.sql
var skipTimesSQL string

//go:embed skip_reasons.sql
var skipReasonsSQL string

//go:embed revisions.sql
var revisionsSQL string

//go:embed replaced.sql
var replacedSQL string

//go:embed instance.sql
var instanceSQL string

// migrations[i] takes the schema from version i to version i+1. Append new
// steps; never edit a released one.
var migrations = []string{schemaSQL, historySQL, skipTimesSQL, skipReasonsSQL, instanceSQL, revisionsSQL, replacedSQL}

// migrationLockID is an arbitrary constant for pg_advisory_lock.
const migrationLockID int64 = 0x70756c6c6162

type Store struct {
	db *sql.DB
	d  dialect
}

// Open connects to dsn and runs migrations. Accepted forms:
// postgres://… or postgresql://…, sqlite:///abs/path.db, sqlite::memory:.
func Open(ctx context.Context, dsn string) (*Store, error) {
	return openAt(ctx, dsn, len(migrations))
}

// openAt opens dsn and migrates it to schema version upTo (tests use it to
// build databases as earlier releases left them).
func openAt(ctx context.Context, dsn string, upTo int) (*Store, error) {
	var (
		db  *sql.DB
		d   dialect
		err error
	)
	switch {
	case strings.HasPrefix(dsn, "postgres://"), strings.HasPrefix(dsn, "postgresql://"):
		d = postgres
		db, err = sql.Open("pgx", dsn)
	case dsn == "sqlite::memory:":
		d = sqlite
		db, err = sql.Open("sqlite", "file::memory:?"+sqlitePragmas)
		if err == nil {
			db.SetMaxOpenConns(1)
		}
	case strings.HasPrefix(dsn, "sqlite://"):
		d = sqlite
		db, err = sql.Open("sqlite", "file:"+strings.TrimPrefix(dsn, "sqlite://")+"?"+sqlitePragmas+"&_pragma=journal_mode(WAL)")
	default:
		return nil, fmt.Errorf("unsupported DATABASE_URL (want postgres://, sqlite:///path or sqlite::memory:)")
	}
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, d: d}
	if err := s.migrateTo(ctx, upTo); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

// _txlock=immediate makes every SQLite transaction take the write lock at
// BEGIN, which serialises label writes the way SELECT … FOR UPDATE does on Postgres.
const sqlitePragmas = "_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)&_txlock=immediate"

func (s *Store) Close() error                   { return s.db.Close() }
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// Migrate brings the schema up to date. On Postgres it holds an advisory lock
// so replicas starting together don't race.
func (s *Store) Migrate(ctx context.Context) error {
	return s.migrateTo(ctx, len(migrations))
}

func (s *Store) migrateTo(ctx context.Context, upTo int) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if s.d == postgres {
		if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", migrationLockID); err != nil {
			return err
		}
		defer conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", migrationLockID)
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)"); err != nil {
		return err
	}
	var current int
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_version").Scan(&current); err != nil {
		return err
	}
	for v := current; v < upTo; v++ {
		for _, stmt := range strings.Split(migrations[v], ";") {
			if strings.TrimSpace(stripComments(stmt)) == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("migration %d: %w in: %s", v+1, err, strings.TrimSpace(stmt))
			}
		}
		if _, err := tx.ExecContext(ctx, s.q("INSERT INTO schema_version (version) VALUES (?)"), v+1); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func stripComments(stmt string) string {
	var b strings.Builder
	for _, line := range strings.Split(stmt, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func (s *Store) q(query string) string { return rebind(s.d, query) }

// rebind turns ? placeholders into $n for Postgres, leaving quoted strings alone.
func rebind(d dialect, query string) string {
	if d != postgres {
		return query
	}
	var b strings.Builder
	n, inQuote := 0, false
	for _, r := range query {
		switch {
		case r == '\'':
			inQuote = !inQuote
			b.WriteRune(r)
		case r == '?' && !inQuote:
			n++
			b.WriteString("$" + strconv.Itoa(n))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// timeLayout is fixed-width so stored times compare correctly as text in SQL.
const timeLayout = "2006-01-02T15:04:05.000000000Z"

func formatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

func parseTime(s string) (time.Time, error) { return time.Parse(time.RFC3339Nano, s) }

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
