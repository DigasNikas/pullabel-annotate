package httpapi

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// The forge token reaches the server at sign-in, and goes no further: not
// into the database, not into any log, not into the response or the cookie.
func TestSignInKeepsNoForgeToken(t *testing.T) {
	const accepted = "SENTINEL-accepted-0f9e8d7c"
	const refused = "SENTINEL-refused-1a2b3c4d"

	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	prev := slog.Default()
	slog.SetDefault(logger)
	t.Cleanup(func() { slog.SetDefault(prev) })

	dir := t.TempDir()
	st, err := store.Open(context.Background(), "sqlite://"+filepath.Join(dir, "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Forge: "gitlab", ForgeURL: "https://gitlab.example.com", ForgeClientID: "c", PublicURL: origin, AllowAll: true}
	idp := tokenIdP{accepted: forge.Identity{ID: 7, Username: "alice"}}
	ts := httptest.NewServer(AccessLog(logger, NewServer(cfg, st, idp, nil)))
	defer ts.Close()

	var seen bytes.Buffer
	for token, want := range map[string]int{accepted: 200, refused: 401} {
		c := &client{t: t, base: ts.URL, http: ts.Client()}
		res := c.do("POST", "/api/session", map[string]string{"access_token": token})
		if res.StatusCode != want {
			t.Fatalf("sign-in with %s: %d, want %d", token, res.StatusCode, want)
		}
		seen.WriteString(readBody(t, res))
		for _, h := range res.Header.Values("Set-Cookie") {
			seen.WriteString(h)
		}
	}
	if code := (&client{t: t, base: ts.URL, http: &http.Client{}}).json("GET", "/api/config", nil, nil); code != 200 {
		t.Fatalf("config %d", code)
	}
	st.Close()

	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		seen.Write(b)
	}
	seen.Write(logs.Bytes())
	if logs.Len() == 0 {
		t.Fatal("no log lines captured: the check would prove nothing")
	}
	for _, token := range []string{accepted, refused} {
		if bytes.Contains(seen.Bytes(), []byte(token)) {
			t.Errorf("%s turned up in the database, a log, a response or a cookie", token)
		}
	}
}
