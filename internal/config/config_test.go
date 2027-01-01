package config

import (
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func validEnv() map[string]string {
	return map[string]string{"DATABASE_URL": "sqlite::memory:", "PUBLIC_URL": "https://pullabel.example.com"}
}

func TestLoadValid(t *testing.T) {
	c, err := Load(env(validEnv()))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		PublicURL: "https://pullabel.example.com", DatabaseURL: "sqlite::memory:", ListenAddr: ":8080",
		SessionTTL: 12 * time.Hour, LogFormat: "text",
	}
	if c != want {
		t.Errorf("got  %+v\nwant %+v", c, want)
	}
}

func TestLoadRejectsABadPublicURL(t *testing.T) {
	for _, bad := range []string{"pullabel.example.com", "ftp://pullabel.example.com", "https://", "https://x.example.com/path"} {
		e := validEnv()
		e["PUBLIC_URL"] = bad
		if _, err := Load(env(e)); err == nil || !strings.Contains(err.Error(), "PUBLIC_URL") {
			t.Errorf("PUBLIC_URL=%s: err = %v, want one naming it", bad, err)
		}
	}
}

func TestLoadNormalizesPublicURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://Pullabel.Example.com:443/": "https://pullabel.example.com",
		"HTTP://localhost:80":               "http://localhost",
		"http://localhost:8080":             "http://localhost:8080",
	} {
		e := validEnv()
		e["PUBLIC_URL"] = in
		c, err := Load(env(e))
		if err != nil || c.PublicURL != want {
			t.Errorf("PUBLIC_URL %q → %q (%v), want %q", in, c.PublicURL, err, want)
		}
	}
}

func TestSecureCookies(t *testing.T) {
	e := validEnv()
	c, _ := Load(env(e))
	if !c.SecureCookies() {
		t.Error("https PUBLIC_URL should give secure cookies")
	}
	e["PUBLIC_URL"] = "http://localhost:8080"
	c, _ = Load(env(e))
	if c.SecureCookies() {
		t.Error("http PUBLIC_URL should not give secure cookies")
	}
}

// With no PUBLIC_URL, Pullabel runs for one person on their own machine: it
// listens on localhost only and keeps its data in SQLite in their home
// directory. Nothing has to be set.
func TestLoadLocal(t *testing.T) {
	e := map[string]string{"HOME": "/home/uma"}
	c, err := Load(env(e))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Local || c.PublicURL != "http://localhost:8080" || c.ListenAddr != "127.0.0.1:8080" {
		t.Errorf("local: %+v", c)
	}
	if c.DataDir != "/home/uma/.pullabel" || c.DatabaseURL != "sqlite:///home/uma/.pullabel/pullabel.db" {
		t.Errorf("data: %q %q", c.DataDir, c.DatabaseURL)
	}

	e["LISTEN_ADDR"], e["PULLABEL_DATA"] = ":9000", "/data"
	if c, err = Load(env(e)); err != nil {
		t.Fatal(err)
	}
	if c.PublicURL != "http://localhost:9000" || c.ListenAddr != ":9000" || c.DataDir != "/data" || c.DatabaseURL != "sqlite:///data/pullabel.db" {
		t.Errorf("local on :9000: %+v", c)
	}
	e["LISTEN_ADDR"] = "9000"
	if _, err := Load(env(e)); err == nil || !strings.Contains(err.Error(), "LISTEN_ADDR") {
		t.Errorf("LISTEN_ADDR=9000: err = %v", err)
	}
}

// A shared server (one with a PUBLIC_URL) defaults to SQLite too, when no
// DATABASE_URL is given.
func TestLoadSharedDefaults(t *testing.T) {
	e := validEnv()
	delete(e, "DATABASE_URL")
	e["PULLABEL_DATA"] = "/data"
	c, err := Load(env(e))
	if err != nil {
		t.Fatal(err)
	}
	if c.Local || c.ListenAddr != ":8080" || c.DatabaseURL != "sqlite:///data/pullabel.db" {
		t.Errorf("shared: %+v", c)
	}

	delete(e, "PULLABEL_DATA")
	if _, err := Load(env(e)); err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Errorf("no data directory: %v", err)
	}
}

