package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

func TestSignOut(t *testing.T) {
	ctx := context.Background()
	dsn := "sqlite://" + filepath.Join(t.TempDir(), "p.db")
	env := map[string]string{"FORGE_URL": "https://gitlab.example.com", "FORGE_CLIENT_ID": "c", "DATABASE_URL": dsn}
	getenv := func(k string) string { return env[k] }

	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := st.AddForge(ctx, forge.Conn{Slug: "gitlab", Name: "GitLab", Kind: "gitlab", URL: "https://gitlab.example.com", ClientID: "c"})
	if err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	for _, s := range []store.Session{
		{ID: "a", UserID: 1, Username: "alice", ExpiresAt: later},
		{ID: "b", UserID: 2, Username: "bo", ExpiresAt: later},
		{ID: "c", UserID: 3, Username: "cy", ExpiresAt: later},
	} {
		if err := st.Forge(conn.ID).CreateSession(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()

	var out bytes.Buffer
	if err := runSignOut(ctx, getenv, []string{"alice", "nobody"}, &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "alice: signed out of 1 session") || !strings.Contains(got, "nobody: no sessions") {
		t.Errorf("output = %q", got)
	}
	out.Reset()
	if err := runSignOut(ctx, getenv, []string{"--all"}, &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "signed out of 2 sessions") {
		t.Errorf("output = %q", got)
	}

	for _, args := range [][]string{nil, {"--all", "alice"}, {"--everyone"}} {
		if err := runSignOut(ctx, getenv, args, &out); err == nil {
			t.Errorf("sign-out %q: no error", args)
		}
	}
	// Another GitLab's database is refused, like the server does.
	env["FORGE_URL"] = "https://gitlab.com"
	if err := runSignOut(ctx, getenv, []string{"--all"}, &out); err == nil {
		t.Error("sign-out against another forge's database: no error")
	}
}
