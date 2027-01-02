package store

import (
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestSessionExpiry(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		in := Session{ID: "abc", UserID: 1234, Username: "alice", Groups: []string{"acme/eng", "acme/ops"}, Admin: true, ExpiresAt: t0.Add(time.Hour)}
		must(t, f.CreateSession(ctx, in))
		got, err := f.GetSession(ctx, "abc", t0)
		must(t, err)
		if got.UserID != 1234 || got.Username != "alice" || !got.Admin || !reflect.DeepEqual(got.Groups, in.Groups) || !got.ExpiresAt.Equal(in.ExpiresAt) {
			t.Fatalf("session = %+v", got)
		}
		if _, err := f.GetSession(ctx, "abc", t0.Add(2*time.Hour)); !errors.Is(err, ErrNotFound) {
			t.Fatalf("expired session err = %v", err)
		}
		must(t, f.DeleteSession(ctx, "abc"))
		if _, err := f.GetSession(ctx, "abc", t0); !errors.Is(err, ErrNotFound) {
			t.Fatalf("deleted session err = %v", err)
		}
	})
}

// Expiry is compared in SQL, so stored times must sort as text: a session
// expiring half a second after now must survive the purge.
func TestDeleteExpiredSessions(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		must(t, f.CreateSession(ctx, Session{ID: "soon", UserID: 1, ExpiresAt: t0.Add(500 * time.Millisecond)}))
		must(t, f.CreateSession(ctx, Session{ID: "old", UserID: 1, ExpiresAt: t0.Add(-time.Hour)}))
		must(t, f.CreateSession(ctx, Session{ID: "later", UserID: 1, ExpiresAt: t0.Add(time.Hour)}))
		// The admin page's are in a table of their own, with the links to it.
		must(t, s.AddAdminLink(ctx, "old link", t0.Add(-time.Hour)))
		must(t, s.AddAdminLink(ctx, "link", t0.Add(500*time.Millisecond)))
		for session, ends := range map[string]time.Time{"old admin": t0.Add(-time.Hour), "admin": t0.Add(500 * time.Millisecond)} {
			must(t, s.AddAdminLink(ctx, "to "+session, t0))
			must(t, s.OpenAdminLink(ctx, "to "+session, session, t0.Add(-2*time.Hour), ends))
		}
		n, err := s.DeleteExpiredSessions(ctx, t0)
		must(t, err)
		if n != 3 {
			t.Fatalf("deleted %d, want 3: a session, a link and an admin session", n)
		}
		for _, id := range []string{"soon", "later"} {
			if _, err := f.GetSession(ctx, id, t0); err != nil {
				t.Errorf("%s: %v", id, err)
			}
		}
		must(t, s.AdminSession(ctx, "admin", t0))
		must(t, s.OpenAdminLink(ctx, "link", "another", t0, t0.Add(time.Hour)))
	})
}

func TestDeleteUserSessions(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		for _, sess := range []Session{
			{ID: "a1", UserID: 1, Username: "Alice", ExpiresAt: t0.Add(time.Hour)},
			{ID: "a2", UserID: 1, Username: "Alice", ExpiresAt: t0.Add(time.Hour)},
			{ID: "b1", UserID: 2, Username: "bo", ExpiresAt: t0.Add(time.Hour)},
		} {
			must(t, f.CreateSession(ctx, sess))
		}
		// Forge usernames ignore case.
		n, err := f.DeleteUserSessions(ctx, "alice")
		must(t, err)
		if n != 2 {
			t.Fatalf("deleted %d, want 2", n)
		}
		if _, err := f.GetSession(ctx, "b1", t0); err != nil {
			t.Fatalf("bo's session: %v", err)
		}
		n, err = f.DeleteAllSessions(ctx)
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
		f := seedForge(t, s)
		must(t, f.CreateSession(ctx, Session{ID: "cookie-value", UserID: 1, ExpiresAt: t0.Add(time.Hour)}))
		var stored string
		must(t, past(s, func(tx *sql.Tx) error { return tx.QueryRowContext(ctx, "SELECT id FROM sessions").Scan(&stored) }))
		if stored == "cookie-value" || len(stored) != 64 {
			t.Fatalf("stored id = %q, want a SHA-256 hex digest", stored)
		}
		got, err := f.GetSession(ctx, "cookie-value", t0)
		must(t, err)
		if got.ID != "cookie-value" {
			t.Errorf("session ID = %q, want the cookie value back", got.ID)
		}
		if _, err := f.GetSession(ctx, stored, t0); !errors.Is(err, ErrNotFound) {
			t.Errorf("the stored hash must not work as a cookie: err = %v", err)
		}
	})
}

// A session is good on the forge it was made on, and nowhere else: a cookie
// copied to another forge's address isn't signed in there.
func TestSessionBelongsToItsForge(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		a, b := seedForge(t, s), seedForge(t, s)
		must(t, a.CreateSession(ctx, Session{ID: "on-a", UserID: 1, Username: "alice", ExpiresAt: t0.Add(time.Hour)}))
		must(t, b.CreateSession(ctx, Session{ID: "on-b", UserID: 1, Username: "alice", ExpiresAt: t0.Add(time.Hour)}))
		if _, err := b.GetSession(ctx, "on-a", t0); !errors.Is(err, ErrNotFound) {
			t.Errorf("a's session on b: %v, want ErrNotFound", err)
		}
		// Two people who happen to have the same username.
		if n, err := a.DeleteUserSessions(ctx, "alice"); err != nil || n != 1 {
			t.Fatalf("signed out of %d, %v, want 1", n, err)
		}
		if _, err := a.GetSession(ctx, "on-a", t0); !errors.Is(err, ErrNotFound) {
			t.Errorf("a's session after signing out: %v", err)
		}
		if _, err := b.GetSession(ctx, "on-b", t0); err != nil {
			t.Errorf("signing alice out of a also ended b's session: %v", err)
		}
	})
}

// The hourly purge covers every forge.
func TestDeleteExpiredSessionsOnEveryForge(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		for range 2 {
			must(t, seedForge(t, s).CreateSession(ctx, Session{ID: "old", UserID: 1, ExpiresAt: t0.Add(-time.Hour)}))
		}
		if n, err := s.DeleteExpiredSessions(ctx, t0); err != nil || n != 2 {
			t.Fatalf("deleted %d, %v, want 2", n, err)
		}
	})
}
