package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A fake GitLab: its API answers, and its token endpoint refuses a made-up
// code with invalid_grant for a known client, invalid_client otherwise (as
// GitLab does: its authorize page sends everyone to sign in first).
func fakeGitLab(t *testing.T, clientID string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/oauth/token" && r.FormValue("client_id") == clientID:
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_grant"}`))
		case r.URL.Path == "/oauth/token":
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"invalid_client","error_description":"Client authentication failed due to unknown client"}`))
		default:
			w.WriteHeader(http.StatusUnauthorized) // the API, without a token
			w.Write([]byte(`{"message":"401 Unauthorized"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// addGitLab adds a forge at url whose app is app-1, with token sign-in too.
func addGitLab(t *testing.T, slug, url string, more ...string) {
	t.Helper()
	does(t, append([]string{"forge", "add", slug, "--name=" + slug, "--kind=gitlab", "--url=" + url, "--client-id=app-1", "--allowed-groups=*"}, more...)...)
}

// check runs check and returns its lines as {name: status}, and all it prints.
func check(t *testing.T) (map[string]string, string, error) {
	t.Helper()
	out, _, err := pullabel("", "check")
	if err != nil && !errors.Is(err, errReported) {
		t.Fatalf("check: %v", err)
	}
	lines := map[string]string{}
	for line := range strings.Lines(out) {
		status, rest, _ := strings.Cut(line, " ")
		name, _, _ := strings.Cut(strings.TrimLeft(rest, " "), ": ")
		lines[name] = status
	}
	return lines, out, err
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	must(t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestCheckAGoodSetup(t *testing.T) {
	settings(t)
	addGitLab(t, "acme", fakeGitLab(t, "app-1").URL)
	does(t, "forge", "add", "zeta", "--name=Zeta", "--kind=gitlab", "--url="+fakeGitLab(t, "").URL, "--token-login", "--allowed-groups=*")
	got, out, err := check(t)
	want := map[string]string{"settings": "ok", "database": "ok", "forge acme": "ok", "app acme": "ok", "forge zeta": "ok", "app zeta": "skip"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("check = %v, %v; want %v\n%s", got, err, want, out)
	}
	has(t, out, "https://pullabel.example.com")
}

func TestCheckFindsProblems(t *testing.T) {
	settings(t)
	good := fakeGitLab(t, "app-1").URL
	addGitLab(t, "acme", good)
	addGitLab(t, "gone", "http://127.0.0.1:1")
	does(t, "forge", "add", "wrong", "--name=Wrong", "--kind=gitlab", "--url="+good, "--client-id=nobody", "--allowed-groups=*")
	got, out, err := check(t)
	want := map[string]string{
		"settings": "ok", "database": "ok", "forge acme": "ok", "app acme": "ok",
		"forge gone": "fail", "app gone": "skip", "forge wrong": "ok", "app wrong": "fail",
	}
	if err == nil || !reflect.DeepEqual(got, want) {
		t.Errorf("check = %v, %v; want %v\n%s", got, err, want, out)
	}

	t.Setenv("DATABASE_URL", "sqlite:///no/such/dir/p.db")
	got, out, err = check(t)
	if want := map[string]string{"settings": "ok", "database": "fail", "forges": "skip"}; err == nil || !reflect.DeepEqual(got, want) {
		t.Errorf("a database that can't be made: %v, %v; want %v\n%s", got, err, want, out)
	}

	t.Setenv("PUBLIC_URL", "pullabel.example.com")
	got, out, err = check(t)
	if want := map[string]string{"settings": "fail", "database": "skip", "forges": "skip"}; err == nil || !reflect.DeepEqual(got, want) {
		t.Errorf("settings that don't load: %v, %v; want %v\n%s", got, err, want, out)
	}
	has(t, out, "PUBLIC_URL")
	fails(t, `unknown option "--jsn"`, "check", "--jsn")
	fails(t, `unexpected "acme"`, "check", "acme")
}

// The server refuses a database that another version made, so check does.
func TestCheckAnotherVersionsDatabase(t *testing.T) {
	dsn := settings(t)
	openDB(t, dsn).Close()
	db, err := sql.Open("sqlite", "file:"+strings.TrimPrefix(dsn, "sqlite://"))
	must(t, err)
	defer db.Close()
	_, err = db.Exec("INSERT INTO schema_version VALUES (99)")
	must(t, err)
	got, out, err := check(t)
	if want := map[string]string{"settings": "ok", "database": "fail", "forges": "skip"}; err == nil || !reflect.DeepEqual(got, want) {
		t.Errorf("check = %v, %v; want %v\n%s", got, err, want, out)
	}
	has(t, out, "a newer version of Pullabel")
}

func TestCheckWarns(t *testing.T) {
	settings(t)
	got, out, err := check(t)
	if want := map[string]string{"settings": "ok", "database": "ok", "forges": "warn"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("before the first forge: %v, %v; want %v\n%s", got, err, want, out)
	}
	has(t, out, "no forges yet, so nobody can sign in: pullabel-annotate admin prints a link to the page to add one")

	t.Setenv("PUBLIC_URL", "http://pullabel.lan:8080")
	addGitLab(t, "acme", fakeGitLab(t, "app-1").URL, "--admins=alice,id:7,bo")
	got, out, err = check(t)
	want := map[string]string{"settings": "ok", "public-url": "warn", "database": "ok", "forge acme": "ok", "app acme": "ok", "admins acme": "warn"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("warnings alone don't fail: %v, %v; want %v\n%s", got, err, want, out)
	}
	has(t, out, "plain HTTP", "(alice, bo)")
}

// Check looks. It doesn't make a database, nor change one.
func TestCheckChangesNothing(t *testing.T) {
	settings(t)
	t.Setenv("DATABASE_URL", "")
	t.Setenv("PULLABEL_DATA", "data")
	if got, out, err := check(t); err != nil || got["database"] != "ok" || got["forges"] != "warn" {
		t.Errorf("check = %v, %v\n%s", got, err, out)
	}
	if got := files(t, "."); len(got) != 0 {
		t.Errorf("files after = %v, want none", got)
	}
	addGitLab(t, "acme", fakeGitLab(t, "app-1").URL)
	before, err := os.ReadFile("data/pullabel.db")
	must(t, err)
	if got, out, err := check(t); err != nil || got["forge acme"] != "ok" {
		t.Errorf("check = %v, %v\n%s", got, err, out)
	}
	if got := files(t, "data"); !reflect.DeepEqual(got, []string{"pullabel.db"}) {
		t.Errorf("files after = %v, want only the database", got)
	}
	if after, _ := os.ReadFile("data/pullabel.db"); !reflect.DeepEqual(before, after) {
		t.Error("check changed the database")
	}
}

// Every forge is asked at the same time: one that doesn't answer takes 5
// seconds to give up on.
func TestCheckAsksForgesTogether(t *testing.T) {
	settings(t)
	gitlab := fakeGitLab(t, "app-1").Config.Handler
	arrived := make(chan bool, 2)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Nobody is answered until both are asked.
		arrived <- true
		for len(arrived) < 2 && r.Context().Err() == nil {
			time.Sleep(time.Millisecond)
		}
		gitlab.ServeHTTP(w, r)
	}))
	t.Cleanup(slow.Close)
	for _, slug := range []string{"acme", "zeta"} {
		does(t, "forge", "add", slug, "--name=x", "--kind=gitlab", "--url="+slow.URL, "--token-login", "--allowed-groups=*")
	}
	if got, out, err := check(t); err != nil || got["forge acme"] != "ok" || got["forge zeta"] != "ok" {
		t.Errorf("check = %v, %v\n%s", got, err, out)
	}
}

