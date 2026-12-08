package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

func githubServer(t *testing.T, forgeURL string) *httptest.Server {
	t.Helper()
	st, err := store.Open(context.Background(), "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := config.Config{
		Forge: "github", ForgeURL: forgeURL, ForgeAPIURL: forgeURL + "/api/v3",
		ForgeClientID: "Iv1.app", ForgeClientSecret: "shh", PublicURL: origin, AllowAll: true,
	}
	ts := httptest.NewServer(NewServer(cfg, st, tokenIdP{}, nil))
	t.Cleanup(ts.Close)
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

func TestForgeTokenExchange(t *testing.T) {
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		switch {
		case r.Form.Get("code") == "good" && r.Form.Get("redirect_uri") == origin+"/callback":
			fmt.Fprint(w, `{"access_token":"ghu_a","refresh_token":"ghr_r","expires_in":28800}`)
		case r.Form.Get("refresh_token") == "ghr_r":
			fmt.Fprint(w, `{"access_token":"ghu_b","refresh_token":"ghr_s","expires_in":28800}`)
		default:
			fmt.Fprint(w, `{"error":"bad_verification_code"}`)
		}
	}))
	defer gh.Close()
	ts := githubServer(t, gh.URL)

	code, body, h := post(t, ts.URL+"/api/forge/token", `{"code":"good","code_verifier":"v"}`)
	if code != 200 || !strings.Contains(body, `"access_token":"ghu_a"`) || !strings.Contains(body, `"refresh_token":"ghr_r"`) {
		t.Fatalf("exchange: %d %s", code, body)
	}
	if h.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", h.Get("Cache-Control"))
	}
	if code, body, _ := post(t, ts.URL+"/api/forge/refresh", `{"refresh_token":"ghr_r"}`); code != 200 || !strings.Contains(body, "ghu_b") {
		t.Fatalf("refresh: %d %s", code, body)
	}
	if code, body, _ := post(t, ts.URL+"/api/forge/token", `{"code":"stale","code_verifier":"v"}`); code != 400 || !strings.Contains(body, "sign_in_refused") {
		t.Fatalf("refused: %d %s", code, body)
	}
	if code, _, _ := post(t, ts.URL+"/api/forge/token", `{"code":"good","code_verifier":"v","redirect_uri":"https://evil.example"}`); code != 400 {
		t.Fatalf("a redirect address from the request must be rejected: %d", code)
	}
}

// GitLab signs in from the browser alone; the exchange doesn't exist there.
func TestForgeTokenExchangeOnlyOnGitHub(t *testing.T) {
	ts, _, _ := newTestServer(t)
	if code, _, _ := post(t, ts.URL+"/api/forge/token", `{"code":"good","code_verifier":"v"}`); code != 404 {
		t.Fatalf("status %d", code)
	}
}
