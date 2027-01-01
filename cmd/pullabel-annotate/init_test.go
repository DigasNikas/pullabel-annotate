package main

import (
	"maps"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
)

// initIn runs init in a directory of its own, where the person types lines. It
// returns what's printed and the settings in .env.
func initIn(t *testing.T, lines []string, args ...string) (string, map[string]string) {
	t.Helper()
	t.Chdir(t.TempDir())
	typed := ""
	for _, line := range lines {
		typed += line + "\n"
	}
	out, _, err := pullabel(typed, append([]string{"init"}, args...)...)
	if err != nil {
		t.Fatalf("init %v, typing %q: %v\n%s", args, lines, err, out)
	}
	return out, readEnv(t)
}

// readEnv reads every setting in .env, leaving out the random password.
func readEnv(t *testing.T) map[string]string {
	t.Helper()
	file, err := os.ReadFile(".env")
	must(t, err)
	getenv, err := config.WithEnvFile(".env", func(string) string { return "" })
	must(t, err)
	got := map[string]string{}
	for line := range strings.Lines(string(file)) {
		if k, _, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") && k != "POSTGRES_PASSWORD" {
			got[k] = getenv(k)
		}
	}
	return got
}

// On your own machine there's nothing to set. init says what comes next: an
// app, a forge, and starting Pullabel.
func TestInitOnThisMachine(t *testing.T) {
	out, got := initIn(t, []string{""})
	if len(got) != 0 {
		t.Errorf(".env = %v, want no settings", got)
	}
	if info, err := os.Stat(".env"); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf(".env: %v, %v", info, err)
	}
	if got := files(t, "."); len(got) != 1 {
		t.Errorf("files = %v, want only .env", got)
	}
	has(t, out, "pullabel-annotate forge app --kind ", "pullabel-annotate forge add ", "--client-id", ` --allowed-groups "*"`, "\n  pullabel-annotate\n", "http://localhost:8080")
	if strings.Contains(out, "docker") {
		t.Errorf("it's about Docker:\n%s", out)
	}
	if first, rest := strings.Index(out, "forge app"), strings.Index(out, "forge add"); first > rest {
		t.Errorf("adding the forge comes before making its app:\n%s", out)
	}
}

// Run through npx, the commands it shows are npx's.
func TestInitShowsTheCommandPeopleHave(t *testing.T) {
	t.Setenv("PULLABEL_COMMAND", "npx pullabel-annotate")
	out, _ := initIn(t, []string{"https://pullabel.acme.com"})
	has(t, out, "npx pullabel-annotate forge app", "npx pullabel-annotate forge add", "\n  npx pullabel-annotate\n", "https://pullabel.acme.com")
}

func TestInitCompose(t *testing.T) {
	version = "1.2.3"
	t.Cleanup(func() { version = "dev" })
	out, got := initIn(t, []string{"https://pullabel.acme.com/", "n"}, "--compose")
	if want := map[string]string{"PUBLIC_URL": "https://pullabel.acme.com"}; !maps.Equal(got, want) {
		t.Errorf(".env = %v, want %v", got, want)
	}
	compose, err := os.ReadFile("docker-compose.yml")
	must(t, err)
	// Commands that Pullabel suggests in the container are the ones to type here.
	has(t, string(compose), "ghcr.io/digasnikas/pullabel-annotate:1.2.3}", "PULLABEL_COMMAND: "+composeCommand+"\n")
	const run = "docker compose run --rm pullabel "
	has(t, out, run+"forge app", run+"forge add", "\n  docker compose up -d\n", "https://pullabel.acme.com")
}

// Postgres gets a password nobody can guess.
func TestInitComposePassword(t *testing.T) {
	passwords := map[string]bool{}
	for range 2 {
		initIn(t, nil, "--compose", "--no-input")
		env, err := os.ReadFile(".env")
		must(t, err)
		password := regexp.MustCompile(`(?m)^POSTGRES_PASSWORD=[0-9a-f]{48}$`).FindString(string(env))
		if password == "" || passwords[password] {
			t.Fatalf("no password, or the same one again, in .env:\n%s", env)
		}
		passwords[password] = true
	}
}

// The compose file publishes Pullabel to this machine only, unless people
// open it on plain HTTP from elsewhere.
func TestInitComposePort(t *testing.T) {
	for _, c := range []struct {
		publicURL, port string
		more            []string
	}{
		{"", "", nil}, // the default, http://localhost:8080
		{"http://localhost:8090", "127.0.0.1:8090", nil},
		{"http://localhost:8080", "", nil}, // the default, 127.0.0.1:8080
		{"http://pullabel.lan:8090", "8090", nil},
		{"http://pullabel.lan", "80", nil},
		{"https://pullabel.acme.com", "", []string{"n"}}, // own proxy, on this host
	} {
		_, got := initIn(t, append([]string{c.publicURL}, c.more...), "--compose")
		if got["PULLABEL_PORT"] != c.port {
			t.Errorf("%s: PULLABEL_PORT = %q, want %q", c.publicURL, got["PULLABEL_PORT"], c.port)
		}
		if want := c.publicURL; want == "" && got["PUBLIC_URL"] != "http://localhost:8080" {
			t.Errorf("PUBLIC_URL = %q, want http://localhost:8080", got["PUBLIC_URL"])
		}
	}
}

