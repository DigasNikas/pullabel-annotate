package manage

import (
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/forge"
)

// probe adds a connection of this kind to a forge that h stands for, with the
// app app-1, and returns what testing it says.
func probe(t *testing.T, kind string, h http.HandlerFunc) []Result {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return probeURL(t, newManager(t), kind, srv.URL)
}

func probeURL(t *testing.T, m *Manager, kind, url string) []Result {
	t.Helper()
	c := forge.Conn{Slug: "acme", Name: "Acme", Kind: kind, URL: url, ClientID: "app-1", AllowedGroups: []string{"*"}}
	if kind == "forgejo" {
		c.ClientID, c.TokenLogin = "", true
	}
	add(t, m, c)
	results, err := m.Test(ctx, "acme")
	must(t, err)
	return results
}

// want checks the two lines: whether the forge answers, and about the app, with
// a word each has to say.
func want(t *testing.T, got []Result, forgeStatus, forgeSays, appStatus, appSays string) {
	t.Helper()
	if len(got) != 2 || got[0].Name != "forge" || got[1].Name != "app" {
		t.Fatalf("results = %+v, want one about the forge and one about the app", got)
	}
	if got[0].Status != forgeStatus || !strings.Contains(got[0].Detail, forgeSays) {
		t.Errorf("forge: %+v, want %s with %q", got[0], forgeStatus, forgeSays)
	}
	if got[1].Status != appStatus || !strings.Contains(got[1].Detail, appSays) {
		t.Errorf("app: %+v, want %s with %q", got[1], appStatus, appSays)
	}
}

// oauthForge stands for GitLab (api /api/v4, token /oauth/token) or Gitea: its
// API answers 401 without a token, and its token endpoint refuses a made-up
// code with answer.
func oauthForge(t *testing.T, api, token string, status int, answer string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == api:
			w.WriteHeader(http.StatusUnauthorized)
		case r.Method == "POST" && r.URL.Path == token:
			if r.FormValue("client_id") != "app-1" || r.FormValue("redirect_uri") != "https://pullabel.example.com/callback" {
				t.Errorf("asked about %v", r.Form)
			}
			w.WriteHeader(status)
			w.Write([]byte(answer))
		default:
			t.Errorf("asked for %s %s", r.Method, r.URL.Path)
		}
	}
}

func TestProbeOAuthForges(t *testing.T) {
	for kind, paths := range map[string][2]string{
		"gitlab": {"/api/v4", "/oauth/token"},
		"gitea":  {"/api/v1", "/login/oauth/access_token"},
	} {
		t.Run(kind, func(t *testing.T) {
			want(t, probe(t, kind, oauthForge(t, paths[0], paths[1], 400, `{"error":"invalid_grant"}`)), "ok", paths[0], "ok", "app-1")
			want(t, probe(t, kind, oauthForge(t, paths[0], paths[1], 401, `{"error":"invalid_client"}`)), "ok", "", "fail", "app-1")
			// An answer that says nothing about the app.
			want(t, probe(t, kind, oauthForge(t, paths[0], paths[1], 404, "<html>")), "ok", "", "skip", "app-1")
			want(t, probe(t, kind, oauthForge(t, paths[0], paths[1], 200, `{"error":"odd"}`)), "ok", "", "skip", "app-1")
			want(t, probe(t, kind, oauthForge(t, paths[0], paths[1], 500, `{"error":"server_error"}`)), "ok", "", "skip", "app-1")
		})
	}
}

// Forgejo has no app to ask about.
func TestProbeWithoutAnApp(t *testing.T) {
	want(t, probe(t, "forgejo", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1" {
			t.Errorf("asked for %s", r.URL.Path)
		}
	}), "ok", "", "skip", "personal access tokens")
}

