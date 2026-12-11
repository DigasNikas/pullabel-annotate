package store

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestSessionExpiry(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		in := Session{ID: "abc", UserID: 1234, Username: "alice", Groups: []string{"acme/eng", "acme/ops"}, Admin: true, ExpiresAt: t0.Add(time.Hour)}
		must(t, s.CreateSession(ctx, in))
		got, err := s.GetSession(ctx, "abc", t0)
		must(t, err)
		if got.UserID != 1234 || got.Username != "alice" || !got.Admin || !reflect.DeepEqual(got.Groups, in.Groups) || !got.ExpiresAt.Equal(in.ExpiresAt) {
			t.Fatalf("session = %+v", got)
		}
		if _, err := s.GetSession(ctx, "abc", t0.Add(2*time.Hour)); !errors.Is(err, ErrNotFound) {
			t.Fatalf("expired session err = %v", err)
		}
		must(t, s.DeleteSession(ctx, "abc"))
		if _, err := s.GetSession(ctx, "abc", t0); !errors.Is(err, ErrNotFound) {
			t.Fatalf("deleted session err = %v", err)
		}
	})
}

// Expiry is compared in SQL, so stored times must sort as text: a session
// expiring half a second after now must survive the purge.
func TestDeleteExpiredSessions(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		must(t, s.CreateSession(ctx, Session{ID: "soon", UserID: 1, ExpiresAt: t0.Add(500 * time.Millisecond)}))
		must(t, s.CreateSession(ctx, Session{ID: "old", UserID: 1, ExpiresAt: t0.Add(-time.Hour)}))
		must(t, s.CreateSession(ctx, Session{ID: "later", UserID: 1, ExpiresAt: t0.Add(time.Hour)}))
		n, err := s.DeleteExpiredSessions(ctx, t0)
		must(t, err)
		if n != 1 {
			t.Fatalf("deleted %d, want 1", n)
		}
		for _, id := range []string{"soon", "later"} {
			if _, err := s.GetSession(ctx, id, t0); err != nil {
				t.Errorf("%s: %v", id, err)
			}
		}
	})
}

func TestDeleteUserSessions(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		for _, sess := range []Session{
			{ID: "a1", UserID: 1, Username: "Alice", ExpiresAt: t0.Add(time.Hour)},
			{ID: "a2", UserID: 1, Username: "Alice", ExpiresAt: t0.Add(time.Hour)},
			{ID: "b1", UserID: 2, Username: "bo", ExpiresAt: t0.Add(time.Hour)},
		} {
			must(t, s.CreateSession(ctx, sess))
		}
		// Forge usernames ignore case.
		n, err := s.DeleteUserSessions(ctx, "alice")
		must(t, err)
		if n != 2 {
			t.Fatalf("deleted %d, want 2", n)
		}
		if _, err := s.GetSession(ctx, "b1", t0); err != nil {
			t.Fatalf("bo's session: %v", err)
		}
		n, err = s.DeleteAllSessions(ctx)
		must(t, err)
		if n != 1 {
			t.Fatalf("deleted %d, want 1", n)
		}
	})
}

// Only a hash of the session ID is stored: a copy of the database can't be
// replayed as someone's cookie.
func TestSessionIDStoredHashed(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		must(t, s.CreateSession(ctx, Session{ID: "cookie-value", UserID: 1, ExpiresAt: t0.Add(time.Hour)}))
		var stored string
		must(t, s.db.QueryRowContext(ctx, "SELECT id FROM sessions").Scan(&stored))
		if stored == "cookie-value" || len(stored) != 64 {
			t.Fatalf("stored id = %q, want a SHA-256 hex digest", stored)
		}
		got, err := s.GetSession(ctx, "cookie-value", t0)
		must(t, err)
		if got.ID != "cookie-value" {
			t.Errorf("session ID = %q, want the cookie value back", got.ID)
		}
		if _, err := s.GetSession(ctx, stored, t0); !errors.Is(err, ErrNotFound) {
			t.Errorf("the stored hash must not work as a cookie: err = %v", err)
		}
	})
}

// Sessions from before hashing are dropped: their rows hold raw IDs.
func TestHashingMigrationSignsEveryoneOut(t *testing.T) {
	dsn := "sqlite://" + filepath.Join(t.TempDir(), "p.db")
	old, err := openAt(ctx, dsn, 6) // just before session hashes
	must(t, err)
	must(t, old.CreateSession(ctx, Session{ID: "raw", UserID: 1, ExpiresAt: t0.Add(time.Hour)}))
	old.Close()
	s, err := Open(ctx, dsn)
	must(t, err)
	defer s.Close()
	var n int
	must(t, s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sessions").Scan(&n))
	if n != 0 {
		t.Fatalf("%d sessions survived the migration", n)
	}
}
