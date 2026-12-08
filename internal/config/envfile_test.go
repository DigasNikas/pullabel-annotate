package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnvFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(path, []byte(`# a comment
FORGE=github

FORGE_URL = https://github.com
ADMINS="alice,bob"
ALLOWED_GROUPS='acme/eng'
export PUBLIC_URL=http://localhost:8080
EMPTY=
`), 0o600)
	getenv, err := WithEnvFile(path, func(k string) string {
		if k == "FORGE" {
			return "gitlab" // the real environment wins
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"FORGE":          "gitlab",
		"FORGE_URL":      "https://github.com",
		"ADMINS":         "alice,bob",
		"ALLOWED_GROUPS": "acme/eng",
		"PUBLIC_URL":     "http://localhost:8080",
		"EMPTY":          "",
		"MISSING":        "",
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
	os.WriteFile(path, []byte("FORGE=gitlab\nnot a setting\n"), 0o600)
	if _, err := WithEnvFile(path, os.Getenv); err == nil {
		t.Fatal("bad line accepted")
	}
}
