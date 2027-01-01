package store

import (
	"context"
	"database/sql"
)

// ForgeStore is one forge's part of the database, and the only way to its
// datasets, answers and sessions. Every query in it filters by forge_id, so
// nothing crosses from one forge to another. On Postgres, row-level security
// (rls.sql) checks that again.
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

// read runs fn for queries that change nothing. On Postgres they need a
// transaction to say which forge they're for. SQLite has no such check, and
// gets none: an ordinary transaction takes the write lock there (see
// sqlitePragmas), and nobody could label during an export.
func (f *ForgeStore) read(ctx context.Context, fn func(querier) error) error {
	if f.s.d == sqlite {
		return fn(f.s.db)
	}
	tx, err := f.begin(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return fn(tx)
}

// write runs fn in a transaction, which is saved if fn returns nil and undone
// if it doesn't.
func (f *ForgeStore) write(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := f.begin(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (f *ForgeStore) begin(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error) {
	tx, err := f.s.db.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	if err := f.s.setForge(ctx, tx, f.id); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

// setForge tells Postgres which forge the transaction is for, by ID, or "*"
// for every forge. It lasts as long as the transaction does, so the
// connection can serve another forge next.
func (s *Store) setForge(ctx context.Context, tx *sql.Tx, id string) error {
	if s.d != postgres {
		return nil
	}
	_, err := tx.ExecContext(ctx, "SELECT set_config('pullabel.forge_id', $1, true)", id)
	return err
}

func (f *ForgeStore) q(query string) string { return f.s.q(query) }

// Ping says whether the database answers.
func (f *ForgeStore) Ping(ctx context.Context) error { return f.s.Ping(ctx) }

// BypassesRowSecurity says whether Postgres doesn't apply row-level security
// to the role Pullabel connects as: a superuser, or one with BYPASSRLS. Then
// only the store's own filters keep forges apart, as on SQLite.
func (s *Store) BypassesRowSecurity(ctx context.Context) (bool, error) {
	if s.d != postgres {
		return false, nil
	}
	var bypasses bool
	err := s.db.QueryRowContext(ctx, "SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user").Scan(&bypasses)
	return bypasses, err
}
