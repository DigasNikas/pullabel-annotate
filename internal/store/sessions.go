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

func (s *Store) CreateSession(ctx context.Context, sess Session) error {
	groups, err := json.Marshal(sess.Groups)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, s.q("INSERT INTO sessions (id, user_id, username, group_paths, admin, expires_at) VALUES (?, ?, ?, ?, ?, ?)"),
		hashSessionID(sess.ID), sess.UserID, sess.Username, string(groups), boolInt(sess.Admin), formatTime(sess.ExpiresAt))
	return err
}

// GetSession returns ErrNotFound for unknown or expired sessions.
func (s *Store) GetSession(ctx context.Context, id string, now time.Time) (Session, error) {
	var (
		sess        Session
		groups, exp string
		admin       int
	)
	err := s.db.QueryRowContext(ctx, s.q("SELECT user_id, username, group_paths, admin, expires_at FROM sessions WHERE id = ?"), hashSessionID(id)).
		Scan(&sess.UserID, &sess.Username, &groups, &admin, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	sess.ID = id
	if err != nil {
		return Session{}, err
	}
	if sess.ExpiresAt, err = parseTime(exp); err != nil {
		return Session{}, err
	}
	if !now.Before(sess.ExpiresAt) {
		s.DeleteSession(ctx, id)
		return Session{}, ErrNotFound
	}
	if err := json.Unmarshal([]byte(groups), &sess.Groups); err != nil {
		return Session{}, err
	}
	sess.Admin = admin == 1
	return sess, nil
}

func (s *Store) DeleteSession(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, s.q("DELETE FROM sessions WHERE id = ?"), hashSessionID(id))
	return err
}

// DeleteExpiredSessions removes sessions that expired at or before now.
func (s *Store) DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, s.q("DELETE FROM sessions WHERE expires_at <= ?"), formatTime(now))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteUserSessions signs a user out everywhere, by forge username (any
// case). They sign in again to use Pullabel, and their groups and admin
// rights are read afresh.
func (s *Store) DeleteUserSessions(ctx context.Context, username string) (int64, error) {
	res, err := s.db.ExecContext(ctx, s.q("DELETE FROM sessions WHERE LOWER(username) = LOWER(?)"), username)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteAllSessions signs everyone out.
func (s *Store) DeleteAllSessions(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, "DELETE FROM sessions")
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
