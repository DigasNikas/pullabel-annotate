package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
)

// answers runs init with one line of input per question.
func answers(t *testing.T, dir string, compose, force bool, lines ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := runInit(strings.NewReader(strings.Join(lines, "\n")+"\n"), &out, initOptions{dir: dir, compose: compose, force: force, version: "1.2.3", command: "pullabel"})
	return out.String(), err
}

func readEnv(t *testing.T, path string) map[string]string {
	t.Helper()
	getenv, err := config.WithEnvFile(path, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, k := range []string{"FORGE", "FORGE_URL", "FORGE_CLIENT_ID", "ALLOW_TOKEN_LOGIN", "PUBLIC_URL", "ALLOWED_GROUPS", "ADMINS", "POSTGRES_PASSWORD", "PULLABEL_PORT"} {
		if v := getenv(k); v != "" {
			m[k] = v
		}
	}
	return m
}

func TestInitLocalGitLabWithTokens(t *testing.T) {
	dir := t.TempDir()
	// forge, forge URL, public URL, client ID, allowed groups, admins
	out, err := answers(t, dir, false, false, "", "", "", "", "", "uma")
	if err != nil {
		t.Fatal(err)
	}
	got := readEnv(t, filepath.Join(dir, ".env"))
	want := map[string]string{"FORGE": "gitlab", "FORGE_URL": "https://gitlab.com", "ALLOW_TOKEN_LOGIN": "true", "ADMINS": "uma"}
	if !equal(got, want) {
		t.Fatalf(".env = %v, want %v", got, want)
	}
	if info, _ := os.Stat(filepath.Join(dir, ".env")); info.Mode().Perm() != 0o600 {
		t.Errorf(".env mode = %v", info.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(dir, "docker-compose.yml")); err == nil {
		t.Error("compose file written without --compose")
	}
	for _, s := range []string{"read_api", "Then run: pullabel", "http://localhost:8080"} {
		if !strings.Contains(out, s) {
			t.Errorf("output lacks %q:\n%s", s, out)
		}
	}
}

func TestInitComposeGitHub(t *testing.T) {
	dir := t.TempDir()
	// forge (by number), forge URL (github.com), public URL, client ID,
	// allowed groups (empty is refused on a shared instance, so asked again), admins
	out, err := answers(t, dir, true, false, "2", "", "https://pullabel.acme.com", "Iv23abc", "", "acme/eng, acme/ops", "")
	if err != nil {
		t.Fatal(err)
	}
	got := readEnv(t, filepath.Join(dir, ".env"))
	pw := got["POSTGRES_PASSWORD"]
	delete(got, "POSTGRES_PASSWORD")
	want := map[string]string{"FORGE": "github", "FORGE_CLIENT_ID": "Iv23abc", "PUBLIC_URL": "https://pullabel.acme.com", "ALLOWED_GROUPS": "acme/eng, acme/ops"}
	if !equal(got, want) {
		t.Fatalf(".env = %v, want %v", got, want)
	}
	if !regexp.MustCompile(`^[0-9a-f]{48}$`).MatchString(pw) {
		t.Errorf("POSTGRES_PASSWORD = %q", pw)
	}
	compose, err := os.ReadFile(filepath.Join(dir, "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(compose), "ghcr.io/digasnikas/pullabel-annotate:1.2.3}") {
		t.Errorf("compose file not pinned to this version:\n%s", compose)
	}
	for _, s := range []string{"Enable Device Flow", "Then run: docker compose up -d", "allowed to sign in"} {
		if !strings.Contains(out, s) {
			t.Errorf("output lacks %q:\n%s", s, out)
		}
	}
}

// On this machine with another port, the compose file publishes that port.
func TestInitComposeOnAnotherLocalPort(t *testing.T) {
	dir := t.TempDir()
	if _, err := answers(t, dir, true, false, "", "", "http://localhost:8090", "", "*", ""); err != nil {
		t.Fatal(err)
	}
	if got := readEnv(t, filepath.Join(dir, ".env"))["PULLABEL_PORT"]; got != "8090" {
		t.Fatalf("PULLABEL_PORT = %q", got)
	}
}

func TestInitForgejoNeedsNoApp(t *testing.T) {
	dir := t.TempDir()
	// forge, forge URL (Codeberg), public URL, allowed groups, admins: no client ID question
	if _, err := answers(t, dir, false, false, "forgejo", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"FORGE": "forgejo", "FORGE_URL": "https://codeberg.org", "ALLOW_TOKEN_LOGIN": "true"}
	if got := readEnv(t, filepath.Join(dir, ".env")); !equal(got, want) {
		t.Fatalf(".env = %v, want %v", got, want)
	}
}

func TestInitKeepsAnExistingEnv(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".env"), []byte("FORGE=github\n"), 0o600)
	if _, err := answers(t, dir, false, false, "", "", "", "", "", ""); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("want a refusal naming --force, got %v", err)
	}
	if _, err := answers(t, dir, false, true, "", "", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if readEnv(t, filepath.Join(dir, ".env"))["FORGE"] != "gitlab" {
		t.Fatal("--force didn't replace .env")
	}
}

func TestInitAsksAgainForABadAnswer(t *testing.T) {
	dir := t.TempDir()
	out, err := answers(t, dir, false, false, "bitbucket", "gitea", "gitea.example.com", "https://gitea.example.com", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := readEnv(t, filepath.Join(dir, ".env")); got["FORGE"] != "gitea" || got["FORGE_URL"] != "https://gitea.example.com" {
		t.Fatalf(".env = %v", got)
	}
	if !strings.Contains(out, "user/settings/applications") {
		t.Errorf("output lacks Gitea's app page:\n%s", out)
	}
}

func TestInitStopsAtEndOfInput(t *testing.T) {
	if _, err := answers(t, t.TempDir(), true, false, "github", ""); err == nil {
		t.Fatal("init finished without answers")
	}
}

// The compose file init writes is the one in the repository's root.
func TestComposeTemplateMatchesRepository(t *testing.T) {
	root, err := os.ReadFile("../../docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	if string(root) != composeTemplate {
		t.Fatal("cmd/pullabel/compose.yml and docker-compose.yml differ: keep them the same")
	}
}

func equal(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
