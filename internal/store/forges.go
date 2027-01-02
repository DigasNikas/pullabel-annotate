package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	sqlitedriver "modernc.org/sqlite"
	sqlitecodes "modernc.org/sqlite/lib"

	"github.com/DigasNikas/pullabel-annotate/internal/forge"
)

// Forge rows are kept as they're given: internal/manage checks them first.

const forgeColumns = "id, slug, name, kind, url, client_id, token_login, allowed_groups, admins"

// AddForge stores a connection under a new ID and returns it. ErrConflict:
// another forge has the slug.
func (s *Store) AddForge(ctx context.Context, c forge.Conn) (forge.Conn, error) {
	c.ID = newID()
	c.AllowedGroups, c.Admins = nonNilStrings(c.AllowedGroups), nonNilStrings(c.Admins)
	groups, admins, err := forgeLists(c)
	if err != nil {
		return forge.Conn{}, err
	}
	_, err = s.db.ExecContext(ctx, s.q("INSERT INTO forges ("+forgeColumns+", created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"),
		c.ID, c.Slug, c.Name, c.Kind, c.URL, c.ClientID, boolInt(c.TokenLogin), groups, admins, formatTime(time.Now()))
	if isDuplicate(err) {
		return forge.Conn{}, ErrConflict
	}
	if err != nil {
		return forge.Conn{}, err
	}
	return c, nil
}

// Forges lists the connections by name.
func (s *Store) Forges(ctx context.Context) ([]forge.Conn, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+forgeColumns+" FROM forges ORDER BY LOWER(name), slug")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []forge.Conn
	for rows.Next() {
		c, err := scanForge(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) ForgeBySlug(ctx context.Context, slug string) (forge.Conn, error) {
	c, err := scanForge(s.db.QueryRowContext(ctx, s.q("SELECT "+forgeColumns+" FROM forges WHERE slug = ?"), slug).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return forge.Conn{}, ErrNotFound
	}
	return c, err
}

// UpdateForge replaces everything about the forge with c's ID, except its kind
// and URL: its datasets are about MRs there. A new slug ends its sessions,
// whose cookies are for the old address. ErrConflict: another forge has the
// slug.
func (s *Store) UpdateForge(ctx context.Context, c forge.Conn) error {
	groups, admins, err := forgeLists(c)
	if err != nil {
		return err
	}
	return s.Forge(c.ID).write(ctx, func(tx *sql.Tx) error {
		var slug string
		err := tx.QueryRowContext(ctx, s.q("SELECT slug FROM forges WHERE id = ?"), c.ID).Scan(&slug)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, s.q("UPDATE forges SET slug = ?, name = ?, client_id = ?, token_login = ?, allowed_groups = ?, admins = ? WHERE id = ?"),
			c.Slug, c.Name, c.ClientID, boolInt(c.TokenLogin), groups, admins, c.ID)
		if isDuplicate(err) {
			return ErrConflict
		}
		if err != nil || slug == c.Slug {
			return err
		}
		_, err = tx.ExecContext(ctx, s.q("DELETE FROM sessions WHERE forge_id = ?"), c.ID)
		return err
	})
}

// DeleteForge removes a forge and everything under it: its datasets, answers,
// history and sessions. It can't be undone.
func (s *Store) DeleteForge(ctx context.Context, id string) error {
	return s.Forge(id).write(ctx, func(tx *sql.Tx) error {
		return changeOne(tx.ExecContext(ctx, s.q("DELETE FROM forges WHERE id = ?"), id))
	})
}

// ForgeCounts is what removing a forge would delete.
type ForgeCounts struct {
	Datasets int `json:"datasets"`
	Answers  int `json:"answers"` // labels and skips
	Sessions int `json:"sessions"`
}

func (s *Store) ForgeCounts(ctx context.Context, id string) (ForgeCounts, error) {
	var n ForgeCounts
	err := s.Forge(id).read(ctx, func(db querier) error {
		return db.QueryRowContext(ctx, s.q(`SELECT
			(SELECT COUNT(*) FROM datasets WHERE forge_id = ?),
			(SELECT COUNT(*) FROM answers WHERE forge_id = ?),
			(SELECT COUNT(*) FROM sessions WHERE forge_id = ?)`), id, id, id).Scan(&n.Datasets, &n.Answers, &n.Sessions)
	})
	return n, err
}

func forgeLists(c forge.Conn) (groups, admins string, err error) {
	g, err := json.Marshal(nonNilStrings(c.AllowedGroups))
	if err != nil {
		return "", "", err
	}
	a, err := json.Marshal(nonNilStrings(c.Admins))
	return string(g), string(a), err
}

// scanForge reads a row of forgeColumns.
func scanForge(scan func(...any) error) (forge.Conn, error) {
	var (
		c              forge.Conn
		tokenLogin     int
		groups, admins string
	)
	if err := scan(&c.ID, &c.Slug, &c.Name, &c.Kind, &c.URL, &c.ClientID, &tokenLogin, &groups, &admins); err != nil {
		return forge.Conn{}, err
	}
	c.TokenLogin = tokenLogin == 1
	if err := json.Unmarshal([]byte(groups), &c.AllowedGroups); err != nil {
		return forge.Conn{}, err
	}
	if err := json.Unmarshal([]byte(admins), &c.Admins); err != nil {
		return forge.Conn{}, err
	}
	return c, nil
}

// isDuplicate reports whether err is the database refusing a second row with
// the same unique value.
func isDuplicate(err error) bool {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code == "23505" // unique_violation
	}
	var lite *sqlitedriver.Error
	return errors.As(err, &lite) && lite.Code() == sqlitecodes.SQLITE_CONSTRAINT_UNIQUE
}
