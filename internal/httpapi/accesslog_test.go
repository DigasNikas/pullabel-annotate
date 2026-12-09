package httpapi

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccessLog(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	h := AccessLog(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte("hello"))
	}))
	for _, target := range []string{"/callback?code=secret&state=s", "/missing", "/healthz", "/readyz"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", target, nil))
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("logged %d lines, want 2 (health checks aren't logged): %s", len(lines), buf.String())
	}
	if strings.Contains(buf.String(), "secret") {
		t.Errorf("query string logged: %s", lines[0])
	}
	var first, second map[string]any
	json.Unmarshal([]byte(lines[0]), &first)
	json.Unmarshal([]byte(lines[1]), &second)
	if first["msg"] != "request" || first["method"] != "GET" || first["path"] != "/callback" || first["status"] != float64(200) || first["bytes"] != float64(5) {
		t.Errorf("first = %v", first)
	}
	if _, ok := first["duration_ms"]; !ok {
		t.Errorf("no duration: %v", first)
	}
	if second["status"] != float64(404) {
		t.Errorf("second = %v", second)
	}
}
