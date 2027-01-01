package main

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

var ctx = context.Background()

// settings gives the commands in a test a directory and a SQLite database of
// their own. It returns the database's address.
func settings(t *testing.T) string {
	t.Helper()
	t.Chdir(t.TempDir())
	dsn := "sqlite://" + filepath.Join(t.TempDir(), "p.db")
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("PUBLIC_URL", "https://pullabel.example.com")
	return dsn
}

// pullabel runs a command as main does. typed is what the person types; asked
// is what they're asked.
func pullabel(typed string, args ...string) (out, asked string, err error) {
	var o, a bytes.Buffer
	err = dispatch(args, strings.NewReader(typed), &o, &a)
	return o.String(), a.String(), err
}

// does runs a command that has to work without asking anything, and returns
// what it prints.
func does(t *testing.T, args ...string) string {
	t.Helper()
	out, asked, err := pullabel("", args...)
	if err != nil || asked != "" {
		t.Fatalf("%v: err = %v, asked %q, printed\n%s", args, err, asked, out)
	}
	return out
}

// fails runs a command that has to fail with want in its message.
func fails(t *testing.T, want string, args ...string) {
	t.Helper()
	out, _, err := pullabel("", args...)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%v: err = %v, want one with %q; printed\n%s", args, err, want, out)
	}
}

// has checks that a text has each of these in it.
func has(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, s := range parts {
		if !strings.Contains(text, s) {
			t.Errorf("no %q in:\n%s", s, text)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// openDB opens the database the commands use, as the server would.
func openDB(t *testing.T, dsn string) *store.Store {
	t.Helper()
	st, err := store.Open(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { st.Close() })
	return st
}

// signIn opens sessions on a forge, one for each name.
func signIn(t *testing.T, st *store.Store, slug string, names ...string) {
	t.Helper()
	c, err := st.ForgeBySlug(ctx, slug)
	must(t, err)
	for i, name := range names {
		must(t, st.Forge(c.ID).CreateSession(ctx, store.Session{
			ID: slug + name + string(rune('a'+i)), UserID: int64(i + 1), Username: name, ExpiresAt: time.Now().Add(time.Hour),
		}))
	}
}

func TestHTTPServerTimeouts(t *testing.T) {
	s := newHTTPServer(":0", http.NotFoundHandler())
	if s.ReadHeaderTimeout == 0 || s.ReadTimeout == 0 || s.IdleTimeout == 0 {
		t.Fatalf("timeouts: header=%v read=%v idle=%v", s.ReadHeaderTimeout, s.ReadTimeout, s.IdleTimeout)
	}
}

func TestHelpAndVersion(t *testing.T) {
	settings(t)
	fails(t, `unknown command "forge-app"`, "forge-app")
	for _, args := range []string{"help", "--help", "forge --help", "forge add -h", "init --help", "check --json --help", "serve --help"} {
		if out := does(t, strings.Fields(args)...); out != usage {
			t.Errorf("%s printed %q", args, out)
		}
	}
	if out := does(t, "version"); out != version+"\n" {
		t.Errorf("version = %q", out)
	}
}

// docs/install.md lists the commands as --help does, so the two can't drift.
func TestInstallDocListsTheCommands(t *testing.T) {
	doc, err := os.ReadFile("../../docs/install.md")
	if err != nil {
		t.Fatal(err)
	}
	body := usage[strings.Index(usage, "Usage:\n")+len("Usage:\n") : strings.Index(usage, "\nSettings are described")]
	for _, line := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		if !strings.Contains(string(doc), strings.TrimPrefix(line, "  ")+"\n") {
			t.Errorf("docs/install.md lacks the usage line %q", strings.TrimPrefix(line, "  "))
		}
	}
}
