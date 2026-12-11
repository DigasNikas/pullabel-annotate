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
	err := runInit(strings.NewReader(strings.Join(lines, "\n")+"\n"), &out, initOptions{dir: dir, compose: compose, force: force, version: "1.2.3", command: "pullabel-annotate"})
	return out.String(), err
}

func readEnv(t *testing.T, path string) map[string]string {
	t.Helper()
	getenv, err := config.WithEnvFile(path, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, k := range []string{"FORGE", "FORGE_URL", "FORGE_CLIENT_ID", "ALLOW_TOKEN_LOGIN", "PUBLIC_URL", "ALLOWED_GROUPS", "ADMINS", "POSTGRES_PASSWORD", "PULLABEL_PORT", "COMPOSE_PROFILES"} {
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
	for _, s := range []string{"read_api", "Then run: pullabel-annotate", "http://localhost:8080"} {
		if !strings.Contains(out, s) {
			t.Errorf("output lacks %q:\n%s", s, out)
		}
	}
}

func TestInitComposeGitHub(t *testing.T) {
	dir := t.TempDir()
	// forge (by number), forge URL (github.com), public URL, client ID,
	// allowed groups (empty is refused on a shared instance, so asked again), admins
	// … and no to Caddy, keeping your own proxy
	out, err := answers(t, dir, true, false, "2", "", "https://pullabel.acme.com", "Iv23abc", "", "acme/eng, acme/ops", "", "n")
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

// The compose file publishes Pullabel to this machine only, unless people
// open it on plain HTTP from elsewhere.
func TestInitComposePort(t *testing.T) {
	for _, c := range []struct {
		publicURL, port string
		caddy           []string
	}{
		{"http://localhost:8090", "127.0.0.1:8090", nil},
		{"http://localhost:8080", "", nil}, // the default, 127.0.0.1:8080
		{"http://pullabel.lan:8090", "8090", nil},
		{"http://pullabel.lan", "80", nil},
		{"https://pullabel.acme.com", "", []string{"n"}}, // own proxy, on this host
	} {
		dir := t.TempDir()
		lines := append([]string{"", "", c.publicURL, "abc", "*", ""}, c.caddy...)
		if _, err := answers(t, dir, true, false, lines...); err != nil {
			t.Fatal(err)
		}
		if got := readEnv(t, filepath.Join(dir, ".env"))["PULLABEL_PORT"]; got != c.port {
			t.Errorf("%s: PULLABEL_PORT = %q, want %q", c.publicURL, got, c.port)
		}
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
		t.Fatal("cmd/pullabel-annotate/compose.yml and docker-compose.yml differ: keep them the same")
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

// With an https address, the compose setup can run Caddy in front of
// Pullabel and get a certificate from Let's Encrypt.
func TestInitComposeWithCaddy(t *testing.T) {
	dir := t.TempDir()
	// forge, forge URL, public URL, client ID, allowed groups, admins, Caddy (default yes)
	out, err := answers(t, dir, true, false, "", "", "https://pullabel.acme.com", "abc", "acme", "", "")
	if err != nil {
		t.Fatal(err)
	}
	got := readEnv(t, filepath.Join(dir, ".env"))
	if got["COMPOSE_PROFILES"] != "https" {
		t.Errorf("COMPOSE_PROFILES = %q, want https", got["COMPOSE_PROFILES"])
	}
	// Only Caddy faces the network; Pullabel's plain HTTP stays on this host.
	if got["PULLABEL_PORT"] != "127.0.0.1:8080" {
		t.Errorf("PULLABEL_PORT = %q, want 127.0.0.1:8080", got["PULLABEL_PORT"])
	}
	for _, s := range []string{"Let's Encrypt", "pullabel.acme.com", "80 and 443"} {
		if !strings.Contains(out, s) {
			t.Errorf("output lacks %q:\n%s", s, out)
		}
	}
	compose, _ := os.ReadFile(filepath.Join(dir, "docker-compose.yml"))
	if !strings.Contains(string(compose), "caddy reverse-proxy") {
		t.Errorf("compose file has no Caddy service:\n%s", compose)
	}
}

func TestInitComposeOffersCaddyOnlyForAPlainHTTPSAddress(t *testing.T) {
	for _, publicURL := range []string{"http://pullabel.acme.com", "https://pullabel.acme.com:8443", "https://localhost"} {
		dir := t.TempDir()
		// No Caddy question: the answers end at admins.
		out, err := answers(t, dir, true, false, "", "", publicURL, "abc", "acme", "")
		if err != nil {
			t.Fatalf("%s: %v", publicURL, err)
		}
		if strings.Contains(out, "Let's Encrypt") {
			t.Errorf("%s: offered Caddy:\n%s", publicURL, out)
		}
		if got := readEnv(t, filepath.Join(dir, ".env"))["COMPOSE_PROFILES"]; got != "" {
			t.Errorf("%s: COMPOSE_PROFILES = %q", publicURL, got)
		}
	}
}

func TestInitWithoutComposeNeverOffersCaddy(t *testing.T) {
	dir := t.TempDir()
	out, err := answers(t, dir, false, false, "", "", "https://pullabel.acme.com", "abc", "acme", "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Let's Encrypt") {
		t.Errorf("offered Caddy without --compose:\n%s", out)
	}
}

// flagged runs init with flags only, the way an agent does.
func flagged(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	o, err := parseInitArgs(args)
	if err != nil {
		return "", err
	}
	o.dir, o.version, o.command = dir, "1.2.3", "pullabel-annotate"
	var out bytes.Buffer
	err = runInit(strings.NewReader(""), &out, o)
	return out.String(), err
}

// Every question has a flag; with --no-input nothing is asked.
func TestInitWithFlagsOnly(t *testing.T) {
	typed := t.TempDir()
	if _, err := answers(t, typed, true, false, "2", "", "https://pullabel.acme.com", "Iv23abc", "acme/eng", "id:7", "n"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	out, err := flagged(t, dir, "--no-input", "--compose", "--forge", "github", "--public-url=https://pullabel.acme.com",
		"--client-id", "Iv23abc", "--allowed-groups", "acme/eng", "--admins", "id:7", "--caddy", "no")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got, want := readEnv(t, filepath.Join(dir, ".env")), readEnv(t, filepath.Join(typed, ".env"))
	delete(got, "POSTGRES_PASSWORD")
	delete(want, "POSTGRES_PASSWORD")
	if !equal(got, want) {
		t.Fatalf("flags gave %v, typed answers %v", got, want)
	}
	if !strings.Contains(out, "Enable Device Flow") {
		t.Errorf("the forge app instructions are still shown:\n%s", out)
	}
}

// --no-input names everything still missing at once, and writes nothing.
func TestInitNoInputNamesWhatsMissing(t *testing.T) {
	dir := t.TempDir()
	_, err := flagged(t, dir, "--no-input", "--public-url", "https://pullabel.acme.com")
	if err == nil || !strings.Contains(err.Error(), "--allowed-groups") {
		t.Fatalf("err = %v, want one naming --allowed-groups", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".env")); statErr == nil {
		t.Error(".env written despite missing answers")
	}
	// Local mode needs nothing at all.
	if _, err := flagged(t, t.TempDir(), "--no-input"); err != nil {
		t.Errorf("local setup with defaults: %v", err)
	}
}

// A bad flag fails at once with the question's own message.
func TestInitRefusesABadFlag(t *testing.T) {
	for _, c := range []struct {
		args []string
		msg  string
	}{
		{[]string{"--forge", "bitbucket"}, "pick gitlab, github, gitea or forgejo"},
		{[]string{"--public-url", "ftp://x"}, "full address"},
		{[]string{"--forge-url"}, "--forge-url needs a value"},
		{[]string{"--colour", "blue"}, "unknown option"},
	} {
		_, err := flagged(t, t.TempDir(), append([]string{"--no-input"}, c.args...)...)
		if err == nil || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("%v: err = %v, want %q", c.args, err, c.msg)
		}
	}
}

// Flags answer their questions; the rest are still asked.
func TestInitMixesFlagsAndQuestions(t *testing.T) {
	dir := t.TempDir()
	o, err := parseInitArgs([]string{"--forge", "gitea", "--forge-url", "https://gitea.acme.com"})
	if err != nil {
		t.Fatal(err)
	}
	o.dir, o.command = dir, "pullabel-annotate"
	var out bytes.Buffer
	// public URL, client ID, allowed groups, admins
	if err := runInit(strings.NewReader("\n\n\numa\n"), &out, o); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	got := readEnv(t, filepath.Join(dir, ".env"))
	if got["FORGE"] != "gitea" || got["FORGE_URL"] != "https://gitea.acme.com" || got["ADMINS"] != "uma" {
		t.Fatalf(".env = %v", got)
	}
}

// --token-login keeps token sign-in on beside an app.
func TestInitTokenLoginFlag(t *testing.T) {
	dir := t.TempDir()
	if _, err := flagged(t, dir, "--no-input", "--client-id", "abc", "--token-login"); err != nil {
		t.Fatal(err)
	}
	if got := readEnv(t, filepath.Join(dir, ".env")); got["ALLOW_TOKEN_LOGIN"] != "true" || got["FORGE_CLIENT_ID"] != "abc" {
		t.Fatalf(".env = %v", got)
	}
}
