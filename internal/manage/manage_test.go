package manage

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

var ctx = context.Background()

func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(ctx, "sqlite::memory:")
	must(t, err)
	t.Cleanup(func() { st.Close() })
	return st
}

func newManager(t *testing.T) *Manager {
	t.Helper()
	return New(openStore(t), "https://pullabel.example.com")
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// acme is a connection with every setting filled in.
func acme() forge.Conn {
	return forge.Conn{
		Slug: "acme", Name: "Acme GitLab", Kind: "gitlab", URL: "https://gitlab.acme.com", ClientID: "app-1",
		TokenLogin: true, AllowedGroups: []string{"acme/eng", "acme/ops"}, Admins: []string{"id:7", "uma"},
	}
}

func add(t *testing.T, m *Manager, c forge.Conn) forge.Conn {
	t.Helper()
	c, err := m.Add(ctx, c)
	must(t, err)
	return c
}

// list returns the stored connections.
func list(t *testing.T, m *Manager) []forge.Conn {
	t.Helper()
	forges, err := m.List(ctx)
	must(t, err)
	return forges
}

// refused checks that err says something, and says it about want.
func refused(t *testing.T, what string, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%s: err = %v, want one with %q", what, err, want)
	}
}

func TestAdd(t *testing.T) {
	m := newManager(t)
	c := acme()
	c.URL, c.Name, c.AllowedGroups = "https://GitLab.acme.com/", " Acme GitLab ", []string{" acme/eng", "", "acme/ops"}
	got := add(t, m, c)
	want := acme()
	want.ID = got.ID
	if got.ID == "" || !reflect.DeepEqual(got, want) {
		t.Errorf("added %+v, want it tidied up: %+v", got, want)
	}
	if stored := list(t, m); !reflect.DeepEqual(stored, []forge.Conn{want}) {
		t.Errorf("stored %+v, want %+v", stored, want)
	}

	c = acme()
	c.Slug, c.AllowedGroups = "other", nil
	_, err := m.Add(ctx, c)
	refused(t, "no groups", err, "--allowed-groups is required")
	_, err = m.Add(ctx, acme())
	refused(t, "a slug in use", err, `"acme"`)
	if stored := list(t, m); len(stored) != 1 {
		t.Errorf("what's refused is stored: %+v", stored)
	}
}

func ptr[T any](v T) *T { return &v }

// Changing one setting leaves the others as they were.
func TestEditLeavesTheRest(t *testing.T) {
	for name, tc := range map[string]struct {
		change Changes
		apply  func(*forge.Conn)
	}{
		"nothing":     {Changes{}, func(*forge.Conn) {}},
		"slug":        {Changes{Slug: ptr("new")}, func(c *forge.Conn) { c.Slug = "new" }},
		"name":        {Changes{Name: ptr(" New name ")}, func(c *forge.Conn) { c.Name = "New name" }},
		"client ID":   {Changes{ClientID: ptr("app-2")}, func(c *forge.Conn) { c.ClientID = "app-2" }},
		"no app":      {Changes{ClientID: ptr("")}, func(c *forge.Conn) { c.ClientID = "" }},
		"token login": {Changes{TokenLogin: ptr(false)}, func(c *forge.Conn) { c.TokenLogin = false }},
		"groups":      {Changes{AllowedGroups: ptr([]string{"*"})}, func(c *forge.Conn) { c.AllowedGroups = []string{"*"} }},
		"admins":      {Changes{Admins: ptr([]string{"id:8"})}, func(c *forge.Conn) { c.Admins = []string{"id:8"} }},
		"no admins":   {Changes{Admins: ptr([]string{})}, func(c *forge.Conn) { c.Admins = []string{} }},
	} {
		t.Run(name, func(t *testing.T) {
			m := newManager(t)
			want := add(t, m, acme())
			other := acme()
			other.Slug, other.Name = "zz", "Another"
			other = add(t, m, other)
			before := list(t, m)
			tc.apply(&want)
			seen, err := m.Preview(ctx, "acme", tc.change)
			must(t, err)
			if now := list(t, m); !reflect.DeepEqual(now, before) {
				t.Errorf("a preview changed the forges to %+v", now)
			}
			got, err := m.Edit(ctx, "acme", tc.change)
			must(t, err)
			if !reflect.DeepEqual(seen, got) {
				t.Errorf("the preview was %+v, edit gave %+v", seen, got)
			}
			if len(got.Admins) == 0 {
				got.Admins = []string{}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("edit gave %+v, want %+v", got, want)
			}
			stored := list(t, m)
			i := slices.IndexFunc(stored, func(c forge.Conn) bool { return c.ID == want.ID })
			if len(stored) != 2 || i < 0 || !reflect.DeepEqual(stored[i], want) || !reflect.DeepEqual(stored[1-i], other) {
				t.Errorf("stored %+v, want %+v and %+v", stored, want, other)
			}
		})
	}
}

