package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnvFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(path, []byte(`# a comment
LOG_FORMAT=json

LISTEN_ADDR = :443
DATABASE_URL="postgres://u:p@db/p?a=b"
SESSION_TTL='8h'
export PUBLIC_URL=http://localhost:8080
EMPTY=
`), 0o600)
	getenv, err := WithEnvFile(path, func(k string) string {
		if k == "LOG_FORMAT" {
			return "text" // the real environment wins
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"LOG_FORMAT":   "text",
		"LISTEN_ADDR":  ":443",
		"DATABASE_URL": "postgres://u:p@db/p?a=b",
		"SESSION_TTL":  "8h",
		"PUBLIC_URL":   "http://localhost:8080",
		"EMPTY":        "",
		"MISSING":      "",
	} {
		if got := getenv(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

func TestEnvFileMissingIsFine(t *testing.T) {
	getenv, err := WithEnvFile(filepath.Join(t.TempDir(), ".env"), func(string) string { return "x" })
	if err != nil || getenv("A") != "x" {
		t.Fatalf("err=%v A=%q", err, getenv("A"))
	}
}

func TestEnvFileBadLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(path, []byte("LOG_FORMAT=json\nnot a setting\n"), 0o600)
	if _, err := WithEnvFile(path, os.Getenv); err == nil {
		t.Fatal("bad line accepted")
	}
}
