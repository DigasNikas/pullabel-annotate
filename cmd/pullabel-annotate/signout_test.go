package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// twoForges adds acme and zeta, and signs alice and bo in to both.
func twoForges(t *testing.T) *store.Store {
	t.Helper()
	st := openDB(t, settings(t))
	for _, slug := range []string{"acme", "zeta"} {
		does(t, "forge", "add", slug, "--name="+slug, "--kind=gitlab", "--url=https://gitlab.com", "--client-id=a", "--allowed-groups=*")
		signIn(t, st, slug, "alice", "bo")
	}
	return st
}

// sessionsLeft counts the sessions on acme and zeta.
func sessionsLeft(t *testing.T, st *store.Store) (left [2]int) {
	t.Helper()
	for i, slug := range []string{"acme", "zeta"} {
		c, err := st.ForgeBySlug(ctx, slug)
		must(t, err)
		n, err := st.ForgeCounts(ctx, c.ID)
		must(t, err)
		left[i] = n.Sessions
	}
	return left
}

func TestSignOut(t *testing.T) {
	st := twoForges(t)
	if got, want := does(t, "sign-out", "Alice", "nobody"), "Alice: signed out of 1 session on acme\nAlice: signed out of 1 session on zeta\nnobody: no sessions\n"; got != want {
		t.Errorf("printed\n%s\nwant\n%s", got, want)
	}
	if left := sessionsLeft(t, st); left != [2]int{1, 1} {
		t.Errorf("sessions left = %v, want bo's", left)
	}
	signIn(t, st, "zeta", "cy")
	if got, want := does(t, "sign-out", "--all"), "everyone: signed out of 1 session on acme\neveryone: signed out of 2 sessions on zeta\n"; got != want {
		t.Errorf("printed\n%s\nwant\n%s", got, want)
	}
	if left := sessionsLeft(t, st); left != [2]int{} {
		t.Errorf("sessions left after --all = %v", left)
	}
	if got := does(t, "sign-out", "--all"); got != "everyone: no sessions\n" {
		t.Errorf("printed %q", got)
	}
}

// Everyone is also whoever is on the admin page, or has a link to it. Someone's
// username on a forge says nothing about who that is.
func TestSignOutOfTheAdminPage(t *testing.T) {
	st := twoForges(t)
	adminSignsIn(t, st)
	does(t, "sign-out", "alice")
	does(t, "sign-out", "--all", "--forge=acme")
	if left := adminLeft(t, st); left != [2]bool{true, true} {
		t.Errorf("the session and the link are still good: %v, want both", left)
	}

	must(t, st.AddAdminLink(ctx, "unopened", time.Now().Add(time.Minute)))
	// Two sessions by now: looking at that link opened it.
	if got, want := does(t, "sign-out", "--all"), "everyone: signed out of 1 session on zeta\neveryone: signed out of 2 sessions on the admin page\n"; got != want {
		t.Errorf("printed\n%s\nwant\n%s", got, want)
	}
	if left := adminLeft(t, st); left != [2]bool{} {
		t.Errorf("the session and the link are still good after --all: %v, want neither", left)
	}

	adminSignsIn(t, st)
	got, err := data(t, "", "sign-out", "--all")
	if want := map[string]any{"signed_out": []any{map[string]any{"admin": true, "sessions": 1.0}}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("as data: %v, %v; want %v", got, err, want)
	}
}

// The same username on another forge may be someone else.
func TestSignOutOneForge(t *testing.T) {
	st := twoForges(t)
	if got := does(t, "sign-out", "--forge", "zeta", "alice"); got != "alice: signed out of 1 session on zeta\n" {
		t.Errorf("printed %q", got)
	}
	if left := sessionsLeft(t, st); left != [2]int{2, 1} {
		t.Errorf("sessions left = %v, want all of acme's", left)
	}
	got, err := data(t, "", "sign-out", "--forge=acme", "alice", "nobody")
	if want := map[string]any{"signed_out": []any{map[string]any{"forge": "acme", "username": "alice", "sessions": 1.0}}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("as data: %v, %v; want %v", got, err, want)
	}
	got, err = data(t, "", "sign-out", "--all", "--forge=acme")
	if want := map[string]any{"signed_out": []any{map[string]any{"forge": "acme", "sessions": 1.0}}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("everyone, as data: %v, %v; want %v", got, err, want)
	}
	if left := sessionsLeft(t, st); left != [2]int{0, 1} {
		t.Errorf("sessions left = %v, want bo's on zeta", left)
	}
}

func TestSignOutArguments(t *testing.T) {
	st := twoForges(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "name the users to sign out, or --all"},
		{[]string{"--all", "alice"}, "name the users to sign out, or --all"},
		{[]string{"--all=false"}, "name the users to sign out, or --all"},
		{[]string{""}, "name the users to sign out, or --all"}, // a variable that isn't set, in a script
		{[]string{"alice", ""}, "name the users to sign out, or --all"},
		{[]string{"--everyone"}, `unknown option "--everyone"`},
		{[]string{"--forge", "nobody", "--all"}, `there's no forge "nobody"`},
	} {
		fails(t, tc.want, append([]string{"sign-out"}, tc.args...)...)
	}
	if left := sessionsLeft(t, st); left != [2]int{2, 2} {
		t.Errorf("sessions left = %v, want all", left)
	}
}
