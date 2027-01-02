package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// AddAdminLink stores a link to the admin page, which whoever has its token can
// open once, until it expires.
func (s *Store) AddAdminLink(ctx context.Context, token string, expires time.Time) error {
	_, err := s.db.ExecContext(ctx, s.q("INSERT INTO admin_sessions (id, link, expires_at) VALUES (?, 1, ?)"), hashSessionID(token), formatTime(expires))
	return err
}

// OpenAdminLink turns a link into a session that lasts until expires, with
// session as its cookie's value. ErrNotFound: the link is unknown, used or too
// old. Opening and using up are one statement, so of two at once only one works.
func (s *Store) OpenAdminLink(ctx context.Context, token, session string, now, expires time.Time) error {
	return changeOne(s.db.ExecContext(ctx, s.q("UPDATE admin_sessions SET id = ?, link = 0, expires_at = ? WHERE id = ? AND link = 1 AND expires_at > ?"),
		hashSessionID(session), formatTime(expires), hashSessionID(token), formatTime(now)))
}

// AdminSession returns nil if a cookie with this value is signed in to the admin
// page, and ErrNotFound if it isn't, or not any more.
func (s *Store) AdminSession(ctx context.Context, session string, now time.Time) error {
	var one int
	err := s.db.QueryRowContext(ctx, s.q("SELECT 1 FROM admin_sessions WHERE id = ? AND link = 0 AND expires_at > ?"), hashSessionID(session), formatTime(now)).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func (s *Store) DeleteAdminSession(ctx context.Context, session string) error {
	_, err := s.db.ExecContext(ctx, s.q("DELETE FROM admin_sessions WHERE id = ?"), hashSessionID(session))
	return err
}

// DeleteAdminSessions signs every server admin out, and ends the links nobody
// has opened. It returns how many sessions there were.
func (s *Store) DeleteAdminSessions(ctx context.Context) (n int64, err error) {
	rows, err := s.db.QueryContext(ctx, "DELETE FROM admin_sessions RETURNING link")
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var link int
		if err := rows.Scan(&link); err != nil {
			return 0, err
		}
		if link == 0 {
			n++
		}
	}
	return n, rows.Err()
}