// On GitHub the app is checked by starting a device sign-in, which needs
// Enable Device Flow ticked.
func TestProbeGitHub(t *testing.T) {
	gitHub := func(status int, answer string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v3":
				w.WriteHeader(http.StatusUnauthorized)
			case "/login/device/code":
				w.WriteHeader(status)
				w.Write([]byte(answer))
			default:
				t.Errorf("asked for %s", r.URL.Path)
			}
		}
	}
	want(t, probe(t, "github", gitHub(200, `{"device_code":"d","user_code":"U-1","verification_uri":"https://github.com/login/device"}`)), "ok", "", "ok", "app-1")
	want(t, probe(t, "github", gitHub(200, `{"error":"device_flow_disabled"}`)), "ok", "", "fail", "Enable Device Flow")
	want(t, probe(t, "github", gitHub(404, `{"error":"Not Found"}`)), "ok", "", "fail", "Client ID")
	want(t, probe(t, "github", gitHub(200, `{"error":"unauthorized_client"}`)), "ok", "", "fail", "app-1")
}

func TestProbeAForgeThatDoesntAnswer(t *testing.T) {
	want(t, probe(t, "gitlab", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }), "fail", "error", "skip", "forge")

	closed := httptest.NewServer(nil)
	closed.Close()
	want(t, probeURL(t, newManager(t), "gitlab", closed.URL), "fail", "refused", "skip", "forge")

	// Its certificate is from an authority nobody here knows.
	private := httptest.NewUnstartedServer(http.NotFoundHandler())
	private.Config.ErrorLog = log.New(io.Discard, "", 0) // it's told that it isn't trusted
	private.StartTLS()
	defer private.Close()
	want(t, probeURL(t, newManager(t), "gitlab", private.URL), "fail", "certificate", "skip", "forge")

	_, err := newManager(t).Test(ctx, "nobody")
	refused(t, "a forge that isn't there", err, `"nobody"`)
}

func TestProbeGivesUp(t *testing.T) {
	if m := newManager(t); m.timeout != 5*time.Second {
		t.Errorf("it waits %v, want 5s", m.timeout)
	}
	for _, tc := range []struct{ kind, slow, forgeStatus, forgeSays, appStatus, appSays string }{
		{"gitlab", "/api/v4", "fail", "within 2s", "skip", "forge"},
		{"gitlab", "/oauth/token", "ok", "", "fail", "within 2s"},
		{"github", "/login/device/code", "ok", "", "fail", "within 2s"},
	} {
		t.Run(tc.kind+tc.slow, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == tc.slow {
					r.ParseForm() // or the server doesn't notice that nobody waits for it
					<-r.Context().Done()
				}
			}))
			t.Cleanup(srv.Close)
			m := newManager(t)
			m.timeout = 2 * time.Second // what does answer has that long, on a busy machine too
			started := time.Now()
			want(t, probeURL(t, m, tc.kind, srv.URL), tc.forgeStatus, tc.forgeSays, tc.appStatus, tc.appSays)
			if d := time.Since(started); d > 10*time.Second {
				t.Errorf("it took %v to give up", d)
			}
		})
	}
}

// Redirects aren't followed: that's an answer, and the address is the admin's
// to choose, not the forge's.
func TestProbeDoesntFollowRedirects(t *testing.T) {
	want(t, probe(t, "gitlab", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			t.Error("followed a redirect")
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}), "ok", "", "skip", "")
}

// Testing says whether the forge answers and knows the app, never what it
// answered: the address could be anything the server can reach.
func TestProbeDoesntRepeatTheAnswer(t *testing.T) {
	const secret = "s3cret"
	both, _ := json.Marshal(map[string]string{"error": secret, "error_description": secret, "message": secret})
	answer := func(status int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "https://"+secret+".example.com")
			w.WriteHeader(status)
			w.Write(both)
		}
	}
	// Something that isn't a web server, and says so.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Read(make([]byte, 1<<16))                 // closing with the question unread would end it sooner
			c.Write([]byte("ready " + secret + "\r\n")) // Go's error has the second word in it
			c.Close()
		}
	}()
	for _, kind := range []string{"gitlab", "gitea", "github"} {
		var results []Result
		for _, status := range []int{200, 302, 400, 401, 404, 500} {
			results = append(results, probe(t, kind, answer(status))...)
		}
		results = append(results, probeURL(t, newManager(t), kind, "http://"+ln.Addr().String())...)
		if last := results[len(results)-2]; last.Status != "fail" {
			t.Errorf("%s: what isn't a web server: %+v", kind, last)
		}
		for _, r := range results {
			if strings.Contains(r.Detail, secret) {
				t.Errorf("%s: %+v repeats what the forge answered", kind, r)
			}
		}
	}
}
