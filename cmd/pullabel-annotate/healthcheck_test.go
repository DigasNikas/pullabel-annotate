package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthURL(t *testing.T) {
	for _, tc := range []struct {
		env  map[string]string
		want string
	}{
		{nil, "http://127.0.0.1:8080/healthz"},
		{map[string]string{"LISTEN_ADDR": ":9000"}, "http://127.0.0.1:9000/healthz"},
		{map[string]string{"LISTEN_ADDR": "0.0.0.0:9000"}, "http://127.0.0.1:9000/healthz"},
		{map[string]string{"LISTEN_ADDR": "[::]:9000"}, "http://127.0.0.1:9000/healthz"},
		{map[string]string{"LISTEN_ADDR": "10.0.0.5:9000"}, "http://10.0.0.5:9000/healthz"},
		{map[string]string{"TLS_CERT_FILE": "/c.pem"}, "https://127.0.0.1:8080/healthz"},
	} {
		got, err := healthURL(func(k string) string { return tc.env[k] })
		if err != nil || got != tc.want {
			t.Errorf("env %v: got %q, %v; want %q", tc.env, got, err, tc.want)
		}
	}
	if _, err := healthURL(func(k string) string { return map[string]string{"LISTEN_ADDR": "nope"}[k] }); err == nil {
		t.Error("a LISTEN_ADDR without a port must fail")
	}
}

func TestHealthcheck(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ok.Close()
	if err := runHealthcheck(envFor(ok.URL)); err != nil {
		t.Errorf("healthy server: %v", err)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer bad.Close()
	if err := runHealthcheck(envFor(bad.URL)); err == nil || !strings.Contains(err.Error(), "503") {
		t.Errorf("unhealthy server: got %v, want a 503 error", err)
	}

	tls := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer tls.Close()
	env := envFor(tls.URL)
	if err := runHealthcheck(func(k string) string {
		if k == "TLS_CERT_FILE" {
			return "/c.pem"
		}
		return env(k)
	}); err != nil {
		t.Errorf("HTTPS server with a certificate for another name: %v", err)
	}

	closed := envFor(bad.URL)
	bad.Close()
	if err := runHealthcheck(closed); err == nil {
		t.Error("nothing listening: want an error")
	}
}

// envFor points LISTEN_ADDR at a test server's port on 127.0.0.1.
func envFor(url string) func(string) string {
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(strings.TrimPrefix(url, "https://"), "http://"))
	return func(k string) string {
		if k == "LISTEN_ADDR" {
			return ":" + port
		}
		return ""
	}
}
