package httpapi

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/DigasNikas/pullabel-annotate/internal/forge"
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
	for _, p := range []string{"/api/config", "/api/me", "/api/nope"} {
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
	st := openStore(t)
	conn, _ := addForge(t, st, forge.Conn{Slug: "acme", Name: "GitLab (internal)", AllowedGroups: []string{"secret/group"}, Admins: []string{"id:7"}})
	res := get(newRouter(st, tokenIdP{}, nil), "/acme/api/config")
	want := `{"id":"` + conn.ID + `","slug":"acme","name":"GitLab (internal)","forge":"gitlab","forge_url":"https://gitlab.example.com","api_url":"https://gitlab.example.com/api/v4","client_id":"client-1","token_login":false}`
	if got := strings.TrimSpace(res.Body.String()); got != want {
		t.Fatalf("config = %s\nwant     %s", got, want)
	}
}

// On GitHub the browser talks to api.github.com.
func TestGitHubConfigAndCSP(t *testing.T) {
	st := openStore(t)
	addForge(t, st, forge.Conn{Kind: "github", URL: "https://github.com", ClientID: "Iv1.abc"})
	res, err := http.Get(serve(t, newRouter(st, tokenIdP{}, nil)).URL + "/test/api/config")
	if err != nil {
		t.Fatal(err)
	}
	body := readBody(t, res)
	if !strings.Contains(body, `"forge":"github"`) || !strings.Contains(body, `"api_url":"https://api.github.com"`) {
		t.Fatalf("config = %s", body)
	}
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "connect-src 'self' https://github.com https://api.github.com;") {
		t.Fatalf("csp = %s", csp)
	}
}
