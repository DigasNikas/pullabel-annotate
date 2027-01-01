package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
)

func githubServer(t *testing.T, forgeURL string) *httptest.Server {
	t.Helper()
	st := openStore(t)
	addForge(t, st, forge.Conn{Kind: "github", URL: forgeURL, ClientID: "Iv1.app"})
	ts := serve(t, newRouter(st, tokenIdP{}, nil))
	ts.URL += "/test"
	return ts
}

func post(t *testing.T, url, body string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, readBody(t, res), res.Header
}

// The server relays GitHub's device flow, which a page can't call itself,
// and needs only the app's client ID for it.
func TestForgeDeviceSignIn(t *testing.T) {
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Has("client_secret") {
			t.Errorf("client secret sent")
		}
		switch {
		case r.URL.Path == "/login/device/code":
			fmt.Fprint(w, `{"device_code":"dev123","user_code":"WDJB-MJHT","verification_uri":"https://github.com/login/device","expires_in":900,"interval":5}`)
		case r.Form.Get("device_code") == "approved":
			fmt.Fprint(w, `{"access_token":"ghu_a","refresh_token":"ghr_r","expires_in":28800}`)
		case r.Form.Get("device_code") == "dev123":
			fmt.Fprint(w, `{"error":"authorization_pending"}`)
		case r.Form.Get("device_code") == "old":
			fmt.Fprint(w, `{"error":"expired_token"}`)
		case r.Form.Get("refresh_token") == "ghr_r":
			fmt.Fprint(w, `{"access_token":"ghu_b","refresh_token":"ghr_s","expires_in":28800}`)
		default:
			fmt.Fprint(w, `{"error":"bad_refresh_token"}`)
		}
	}))
	defer gh.Close()
	ts := githubServer(t, gh.URL)

	code, body, h := post(t, ts.URL+"/api/forge/device", `{}`)
	if code != 200 || !strings.Contains(body, `"user_code":"WDJB-MJHT"`) || !strings.Contains(body, `"device_code":"dev123"`) || !strings.Contains(body, `"interval":5`) {
		t.Fatalf("start: %d %s", code, body)
	}
	if h.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", h.Get("Cache-Control"))
	}
	if code, body, _ := post(t, ts.URL+"/api/forge/device/token", `{"device_code":"dev123"}`); code != 202 || !strings.Contains(body, `"pending"`) {
		t.Fatalf("pending: %d %s", code, body)
	}
	if code, body, _ := post(t, ts.URL+"/api/forge/device/token", `{"device_code":"approved"}`); code != 200 || !strings.Contains(body, `"access_token":"ghu_a"`) {
		t.Fatalf("approved: %d %s", code, body)
	}
	if code, body, _ := post(t, ts.URL+"/api/forge/device/token", `{"device_code":"old"}`); code != 400 || !strings.Contains(body, `"expired_token"`) {
		t.Fatalf("expired: %d %s", code, body)
	}
	if code, body, _ := post(t, ts.URL+"/api/forge/refresh", `{"refresh_token":"ghr_r"}`); code != 200 || !strings.Contains(body, "ghu_b") {
		t.Fatalf("refresh: %d %s", code, body)
	}
	if code, _, _ := post(t, ts.URL+"/api/forge/refresh", `{"refresh_token":"nope"}`); code != 400 {
		t.Fatalf("bad refresh: %d", code)
	}
}

// GitLab signs in from the browser alone; the relay doesn't exist there.
func TestForgeDeviceSignInOnlyOnGitHub(t *testing.T) {
	ts, _, _ := newTestServer(t)
	if code, _, _ := post(t, ts.URL+"/api/forge/device", `{}`); code != 404 {
		t.Fatalf("status %d", code)
	}
}

// A GitHub App without device flow is refused with its reason, which the
// sign-in page turns into what to fix.
func TestForgeDeviceSignInRefused(t *testing.T) {
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"error":"device_flow_disabled","error_description":"Device Flow must be explicitly enabled for this App"}`))
	}))
	defer gh.Close()
	ts := githubServer(t, gh.URL)
	code, body, _ := post(t, ts.URL+"/api/forge/device", `{}`)
	if code != 400 || !strings.Contains(body, `"device_flow_disabled"`) {
		t.Fatalf("start: %d %s", code, body)
	}
}

// A page left open while its forge was removed, and another got its address,
// still has the first one's tokens. Its requests say which forge they're for,
// so this server doesn't pass the tokens on to the second.
func TestTokensForTheForgeBefore(t *testing.T) {
	var asked atomic.Int32
	gh := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		http.NotFound(w, r)
	}))
	st := openStore(t)
	conn, _ := addForge(t, st, forge.Conn{Slug: "acme", Kind: "github", URL: gh.URL, ClientID: "Iv1.app"})
	h := NewRouter(config.Config{PublicURL: origin}, st, nil, RouterOptions{})
	for path, body := range map[string]string{
		"/api/session":            `{"access_token":"ghu_a"}`,
		"/api/forge/device":       `{}`,
		"/api/forge/device/token": `{"device_code":"dev123"}`,
		"/api/forge/refresh":      `{"refresh_token":"ghr_r"}`,
	} {
		for _, c := range []struct {
			page    string // the forge the request says it's for
			refused bool
		}{{"", false}, {conn.ID, false}, {"the-one-before", true}} {
			asked.Store(0)
			req := httptest.NewRequest("POST", "/acme"+path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", origin)
			if c.page != "" {
				req.Header.Set("Pullabel-Forge", c.page)
			}
			res := httptest.NewRecorder()
			h.ServeHTTP(res, req)
			refused := res.Code == 412 && strings.Contains(res.Body.String(), `"forge_changed"`)
			if refused != c.refused || (asked.Load() == 0) != c.refused {
				t.Errorf("%s from a page for %q: %d %s, and GitHub was asked %d times", path, c.page, res.Code, res.Body, asked.Load())
			}
		}
	}
}
