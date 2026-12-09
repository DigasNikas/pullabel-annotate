package store

import (
	"errors"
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