func TestLoadTLS(t *testing.T) {
	e := validEnv()
	e["TLS_CERT_FILE"] = "/etc/pullabel/cert.pem"
	e["TLS_KEY_FILE"] = "/etc/pullabel/key.pem"
	c, err := Load(env(e))
	if err != nil {
		t.Fatal(err)
	}
	if c.TLSCertFile != "/etc/pullabel/cert.pem" || c.TLSKeyFile != "/etc/pullabel/key.pem" {
		t.Errorf("TLS files = %q, %q", c.TLSCertFile, c.TLSKeyFile)
	}

	cases := []struct {
		name string
		set  map[string]string
		want string
	}{
		{"cert without key", map[string]string{"TLS_CERT_FILE": "/c.pem"}, "TLS_CERT_FILE and TLS_KEY_FILE"},
		{"key without cert", map[string]string{"TLS_KEY_FILE": "/k.pem"}, "TLS_CERT_FILE and TLS_KEY_FILE"},
		{"http public URL", map[string]string{"TLS_CERT_FILE": "/c.pem", "TLS_KEY_FILE": "/k.pem", "PUBLIC_URL": "http://pullabel.example.com"}, "https://"},
		{"local mode", map[string]string{"TLS_CERT_FILE": "/c.pem", "TLS_KEY_FILE": "/k.pem", "PUBLIC_URL": ""}, "https://"},
	}
	for _, tc := range cases {
		e := validEnv()
		for k, v := range tc.set {
			e[k] = v
		}
		if _, err := Load(env(e)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want one mentioning %q", tc.name, err, tc.want)
		}
	}
}

func TestLoadSessionTTL(t *testing.T) {
	c, err := Load(env(validEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if c.SessionTTL != 12*time.Hour {
		t.Errorf("default SessionTTL = %v", c.SessionTTL)
	}
	e := validEnv()
	e["SESSION_TTL"] = "90m"
	if c, err := Load(env(e)); err != nil || c.SessionTTL != 90*time.Minute {
		t.Errorf("SESSION_TTL=90m: %v, %v", c.SessionTTL, err)
	}
	for _, bad := range []string{"soon", "12", "1m", "800h", "-1h"} {
		e := validEnv()
		e["SESSION_TTL"] = bad
		if _, err := Load(env(e)); err == nil || !strings.Contains(err.Error(), "SESSION_TTL") {
			t.Errorf("SESSION_TTL=%s: err = %v", bad, err)
		}
	}
}

func TestLoadLogFormat(t *testing.T) {
	c, err := Load(env(validEnv()))
	if err != nil || c.LogFormat != "text" {
		t.Fatalf("default LogFormat = %q, %v", c.LogFormat, err)
	}
	e := validEnv()
	e["LOG_FORMAT"] = "JSON"
	if c, err := Load(env(e)); err != nil || c.LogFormat != "json" {
		t.Errorf("LOG_FORMAT=JSON: %q, %v", c.LogFormat, err)
	}
	e["LOG_FORMAT"] = "xml"
	if _, err := Load(env(e)); err == nil || !strings.Contains(err.Error(), "LOG_FORMAT") {
		t.Errorf("LOG_FORMAT=xml: err = %v", err)
	}
}

// Plain HTTP is fine on this machine; anywhere else it sends sign-in tokens
// and session cookies unencrypted, which the server warns about at start.
func TestPlainHTTPAcrossTheNetwork(t *testing.T) {
	for url, want := range map[string]bool{
		"https://pullabel.example.com": false,
		"http://localhost:8080":        false,
		"http://127.0.0.1:8080":        false,
		"http://[::1]:8080":            false,
		"http://pullabel.lan:8080":     true,
		"http://10.0.0.5":              true,
	} {
		if got := (Config{PublicURL: url}).PlainHTTPAcrossNetwork(); got != want {
			t.Errorf("%s: %v, want %v", url, got, want)
		}
	}
}
