package store

import (
	"errors"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
)

// Opening a link uses it up, also when several people open it at once.
func TestAdminLinkWorksOnce(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		must(t, s.AddAdminLink(ctx, "link", t0.Add(10*time.Minute)))
		ends := t0.Add(8 * time.Hour)
		session := func(i int) string { return "session-" + strconv.Itoa(i) }
		opened := make([]error, 8)
		var wg sync.WaitGroup
		for i := range opened {
			wg.Go(func() { opened[i] = s.OpenAdminLink(ctx, "link", session(i), t0, ends) })
		}
		wg.Wait()

		worked := 0
		for i, err := range opened {
			if err == nil {
				worked++
				must(t, s.AdminSession(ctx, session(i), ends.Add(-time.Nanosecond)))
				if err := s.AdminSession(ctx, session(i), ends); !errors.Is(err, ErrNotFound) {
					t.Errorf("the session as it expires: %v, want ErrNotFound", err)
				}
				continue
			}
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("opening it again: %v, want ErrNotFound", err)
			}
			if err := s.AdminSession(ctx, session(i), t0); !errors.Is(err, ErrNotFound) {
				t.Errorf("a session nobody got: %v, want ErrNotFound", err)
			}
		}
		if worked != 1 {
			t.Errorf("the link worked %d times, want once", worked)
		}
	})
}

func TestAdminLinkExpires(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		ends := t0.Add(10 * time.Minute)
		must(t, s.AddAdminLink(ctx, "link", ends))
		if err := s.OpenAdminLink(ctx, "link", "session", ends, ends.Add(time.Hour)); !errors.Is(err, ErrNotFound) {
			t.Errorf("as it expires: %v, want ErrNotFound", err)
		}
		must(t, s.OpenAdminLink(ctx, "link", "session", ends.Add(-time.Nanosecond), ends.Add(time.Hour)))
	})
}

// A link's token doesn't work as a cookie. Nor does a cookie's value work as a
// link, which would let whoever has one sign in for ever.
func TestLinkIsNoSession(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		must(t, s.AddAdminLink(ctx, "link", t0.Add(time.Minute)))
		if err := s.AdminSession(ctx, "link", t0); !errors.Is(err, ErrNotFound) {
			t.Errorf("a link as a session: %v, want ErrNotFound", err)
		}
		must(t, s.OpenAdminLink(ctx, "link", "session", t0, t0.Add(time.Hour)))
		if err := s.OpenAdminLink(ctx, "session", "another", t0, t0.Add(2*time.Hour)); !errors.Is(err, ErrNotFound) {
			t.Errorf("a session as a link: %v, want ErrNotFound", err)
		}
		must(t, s.AdminSession(ctx, "session", t0))
	})
}

// A copy of the database can't be used to sign in.
func TestAdminSecretsAreHashed(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		must(t, s.AddAdminLink(ctx, "opened", t0.Add(time.Minute)))
		must(t, s.OpenAdminLink(ctx, "opened", "session", t0, t0.Add(time.Hour)))
		must(t, s.AddAdminLink(ctx, "unopened", t0.Add(time.Minute)))
		rows, err := s.db.QueryContext(ctx, "SELECT id FROM admin_sessions")
		must(t, err)
		defer rows.Close()
		var got []string
		for rows.Next() {
			var id string
			must(t, rows.Scan(&id))
			got = append(got, id)
		}
		must(t, rows.Err())
		want := []string{hashSessionID("session"), hashSessionID("unopened")}
		slices.Sort(got)
		slices.Sort(want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("ids = %q, want the hashes %q", got, want)
		}
	})
}

func TestDeleteAdminSessions(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f := seedForge(t, s)
		must(t, f.CreateSession(ctx, Session{ID: "a forge's", UserID: 1, Username: "alice", ExpiresAt: t0.Add(time.Hour)}))
		for _, name := range []string{"one", "two", "unopened"} {
			must(t, s.AddAdminLink(ctx, name, t0.Add(time.Minute)))
		}
		must(t, s.OpenAdminLink(ctx, "one", "session one", t0, t0.Add(time.Hour)))
		must(t, s.OpenAdminLink(ctx, "two", "session two", t0, t0.Add(time.Hour)))

		n, err := s.DeleteAdminSessions(ctx)
		must(t, err)
		if n != 2 {
			t.Errorf("ended %d sessions, want the 2 there were", n)
		}
		for _, session := range []string{"session one", "session two"} {
			if err := s.AdminSession(ctx, session, t0); !errors.Is(err, ErrNotFound) {
				t.Errorf("%s: %v, want ErrNotFound", session, err)
			}
		}
		if err := s.OpenAdminLink(ctx, "unopened", "session", t0, t0.Add(time.Hour)); !errors.Is(err, ErrNotFound) {
			t.Errorf("the link nobody had opened: %v, want ErrNotFound", err)
		}
		if _, err := f.GetSession(ctx, "a forge's", t0); err != nil {
			t.Errorf("a forge's session: %v", err)
		}
	})
}
