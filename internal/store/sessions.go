package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

// Session is a signed-in user. Forge tokens are never part of it.
type Session struct {
	ID        string
	UserID    int64
	Username  string
	Groups    []string
	Admin     bool
	ExpiresAt time.Time
}

// hashSessionID is what the sessions table keys on: the SHA-256 of the
// cookie value, so the table alone can't be replayed as cookies.
func hashSessionID(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

func (f *ForgeStore) CreateSession(ctx context.Context, sess Session) error {
	groups, err := json.Marshal(sess.Groups)
	if err != nil {
		return err
	}
	return f.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, f.q("INSERT INTO sessions (forge_id, id, user_id, username, group_paths, admin, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)"),
			f.id, hashSessionID(sess.ID), sess.UserID, sess.Username, string(groups), boolInt(sess.Admin), formatTime(sess.ExpiresAt))
		return err
	})
}

// GetSession returns ErrNotFound for unknown or expired sessions, and for
// another forge's.
func (f *ForgeStore) GetSession(ctx context.Context, id string, now time.Time) (Session, error) {
	sess := Session{ID: id}
	var (
		groups, exp string
		admin       int
	)
	err := f.read(ctx, func(db querier) error {
		return db.QueryRowContext(ctx, f.q("SELECT user_id, username, group_paths, admin, expires_at FROM sessions WHERE forge_id = ? AND id = ?"), f.id, hashSessionID(id)).
			Scan(&sess.UserID, &sess.Username, &groups, &admin, &exp)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, err
	}
	if sess.ExpiresAt, err = parseTime(exp); err != nil {
		return Session{}, err
	}
	if !now.Before(sess.ExpiresAt) {
		f.DeleteSession(ctx, id)
		return Session{}, ErrNotFound
	}
	if err := json.Unmarshal([]byte(groups), &sess.Groups); err != nil {
		return Session{}, err
	}
	sess.Admin = admin == 1
	return sess, nil
}

func (f *ForgeStore) DeleteSession(ctx context.Context, id string) error {
	_, err := f.deleteSessions(ctx, " AND id = ?", hashSessionID(id))
	return err
}

// DeleteUserSessions signs a user out everywhere, by forge username (any
// case). They sign in again to use Pullabel, and their groups and admin
// rights are read afresh.
func (f *ForgeStore) DeleteUserSessions(ctx context.Context, username string) (int64, error) {
	return f.deleteSessions(ctx, " AND LOWER(username) = LOWER(?)", username)
}

// DeleteAllSessions signs everyone out of this forge.
func (f *ForgeStore) DeleteAllSessions(ctx context.Context) (int64, error) {
	return f.deleteSessions(ctx, "")
}

func (f *ForgeStore) deleteSessions(ctx context.Context, and string, args ...any) (n int64, err error) {
	err = f.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, f.q("DELETE FROM sessions WHERE forge_id = ?"+and), append([]any{f.id}, args...)...)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

// DeleteExpiredSessions removes sessions that expired at or before now: on every
// forge, and the admin page's with the links to it.
func (s *Store) DeleteExpiredSessions(ctx context.Context, now time.Time) (n int64, err error) {
	err = s.Forge("*").write(ctx, func(tx *sql.Tx) error {
		for _, table := range []string{"sessions", "admin_sessions"} {
			res, err := tx.ExecContext(ctx, s.q("DELETE FROM "+table+" WHERE expires_at <= ?"), formatTime(now))
			if err != nil {
				return err
			}
			deleted, err := res.RowsAffected()
			if err != nil {
				return err
			}
			n += deleted
		}
		return nil
	})
	return n, err
}
