package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

func TestServesIndexForSPARoutes(t *testing.T) {
	st, _ := store.Open(context.Background(), "sqlite::memory:")
	defer st.Close()
	ui := fstest.MapFS{
		"index.html":    {Data: []byte("<!doctype html><title>Pullabel</title>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	ts := httptest.NewServer(NewServer(config.Config{ForgeURL: "https://gitlab.example.com", PublicURL: origin}, st, tokenIdP{}, ui))
	defer ts.Close()

	for _, p := range []string{"/", "/datasets/x", "/callback?code=1"} {
		res, _ := http.Get(ts.URL + p)
		if body := readBody(t, res); res.StatusCode != 200 || !strings.Contains(body, "<title>Pullabel</title>") {
			t.Errorf("%s: %d %q", p, res.StatusCode, body)
		}
	}
	res, _ := http.Get(ts.URL + "/api/nope")
	if body := readBody(t, res); res.StatusCode != 404 || !strings.Contains(body, `"not_found"`) {
		t.Errorf("/api/nope: %d %s", res.StatusCode, body)
	}
	res, _ = http.Get(ts.URL + "/assets/app.js")
	if body := readBody(t, res); res.StatusCode != 200 || body != "console.log(1)" || !strings.Contains(res.Header.Get("Content-Type"), "javascript") {
		t.Errorf("asset: %d %q %s", res.StatusCode, body, res.Header.Get("Content-Type"))
	}
	res, _ = http.Get(ts.URL + "/assets/missing.js")
	readBody(t, res)
	if res.StatusCode != 404 {
		t.Errorf("missing asset should 404, got %d", res.StatusCode)
	}
}