// With an https address, the compose setup can run Caddy in front of
// Pullabel and get a certificate from Let's Encrypt.
func TestInitComposeWithCaddy(t *testing.T) {
	out, got := initIn(t, []string{"https://pullabel.acme.com", ""}, "--compose")
	// Only Caddy faces the network; Pullabel's plain HTTP stays on this host.
	want := map[string]string{"PUBLIC_URL": "https://pullabel.acme.com", "COMPOSE_PROFILES": "https", "PULLABEL_PORT": "127.0.0.1:8080"}
	if !maps.Equal(got, want) {
		t.Errorf(".env = %v, want %v", got, want)
	}
	has(t, out, "Let's Encrypt", "pullabel.acme.com", "80 and 443")
	compose, _ := os.ReadFile("docker-compose.yml")
	has(t, string(compose), "caddy reverse-proxy")
}

func TestInitOffersCaddyOnlyWhereItWorks(t *testing.T) {
	for publicURL, args := range map[string][]string{
		"http://pullabel.acme.com":       {"--compose"},
		"https://pullabel.acme.com:8443": {"--compose"},
		"https://localhost":              {"--compose"},
		"https://10.0.0.5":               {"--compose"},
		"https://pullabel.acme.com":      nil,
	} {
		out, got := initIn(t, []string{publicURL}, args...)
		if strings.Contains(out, "Let's Encrypt") || got["COMPOSE_PROFILES"] != "" || got["PUBLIC_URL"] != publicURL {
			t.Errorf("%s %v: .env = %v, printed\n%s", publicURL, args, got, out)
		}
	}
}

// Flags answer the questions; with --no-input nothing is asked.
func TestInitWithFlagsOnly(t *testing.T) {
	_, typed := initIn(t, []string{"https://pullabel.acme.com", "n"}, "--compose")
	if want := map[string]string{"PUBLIC_URL": "https://pullabel.acme.com"}; !maps.Equal(typed, want) {
		t.Errorf("typed answers gave %v, want %v", typed, want)
	}
	if _, got := initIn(t, nil, "--no-input", "--compose", "--public-url=https://pullabel.acme.com", "--caddy", "no"); !maps.Equal(got, typed) {
		t.Errorf("flags gave %v, typed answers %v", got, typed)
	}
	if _, got := initIn(t, []string{"n"}, "--compose", "--public-url", "https://pullabel.acme.com"); !maps.Equal(got, typed) {
		t.Errorf("a flag and a typed answer gave %v, want %v", got, typed)
	}
	if _, got := initIn(t, nil, "--no-input"); len(got) != 0 {
		t.Errorf("defaults gave %v", got)
	}
}

// What people type is checked as the server will, and asked again.
func TestInitAsksAgain(t *testing.T) {
	out, got := initIn(t, []string{"pullabel.acme.com", "https://acme.com/pullabel", "https://pullabel.acme.com"})
	if got["PUBLIC_URL"] != "https://pullabel.acme.com" {
		t.Errorf(".env = %v", got)
	}
	has(t, out, "give a full address", "give it without a path")
}

func TestInitRefuses(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, c := range []struct {
		args []string
		msg  string
	}{
		{[]string{"--public-url", "ftp://x"}, "full address"},
		{[]string{"--compose", "--public-url=https://x.acme.com", "--caddy=maybe"}, "y or n"},
		{[]string{"--public-url"}, "--public-url needs a value"},
		{[]string{"--forge", "gitlab"}, `unknown option "--forge"`},
		{[]string{"--json"}, `unknown option "--json"`},
		{[]string{"compose"}, `unexpected "compose"`},
	} {
		fails(t, c.msg, append([]string{"init", "--no-input"}, c.args...)...)
	}
	if _, _, err := pullabel("", "init", "--compose"); err == nil {
		t.Error("init finished without answers")
	}
	if got := files(t, "."); len(got) != 0 {
		t.Errorf("files after = %v, want none", got)
	}
}

func TestInitKeepsAnExistingEnv(t *testing.T) {
	t.Chdir(t.TempDir())
	must(t, os.WriteFile(".env", []byte("PUBLIC_URL=https://old.acme.com\n"), 0o600))
	fails(t, "--force", "init", "--no-input")
	if got := readEnv(t); got["PUBLIC_URL"] != "https://old.acme.com" {
		t.Errorf(".env = %v, want it as it was", got)
	}
	does(t, "init", "--no-input", "--force", "--public-url=https://new.acme.com")
	if got := readEnv(t); got["PUBLIC_URL"] != "https://new.acme.com" {
		t.Errorf(".env after --force = %v", got)
	}
}

// Row-level security, which keeps forges apart, doesn't hold for a superuser.
// So Pullabel's role isn't the one Postgres starts with.
func TestComposeGivesPullabelAnOrdinaryRole(t *testing.T) {
	has(t, composeTemplate, "postgres://pullabel:", "CREATE ROLE pullabel LOGIN PASSWORD", "CREATE DATABASE pullabel OWNER pullabel")
	if strings.Contains(composeTemplate, "POSTGRES_USER") {
		t.Error("POSTGRES_USER makes that role a superuser")
	}
}

// The compose file init writes is the one in the repository's root.
func TestComposeTemplateMatchesRepository(t *testing.T) {
	root, err := os.ReadFile("../../docker-compose.yml")
	must(t, err)
	if string(root) != composeTemplate {
		t.Fatal("cmd/pullabel-annotate/compose.yml and docker-compose.yml differ: keep them the same")
	}
}
