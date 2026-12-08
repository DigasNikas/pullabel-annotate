package httpapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

func TestOriginGuard(t *testing.T) {
	ts, _, _ := newTestServer(t)
	cases := []struct {
		name, origin, ctype string
		want                int
	}{
		{"no origin", "", "application/json", 403},
		{"wrong origin", "https://evil.example", "application/json", 403},
		{"text/plain", "https://pullabel.example.com", "text/plain", 403},
		{"ok", "https://pullabel.example.com", "application/json; charset=utf-8", 401},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, _ := http.NewRequest("POST", ts.URL+"/api/session", strings.NewReader(`{"access_token":"bad"}`))
			if c.origin != "" {
				r.Header.Set("Origin", c.origin)
			}
			r.Header.Set("Content-Type", c.ctype)
			res, err := http.DefaultClient.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != c.want {
				t.Fatalf("status %d, want %d", res.StatusCode, c.want)
			}
		})
	}
}

// Opening the app at another address than PUBLIC_URL (localhost while it is
// configured for a public host, say) is a setup mistake, and the error says so.
func TestOriginGuardNamesPublicURL(t *testing.T) {
	ts, _, _ := newTestServer(t)
	r, _ := http.NewRequest("POST", ts.URL+"/api/session", strings.NewReader(`{}`))
	r.Header.Set("Origin", "http://localhost:8080")
	r.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 403 || !strings.Contains(string(b), "https://pullabel.example.com") {
		t.Fatalf("status %d, body %s", res.StatusCode, b)
	}
}

func TestSecurityHeaders(t *testing.T) {
	ts, _, _ := newTestServer(t)
	for _, p := range []string{"/healthz", "/api/config", "/api/me"} {
		res, err := http.Get(ts.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		want := "default-src 'self'; connect-src 'self' https://gitlab.example.com; img-src 'self' data: https://gitlab.example.com; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
		if got := res.Header.Get("Content-Security-Policy"); got != want {
			t.Errorf("%s CSP = %q", p, got)
		}
		if res.Header.Get("X-Content-Type-Options") != "nosniff" || res.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s headers = %v", p, res.Header)
		}
	}
}

func TestConfigEndpoint(t *testing.T) {
	ts, _, _ := newTestServer(t)
	res, _ := http.Get(ts.URL + "/api/config")
	body := readBody(t, res)
	want := `{"forge":"gitlab","forge_url":"https://gitlab.example.com","api_url":"https://gitlab.example.com/api/v4","client_id":"client-1","token_login":false}`
	if strings.TrimSpace(body) != want {
		t.Fatalf("body = %s", body)
	}
}

func TestReadyz(t *testing.T) {
	ts, st, _ := newTestServer(t)
	for _, p := range []string{"/healthz", "/readyz"} {
		if res, _ := http.Get(ts.URL + p); res.StatusCode != 200 || readBody(t, res) != "ok" {
			t.Fatalf("%s not ok before close", p)
		}
	}
	st.Close()
	if res, _ := http.Get(ts.URL + "/readyz"); res.StatusCode != 503 {
		t.Fatalf("readyz after close = %d", res.StatusCode)
	}
	if res, _ := http.Get(ts.URL + "/healthz"); res.StatusCode != 200 {
		t.Fatalf("healthz after close = %d", res.StatusCode)
	}
}

// On GitHub the browser talks to api.github.com, and the client secret, which
// only the server uses, never reaches the page.
func TestGitHubConfigAndCSP(t *testing.T) {
	st, err := store.Open(context.Background(), "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := config.Config{
		Forge: "github", ForgeURL: "https://github.com", ForgeAPIURL: "https://api.github.com",
		ForgeClientID: "Iv1.abc", ForgeClientSecret: "very-secret", PublicURL: origin, AllowAll: true,
	}
	ts := httptest.NewServer(NewServer(cfg, st, tokenIdP{}, nil))
	defer ts.Close()
	res, err := http.Get(ts.URL + "/api/config")
	if err != nil {
		t.Fatal(err)
	}
	body := readBody(t, res)
	if strings.Contains(body, "very-secret") || !strings.Contains(body, `"forge":"github"`) || !strings.Contains(body, `"api_url":"https://api.github.com"`) {
		t.Fatalf("config = %s", body)
	}
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "connect-src 'self' https://github.com https://api.github.com;") {
		t.Fatalf("csp = %s", csp)
	}
}
