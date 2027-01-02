// Package store persists forge connections, and each one's datasets, MR
// references, labels and sessions, in Postgres or SQLite. It never stores MR
// content.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
	// ErrNewerSchema: the database has more migrations than this version knows.
	ErrNewerSchema = errors.New("the database is from a newer version of Pullabel; run that one, or start with an empty database")
	// ErrOldSchema: the database is from before forge connections, which were
	// in no release before 0.7. Nothing converts it.
	ErrOldSchema = errors.New("the database is from Pullabel 0.6 or earlier, which this version can't use; start with an empty one")
)

type dialect int

const (
	sqlite dialect = iota
	postgres
)

//go:embed schema.sql
var schemaSQL string

//go:embed admin.sql
var adminSQL string

//go:embed rls.sql
var rowSecuritySQL string

// migrations[i] takes the schema from version i to version i+1. Append new
// steps; never edit a released one.
var migrations = []string{schemaSQL, adminSQL}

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
	s, err := connect(dsn, "&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	if err := s.migrateTo(ctx, upTo); err != nil {
		s.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

// Peek opens a database to read the forges in it. Unlike Open, it doesn't make
// or migrate one: where there's none yet, the store it returns is empty.
func Peek(ctx context.Context, dsn string) (*Store, error) {
	if path, ok := strings.CutPrefix(dsn, "sqlite://"); ok {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return Open(ctx, "sqlite::memory:")
		}
	}
	// SQLite makes files beside a database to read it, and deletes them only
	// if it may write: hence rw, which doesn't make the database itself.
	s, err := connect(dsn, "&mode=rw&_pragma=query_only(1)")
	if err != nil {
		return nil, err
	}
	version, err := s.version(ctx, s.db)
	if err == nil && version > 0 {
		return s, nil
	}
	s.Close()
	if err != nil {
		return nil, err
	}
	return Open(ctx, "sqlite::memory:")
}

// connect opens dsn as it is. fileOptions are for a SQLite file only.
func connect(dsn, fileOptions string) (*Store, error) {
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
		db, err = sql.Open("sqlite", "file:"+strings.TrimPrefix(dsn, "sqlite://")+"?"+sqlitePragmas+fileOptions)
	default:
		return nil, fmt.Errorf("unsupported DATABASE_URL (want postgres://, sqlite:///path or sqlite::memory:)")
	}
	if err != nil {
		return nil, err
	}
	return &Store{db: db, d: d}, nil
}

// version is how many migrations the database has had, 0 when it's empty. The
// error is ErrNewerSchema or ErrOldSchema for one that this version can't use.
func (s *Store) version(ctx context.Context, db querier) (int, error) {
	has := func(table string) (bool, error) {
		query := "SELECT COUNT(*) FROM sqlite_master WHERE name = '" + table + "'"
		if s.d == postgres {
			query = "SELECT COUNT(to_regclass('" + table + "'))"
		}
		var n int
		err := db.QueryRowContext(ctx, query).Scan(&n)
		return n > 0, err
	}
	if ok, err := has("schema_version"); err != nil || !ok {
		return 0, err
	}
	var version int
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_version").Scan(&version); err != nil || version == 0 {
		return 0, err
	}
	switch ok, err := has("forges"); {
	case err != nil:
		return 0, err
	case !ok:
		return 0, ErrOldSchema
	case version > len(migrations):
		return 0, ErrNewerSchema
	}
	return version, nil
}

// _txlock=immediate makes every SQLite transaction take the write lock at
// BEGIN, so what it reads still holds when it writes. On Postgres, others write
// at the same time: see keepRow.
const sqlitePragmas = "_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)&_txlock=immediate"

// keepRow ends a SELECT for a row that a transaction relies on: nobody can
// delete the row until the transaction ends, though others can rely on it too.
func (s *Store) keepRow() string {
	if s.d == postgres {
		return " FOR KEY SHARE"
	}
	return ""
}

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
	current, err := s.version(ctx, tx)
	if err != nil {
		return err
	}
	// There may be nothing to migrate. Deleting nothing says whether the server
	// can write, which a file of another user's doesn't let it.
	if _, err := tx.ExecContext(ctx, "DELETE FROM schema_version WHERE version < 0"); err != nil {
		return err
	}
	if err := s.setForge(ctx, tx, "*"); err != nil {
		return err
	}
	for v := current; v < upTo; v++ {
		// Each migration runs whole: both drivers take several statements in
		// one call when it has no arguments.
		if _, err := tx.ExecContext(ctx, migrations[v]); err != nil {
			return fmt.Errorf("migration %d: %w", v+1, err)
		}
		if s.d == postgres {
			if _, err := tx.ExecContext(ctx, rowSecuritySQL); err != nil {
				return fmt.Errorf("row-level security after migration %d: %w", v+1, err)
			}
		}
		if _, err := tx.ExecContext(ctx, s.q("INSERT INTO schema_version (version) VALUES (?)"), v+1); err != nil {
			return err
		}
	}
	return tx.Commit()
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

// Check says whether dsn can be used, without changing anything: it doesn't
// create files or migrate. A SQLite file that isn't there yet is fine if its
// directory is; Postgres has to answer. The detail says what was found.
func Check(ctx context.Context, dsn string) (string, error) {
	switch {
	case dsn == "sqlite::memory:":
		return "SQLite in memory (data is lost on restart)", nil
	case strings.HasPrefix(dsn, "sqlite://"):
		path := strings.TrimPrefix(dsn, "sqlite://")
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
				return "", fmt.Errorf("the directory for %s doesn't exist", path)
			}
			return "SQLite at " + path + " (created at first start)", nil
		} else if err != nil {
			return "", err
		}
		// Read the header rather than open it: opening a database in WAL
		// mode writes files beside it.
		f, err := os.Open(path)
		if err != nil {
			return "", fmt.Errorf("can't read %s: %w", path, err)
		}
		defer f.Close()
		head := make([]byte, 16)
		if _, err := io.ReadFull(f, head); err != nil || string(head) != "SQLite format 3\x00" {
			return "", fmt.Errorf("%s isn't a SQLite database", path)
		}
		return "SQLite at " + path, nil
	case strings.HasPrefix(dsn, "postgres://"), strings.HasPrefix(dsn, "postgresql://"):
		db, err := sql.Open("pgx", dsn)
		if err != nil {
			return "", err
		}
		defer db.Close()
		if err := db.PingContext(ctx); err != nil {
			return "", fmt.Errorf("postgres doesn't answer: %w", err)
		}
		return "Postgres answers", nil
	}
	return "", fmt.Errorf("unsupported DATABASE_URL (want postgres://, sqlite:///path or sqlite::memory:)")
}
