package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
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
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func checkWith(t *testing.T, env map[string]string, args ...string) (string, bool) {
	t.Helper()
	var out bytes.Buffer
	ok := runCheck(func(k string) string { return env[k] }, args, &out)
	return out.String(), ok
}

func status(t *testing.T, out, name string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 1 && strings.TrimSuffix(f[1], ":") == name {
			return f[0]
		}
	}
	t.Fatalf("no %q line in:\n%s", name, out)
	return ""
}

func goodEnv(t *testing.T, forgeURL string) map[string]string {
	return map[string]string{
		"FORGE": "gitlab", "FORGE_URL": forgeURL, "FORGE_CLIENT_ID": "app-1",
		"PUBLIC_URL": "https://pullabel.example.com", "ALLOWED_GROUPS": "acme",
		"DATABASE_URL": "sqlite://" + filepath.Join(t.TempDir(), "p.db"),
	}
}

func TestCheckAGoodSetup(t *testing.T) {
	srv := fakeGitLab(t, "app-1")
	out, ok := checkWith(t, goodEnv(t, srv.URL))
	if !ok {
		t.Fatalf("a good setup failed:\n%s", out)
	}
	for _, name := range []string{"settings", "database", "forge", "app"} {
		if s := status(t, out, name); s != "ok" {
			t.Errorf("%s = %s\n%s", name, s, out)
		}
	}
}

func TestCheckFindsProblems(t *testing.T) {
	srv := fakeGitLab(t, "app-1")

	env := goodEnv(t, srv.URL)
	env["FORGE_CLIENT_ID"] = "nobody"
	if out, ok := checkWith(t, env); ok || status(t, out, "app") != "fail" {
		t.Errorf("an unknown client ID must fail:\n%s", out)
	}

	env = goodEnv(t, srv.URL)
	env["ALLOWED_GROUPS"] = ""
	out, ok := checkWith(t, env)
	if ok || status(t, out, "settings") != "fail" || !strings.Contains(out, "ALLOWED_GROUPS") || status(t, out, "database") != "skip" {
		t.Errorf("bad settings must fail and skip the rest:\n%s", out)
	}

	env = goodEnv(t, "http://127.0.0.1:1")
	if out, ok := checkWith(t, env); ok || status(t, out, "forge") != "fail" {
		t.Errorf("an unreachable forge must fail:\n%s", out)
	}

	env = goodEnv(t, srv.URL)
	env["DATABASE_URL"] = "sqlite:///no/such/dir/p.db"
	if out, ok := checkWith(t, env); ok || status(t, out, "database") != "fail" {
		t.Errorf("a database that can't be made must fail:\n%s", out)
	}
}

func TestCheckWarns(t *testing.T) {
	srv := fakeGitLab(t, "app-1")
	env := goodEnv(t, srv.URL)
	env["PUBLIC_URL"] = "http://pullabel.lan:8080"
	env["ADMINS"] = "alice"
	out, ok := checkWith(t, env)
	if !ok {
		t.Fatalf("warnings alone must not fail:\n%s", out)
	}
	if !strings.Contains(out, "warn") || !strings.Contains(out, "plain HTTP") || !strings.Contains(out, "alice") {
		t.Errorf("want warnings about plain HTTP and admins by username:\n%s", out)
	}
}

func TestCheckWithoutAnApp(t *testing.T) {
	env := goodEnv(t, fakeGitLab(t, "x").URL)
	env["FORGE_CLIENT_ID"] = ""
	env["ALLOW_TOKEN_LOGIN"] = "true"
	out, ok := checkWith(t, env)
	if !ok || status(t, out, "app") != "skip" {
		t.Errorf("token sign-in only: app is skipped, not failed:\n%s", out)
	}
}

func TestCheckJSON(t *testing.T) {
	env := goodEnv(t, fakeGitLab(t, "app-1").URL)
	env["ALLOWED_GROUPS"] = ""
	out, ok := checkWith(t, env, "--json")
	var got struct {
		OK     bool `json:"ok"`
		Checks []struct {
			Name, Status, Detail string
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if ok || got.OK || len(got.Checks) == 0 || got.Checks[0].Name != "settings" || got.Checks[0].Status != "fail" {
		t.Errorf("json = %+v", got)
	}
}

// On GitHub the app is checked by starting a device sign-in, which needs
// Enable Device Flow ticked.
func TestCheckGitHubApp(t *testing.T) {
	disabled := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login/device/code" {
			if disabled {
				w.Write([]byte(`{"error":"device_flow_disabled","error_description":"Device Flow must be explicitly enabled for this App"}`))
				return
			}
			w.Write([]byte(`{"device_code":"d","user_code":"U-1","verification_uri":"https://github.com/login/device","expires_in":900,"interval":5}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	env := goodEnv(t, srv.URL)
	env["FORGE"] = "github"
	if out, ok := checkWith(t, env); !ok || status(t, out, "app") != "ok" {
		t.Errorf("device flow on:\n%s", out)
	}
	disabled = true
	if out, ok := checkWith(t, env); ok || status(t, out, "app") != "fail" || !strings.Contains(out, "Enable Device Flow") {
		t.Errorf("device flow off:\n%s", out)
	}
}