func TestCheckJSON(t *testing.T) {
	settings(t)
	url := fakeGitLab(t, "app-1").URL
	addGitLab(t, "acme", url)
	got, err := data(t, "", "check")
	checks, _ := got["checks"].([]any)
	if err != nil || got["ok"] != true || len(checks) != 4 ||
		!reflect.DeepEqual(checks[2], map[string]any{"name": "forge acme", "status": "ok", "detail": url + "/api/v4 answers"}) {
		t.Errorf("check = %v, %v", got, err)
	}
	t.Setenv("SESSION_TTL", "soon")
	got, err = data(t, "", "check")
	checks, _ = got["checks"].([]any)
	if !errors.Is(err, errReported) || got["ok"] != false || len(checks) != 3 || checks[0].(map[string]any)["status"] != "fail" {
		t.Errorf("settings that don't load: %v, %v", got, err)
	}
}

// postgres makes an empty schema for an ordinary role and returns its address,
// for that role or for the superuser. It skips the test without a Postgres.
func postgres(t *testing.T, superuser bool) string {
	t.Helper()
	base := os.Getenv("PULLABEL_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("PULLABEL_TEST_POSTGRES_URL not set")
	}
	db, err := sql.Open("pgx", base)
	must(t, err)
	t.Cleanup(func() { db.Close() })
	const role = "pullabel_app"
	db.Exec("CREATE ROLE " + role + " LOGIN PASSWORD '" + role + "'") // or it's there already
	b := make([]byte, 6)
	rand.Read(b)
	schema := "t_" + hex.EncodeToString(b)
	_, err = db.Exec("CREATE SCHEMA " + schema + " AUTHORIZATION " + role)
	must(t, err)
	t.Cleanup(func() { db.Exec("DROP SCHEMA " + schema + " CASCADE") })
	u, err := url.Parse(base)
	must(t, err)
	if !superuser {
		u.User = url.UserPassword(role, role)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

// Postgres only checks that forges are kept apart for an ordinary role, which
// matters once there are two.
func TestCheckRowSecurity(t *testing.T) {
	for who, superuser := range map[string]bool{"superuser": true, "ordinary role": false} {
		t.Run(who, func(t *testing.T) {
			dsn := postgres(t, superuser)
			settings(t)
			t.Setenv("DATABASE_URL", dsn)
			url := fakeGitLab(t, "app-1").URL
			if got, out, err := check(t); err != nil || got["database"] != "ok" || got["forges"] != "warn" {
				t.Errorf("an empty database: %v, %v\n%s", got, err, out)
			}
			addGitLab(t, "acme", url)
			if got, out, err := check(t); err != nil || got["forge acme"] != "ok" || got["row-level security"] != "" {
				t.Errorf("one forge: %v, %v\n%s", got, err, out)
			}
			addGitLab(t, "zeta", url)
			got, out, err := check(t)
			want := ""
			if superuser {
				want = "warn"
				has(t, out, "ordinary role", "docs/operations.md#how-forges-are-kept-apart")
			}
			if err != nil || got["forge zeta"] != "ok" || got["row-level security"] != want {
				t.Errorf("two forges: %v, %v; want row-level security %q\n%s", got, err, want, out)
			}
		})
	}
}
