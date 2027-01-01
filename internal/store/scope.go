package store

import (
	"context"
	"database/sql"
)

// ForgeStore is one forge's part of the database, and the only way to its
// datasets, answers and sessions. Every query in it filters by forge_id, so
// nothing crosses from one forge to another.
type ForgeStore struct {
	s  *Store
	id string
}

// Forge returns the store for the forge with this ID. It doesn't look whether
// there is one: without it, reads find nothing and writes fail.
func (s *Store) Forge(id string) *ForgeStore { return &ForgeStore{s: s, id: id} }

// querier is what reads use: the database itself, or a transaction.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// read runs fn for queries that change nothing: in a read-only transaction on
// Postgres, and without one on SQLite, where an ordinary transaction takes the
// write lock (see sqlitePragmas) and nobody could label during an export.
func (f *ForgeStore) read(ctx context.Context, fn func(querier) error) error {
	if f.s.d == sqlite {
		return fn(f.s.db)
	}
	tx, err := f.s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return fn(tx)
}

// write runs fn in a transaction, which is saved if fn returns nil and undone
// if it doesn't.
func (f *ForgeStore) write(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := f.s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (f *ForgeStore) q(query string) string { return f.s.q(query) }

// Ping says whether the database answers.
func (f *ForgeStore) Ping(ctx context.Context) error { return f.s.Ping(ctx) }
