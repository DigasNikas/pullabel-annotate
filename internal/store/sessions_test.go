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
