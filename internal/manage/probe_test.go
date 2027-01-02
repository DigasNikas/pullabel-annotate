package manage

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"io"
	"log"
	"math/big"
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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "pullabel-annotate" { // as at sign-in: some forges mind
			t.Errorf("%s is from %q", r.URL.Path, r.UserAgent())
		}
		h(w, r)
	}))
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

// noToken is what every forge's API answers to someone without a token.
func noToken(w http.ResponseWriter) {
	w.WriteHeader(http.StatusUnauthorized)
	w.Write([]byte(`{"message":"401 Unauthorized"}`))
}

// oauthForge stands for GitLab (api /api/v4, token /oauth/token) or Gitea: its
// API wants a token, and its token endpoint refuses a made-up code with answer.
func oauthForge(t *testing.T, api, token string, status int, answer string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == api+"/user":
			noToken(w)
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

// A connection can be tested before it's stored, as someone typed it.
func TestTestConn(t *testing.T) {
	m := newManager(t)
	for kind, paths := range map[string][2]string{
		"gitlab": {"/api/v4", "/oauth/token"},
		"gitea":  {"/api/v1", "/login/oauth/access_token"},
	} {
		for _, tc := range []struct{ answer, app string }{
			{`{"error":"invalid_grant"}`, "ok"}, {`{"error":"invalid_client"}`, "fail"}, {"<html>", "skip"},
		} {
			srv := httptest.NewServer(oauthForge(t, paths[0], paths[1], 400, tc.answer))
			got, err := m.TestConn(ctx, forge.Conn{Kind: strings.ToUpper(kind), URL: srv.URL + "/", ClientID: " app-1"})
			srv.Close()
			must(t, err)
			want(t, got, "ok", srv.URL+paths[0]+" answers", tc.app, "app-1")
		}
	}
	if stored := list(t, m); len(stored) != 0 {
		t.Errorf("testing stored %+v", stored)
	}
}

// Forgejo has no app to ask about.
func TestProbeWithoutAnApp(t *testing.T) {
	want(t, probe(t, "forgejo", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/user" {
			t.Errorf("asked for %s", r.URL.Path)
		}
		noToken(w)
	}), "ok", "", "skip", "only sign in with personal access tokens")
}

// On GitHub the app is checked by starting a device sign-in, which needs
// Enable Device Flow ticked.
func TestProbeGitHub(t *testing.T) {
	gitHub := func(status int, answer string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v3/user":
				noToken(w)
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

// Whatever else is at the address answers too, but not as the forge's API does.
func TestProbeSomethingElse(t *testing.T) {
	for _, tc := range []struct {
		what   string
		status int
		body   string
		ok     bool
	}{
		{"a website that has a page for every address", 200, "<!doctype html>", false},
		{"an API that knows everyone", 200, `{"message":"hello"}`, false},
		{"a forge of another kind", 404, "Not Found", false},
		{"an API without this address", 404, `{"message":"404 Not Found"}`, false},
		{"a sign-in page", 302, "<html>", false},
		{"a password in front of it", 401, "<html>", false},
		{"an empty answer", 401, "", false},
		// GitHub refuses those who ask often, with or without a token.
		{"GitHub after many questions", 403, `{"message":"API rate limit exceeded"}`, true},
		{"GitHub after too many", 429, `{"message":"API rate limit exceeded"}`, true},
	} {
		t.Run(tc.what, func(t *testing.T) {
			got := probe(t, "forgejo", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			})
			if tc.ok {
				want(t, got, "ok", "/api/v1", "skip", "")
				return
			}
			want(t, got, "fail", "not as forgejo's API does", "skip", "the forge has to answer first")
			if !strings.Contains(got[0].Detail, "/api/v1") || !strings.Contains(got[0].Detail, "--kind") || !strings.Contains(got[0].Detail, "--url") {
				t.Errorf("%q doesn't say where it asked and what to check", got[0].Detail)
			}
		})
	}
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
		{"gitlab", "/api/v4/user", "fail", "within 2s", "skip", "forge"},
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
				noToken(w)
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

// Redirects aren't followed: the address is the admin's to choose, not the
// forge's.
func TestProbeDoesntFollowRedirects(t *testing.T) {
	for _, from := range []string{"/api/v4/user", "/oauth/token"} {
		got := probe(t, "gitlab", func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case from:
				http.Redirect(w, r, "/elsewhere", http.StatusFound)
			case "/elsewhere":
				t.Errorf("followed a redirect from %s", from)
			default:
				noToken(w)
			}
		})
		if got[1].Status != "skip" {
			t.Errorf("a redirect from %s: %+v, want no verdict on the app", from, got)
		}
	}
}

// A certificate is an answer too, and the names in it are its owner's. What's
// wrong with it can be said without them.
func TestProbeSaysWhatsWrongWithACertificate(t *testing.T) {
	const secret = "s3cret.internal"
	for _, tc := range []struct {
		what  string
		ends  time.Time
		names []string
		says  string
	}{
		{"for another name", time.Now().Add(time.Hour), []string{secret}, "its certificate is for another name"},
		{"expired", time.Now().Add(-time.Hour), nil, "its certificate has expired, or isn't valid yet"},
		{"from nobody known", time.Now().Add(time.Hour), nil, "its certificate isn't from an authority this machine trusts"},
	} {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		must(t, err)
		who := &x509.Certificate{
			SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: secret, Organization: []string{secret}},
			NotBefore: time.Now().Add(-2 * time.Hour), NotAfter: tc.ends, DNSNames: tc.names,
		}
		if tc.names == nil {
			who.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1)} // where it is
		}
		der, err := x509.CreateCertificate(rand.Reader, who, who, key.Public(), key)
		must(t, err)
		srv := httptest.NewUnstartedServer(http.NotFoundHandler())
		srv.Config.ErrorLog = log.New(io.Discard, "", 0) // it's told that it isn't trusted
		srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
		srv.StartTLS()
		at := srv.URL
		if tc.names != nil {
			at = strings.Replace(at, "127.0.0.1", "localhost", 1) // Go's error then lists the names it's for
		}
		got := probeURL(t, newManager(t), "gitlab", at)
		srv.Close()
		want(t, got, "fail", tc.says, "skip", "forge")
		if strings.Contains(got[0].Detail, "s3cret") {
			t.Errorf("%s: %+v repeats what's in the certificate", tc.what, got[0])
		}
	}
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