func TestEditRefuses(t *testing.T) {
	m := newManager(t)
	add(t, m, acme())
	c := acme()
	c.Slug = "taken"
	add(t, m, c)
	before := list(t, m)
	for what, tc := range map[string]struct {
		slug   string
		change Changes
		want   string
	}{
		"a forge that isn't there": {"nobody", Changes{Name: ptr("x")}, `"nobody"`},
		"a slug in use":            {"acme", Changes{Slug: ptr("taken")}, `"taken"`},
		"a bad slug":               {"acme", Changes{Slug: ptr("Not a slug")}, "slug must be"},
		"no way to sign in":        {"acme", Changes{ClientID: ptr(""), TokenLogin: ptr(false)}, "--client-id or --token-login is required"},
		"nobody allowed":           {"acme", Changes{AllowedGroups: ptr([]string{""})}, "--allowed-groups is required"},
	} {
		_, err := m.Edit(ctx, tc.slug, tc.change)
		refused(t, what, err, tc.want)
	}
	if after := list(t, m); !reflect.DeepEqual(after, before) {
		t.Errorf("what's refused is stored: %+v, want %+v", after, before)
	}
}

func TestRemove(t *testing.T) {
	st := openStore(t)
	m := New(st, "https://pullabel.example.com")
	c := add(t, m, acme())
	other := acme()
	other.Slug = "other"
	add(t, m, other)

	f := st.Forge(c.ID)
	_, err := f.CreateDataset(ctx, store.Dataset{Name: "risk", OwnerID: 1, SourceProjectIDs: []int64{1}, Keys: []store.Key{{Key: "low"}, {Key: "high"}}})
	must(t, err)
	for _, id := range []string{"a", "b"} {
		must(t, f.CreateSession(ctx, store.Session{ID: id, UserID: 1, Username: "uma", ExpiresAt: time.Now().Add(time.Hour)}))
	}
	if n, err := m.Counts(ctx, "acme"); err != nil || n != (store.ForgeCounts{Datasets: 1, Sessions: 2}) {
		t.Errorf("counts = %+v, %v", n, err)
	}
	if n, err := m.Counts(ctx, "other"); err != nil || n != (store.ForgeCounts{}) {
		t.Errorf("the other's counts = %+v, %v", n, err)
	}

	must(t, m.Remove(ctx, "acme"))
	if left := list(t, m); len(left) != 1 || left[0].Slug != "other" {
		t.Errorf("left: %+v, want only the other", left)
	}
	refused(t, "removing it again", m.Remove(ctx, "acme"), `"acme"`)
	_, err = m.Counts(ctx, "acme")
	refused(t, "counting what's gone", err, `"acme"`)
}

// whyNot is what a call that returns something else too says is wrong.
func whyNot[T any](_ T, err error) error { return err }

// What's wrong with what someone asked for is theirs to read. What's wrong with
// Pullabel isn't, so the two can be told apart.
func TestRefused(t *testing.T) {
	st := openStore(t)
	m := New(st, "https://pullabel.example.com")
	add(t, m, acme())
	bad := acme()
	bad.Slug, bad.Name = "other", ""
	for what, err := range map[string]error{
		"adding a bad one":        whyNot(m.Add(ctx, bad)),
		"adding one there is":     whyNot(m.Add(ctx, acme())),
		"changing to a bad one":   whyNot(m.Edit(ctx, "acme", Changes{Name: ptr("")})),
		"previewing a bad one":    whyNot(m.Preview(ctx, "acme", Changes{Name: ptr("")})),
		"testing a bad kind":      whyNot(m.TestConn(ctx, forge.Conn{Kind: "bitbucket", URL: "https://bitbucket.org"})),
		"testing a bad address":   whyNot(m.TestConn(ctx, forge.Conn{Kind: "gitlab", URL: "gitlab.acme.com"})),
		"an app on a bad kind":    whyNot(AppFor("bitbucket", "", "https://pullabel.example.com")),
		"an app at a bad address": whyNot(AppFor("gitlab", "gitlab.acme.com", "https://pullabel.example.com")),
	} {
		if r := (Refused{}); !errors.As(err, &r) || r.Why != err.Error() || errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: %T %v, want it refused", what, err, err)
		}
	}
	for what, err := range map[string]error{
		"finding":     whyNot(m.Find(ctx, "nobody")),
		"changing":    whyNot(m.Edit(ctx, "nobody", Changes{})),
		"counting":    whyNot(m.Counts(ctx, "nobody")),
		"removing":    m.Remove(ctx, "nobody"),
		"testing":     whyNot(m.Test(ctx, "nobody")),
		"signing out": whyNot(m.SignOut(ctx, "nobody", "")),
	} {
		if r := (Refused{}); !errors.As(err, &r) || r.Why != `there's no forge "nobody"` || !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s what isn't there: %T %v", what, err, err)
		}
	}
	st.Close()
	for what, err := range map[string]error{
		"adding": whyNot(m.Add(ctx, acme())), "changing": whyNot(m.Edit(ctx, "acme", Changes{})), "removing": m.Remove(ctx, "acme"),
	} {
		if r := (Refused{}); err == nil || errors.As(err, &r) {
			t.Errorf("%s without a database: %T %v, want another error", what, err, err)
		}
	}
}
