package main

import (
	"bufio"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
)

// composeTemplate is the repository's docker-compose.yml (a test keeps the
// two the same). init pins its image to this release.
//
//go:embed compose.yml
var composeTemplate string

type initOptions struct {
	dir        string            // where .env (and docker-compose.yml) go
	compose    bool              // also write docker-compose.yml, with its own Postgres
	force      bool              // replace an existing .env
	version    string            // this release, to pin the compose image to
	command    string            // how the user runs Pullabel, for the closing hint
	answers    map[string]string // given as flags, by flag name: these aren't asked
	noInput    bool              // ask nothing: defaults or flags, or stop naming what's missing
	tokenLogin bool              // allow token sign-in even with an app
}

// initValueFlags are init's questions, by the flag that answers each.
var initValueFlags = []string{"forge", "forge-url", "public-url", "client-id", "allowed-groups", "admins", "caddy"}

// parseInitArgs reads init's options: --flag value or --flag=value for each
// question, and the switches --compose, --force, --no-input, --token-login.
func parseInitArgs(args []string) (initOptions, error) {
	o := initOptions{answers: map[string]string{}}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "--compose":
			o.compose = true
			continue
		case "--force":
			o.force = true
			continue
		case "--no-input":
			o.noInput = true
			continue
		case "--token-login":
			o.tokenLogin = true
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(a, "--"), "=")
		if !strings.HasPrefix(a, "--") || !slices.Contains(initValueFlags, name) {
			return o, fmt.Errorf("init: unknown option %q", a)
		}
		if !hasValue {
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
				return o, fmt.Errorf("init: --%s needs a value", name)
			}
			i++
			value = args[i]
		}
		o.answers[name] = strings.TrimSpace(value)
	}
	return o, nil
}

var forges = []struct {
	name, title, url, urlQuestion string
}{
	{"gitlab", "GitLab", "https://gitlab.com", "Your GitLab"},
	{"github", "GitHub", "", "Your GitHub Enterprise Server (empty for github.com)"},
	{"gitea", "Gitea", "https://gitea.com", "Your Gitea"},
	{"forgejo", "Forgejo", "https://codeberg.org", "Your Forgejo"},
}

// runInit asks a few questions and writes a .env that Pullabel (or, with
// compose, docker compose) reads.
func runInit(in io.Reader, out io.Writer, o initOptions) error {
	envPath := filepath.Join(o.dir, ".env")
	if _, err := os.Stat(envPath); err == nil && !o.force {
		return fmt.Errorf("%s already exists; run init --force to replace it", envPath)
	}
	q := &asker{in: bufio.NewScanner(in), out: out, given: o.answers, noInput: o.noInput}
	env := map[string]string{}

	fmt.Fprintln(out, "Pullabel Annotate setup. Press Enter to take the answer in [brackets].")
	fmt.Fprintln(out)
	var choices []string
	for i, f := range forges {
		choices = append(choices, fmt.Sprintf("%d %s", i+1, f.name))
	}
	fi := -1
	if err := q.ask("forge", "Forge ("+strings.Join(choices, ", ")+")", "gitlab", func(a string) error {
		for i, f := range forges {
			if strings.EqualFold(a, f.name) || a == strconv.Itoa(i+1) {
				fi = i
				return nil
			}
		}
		return errors.New("pick gitlab, github, gitea or forgejo")
	}); err != nil {
		return err
	}
	f := forges[fi]
	env["FORGE"] = f.name

	forgeURL, err := q.answer("forge-url", f.urlQuestion, f.url, func(a string) error {
		if a == "" && f.name == "github" {
			return nil
		}
		return checkHTTPURL(a)
	})
	if err != nil {
		return err
	}
	forgeURL = strings.TrimRight(forgeURL, "/")
	env["FORGE_URL"] = forgeURL
	if forgeURL == "" {
		forgeURL = "https://github.com"
	}

	publicQuestion, publicDefault := "Where people will open Pullabel (empty to run it for yourself, on this machine only)", ""
	if o.compose {
		publicQuestion, publicDefault = "Where people will open Pullabel", "http://localhost:8080"
	}
	publicURL, err := q.answer("public-url", publicQuestion, publicDefault, func(a string) error {
		if a == "" {
			return nil
		}
		if err := checkHTTPURL(a); err != nil {
			return err
		}
		if u, _ := url.Parse(a); strings.Trim(u.Path, "/") != "" {
			return errors.New("give it without a path, like https://pullabel.example.com")
		}
		return nil
	})
	if err != nil {
		return err
	}
	publicURL = strings.TrimRight(publicURL, "/")
	env["PUBLIC_URL"] = publicURL
	local := publicURL == ""
	shown := publicURL
	if local {
		shown = "http://localhost:8080"
	}

	if f.name == "forgejo" {
		fmt.Fprintln(out, "\nForgejo can't limit what an app's sign-in may do, so people sign in with")
		fmt.Fprintf(out, "personal access tokens that only read (%s/user/settings/applications).\n", forgeURL)
		env["ALLOW_TOKEN_LOGIN"] = "true"
	} else {
		fmt.Fprintln(out)
		switch f.name {
		case "gitlab":
			fmt.Fprintf(out, "Create an OAuth application at %s/-/user_settings/applications:\n", forgeURL)
			fmt.Fprintf(out, "  redirect URI %s/callback, Confidential unchecked, scope read_api.\n", shown)
		case "github":
			fmt.Fprintf(out, "Create a GitHub App at %s/settings/apps/new:\n", forgeURL)
			fmt.Fprintln(out, "  tick Enable Device Flow, untick the webhook's Active, and give read-only")
			fmt.Fprintln(out, "  Contents, Pull requests and (organization) Members. No client secret needed.")
		case "gitea":
			fmt.Fprintf(out, "Create an OAuth2 application at %s/user/settings/applications:\n", forgeURL)
			fmt.Fprintf(out, "  redirect URI %s/callback, Confidential client unchecked.\n", shown)
		}
		fmt.Fprintln(out, "Or leave the client ID empty to sign in with read-only personal access tokens.")
		id, err := q.answer("client-id", "Client ID", "", nil)
		if err != nil {
			return err
		}
		env["FORGE_CLIENT_ID"] = id
		if id == "" {
			env["ALLOW_TOKEN_LOGIN"] = "true"
		}
	}

	groupsHint := "org or org/team"
	if f.name == "gitlab" {
		groupsHint = "group paths"
	}
	fmt.Fprintln(out)
	groupsQuestion := fmt.Sprintf("Who is allowed to sign in: comma-separated %s, or * for anyone on the forge", groupsHint)
	if local {
		groupsQuestion += " (empty: anyone, since only this machine can reach it)"
	}
	groups, err := q.answer("allowed-groups", groupsQuestion, "", func(a string) error {
		if a == "" && !local {
			return errors.New("name at least one, or * for anyone")
		}
		return nil
	})
	if err != nil {
		return err
	}
	env["ALLOWED_GROUPS"] = groups

	admins, err := q.answer("admins", "Admins, who see and manage every dataset: comma-separated usernames, or id:<user ID>", "", nil)
	if err != nil {
		return err
	}
	env["ADMINS"] = admins

	if o.compose && offersCaddy(publicURL) {
		host, _ := url.Parse(publicURL)
		fmt.Fprintf(out, "\nCaddy can run in front of Pullabel and get an HTTPS certificate for %s\n", host.Hostname())
		fmt.Fprintln(out, "from Let's Encrypt. That needs the name to point at this machine, and ports")
		fmt.Fprintln(out, "80 and 443 open to the internet. Say no if you have your own proxy.")
		yes, err := q.answer("caddy", "Run Caddy for HTTPS (y/n)", "y", func(a string) error {
			if a = strings.ToLower(a); a != "y" && a != "yes" && a != "n" && a != "no" {
				return errors.New("y or n")
			}
			return nil
		})
		if err != nil {
			return err
		}
		if strings.HasPrefix(strings.ToLower(yes), "y") {
			// The https profile starts Caddy; Pullabel's own plain HTTP
			// stays on this host, behind it.
			env["COMPOSE_PROFILES"] = "https"
			env["PULLABEL_PORT"] = "127.0.0.1:8080"
		}
	}

	if o.compose {
		// The compose file publishes to this machine only (127.0.0.1:8080).
		// Another local port stays local; plain HTTP opened from elsewhere
		// has to face the network, on the port people open.
		if u, _ := url.Parse(publicURL); u != nil && u.Scheme == "http" {
			port := u.Port()
			switch {
			case u.Hostname() == "localhost" && port != "" && port != "8080":
				env["PULLABEL_PORT"] = "127.0.0.1:" + port
			case u.Hostname() != "localhost" && port == "":
				env["PULLABEL_PORT"] = "80"
			case u.Hostname() != "localhost":
				env["PULLABEL_PORT"] = port
			}
		}
		b := make([]byte, 24)
		rand.Read(b)
		env["POSTGRES_PASSWORD"] = hex.EncodeToString(b)
	}

	if o.tokenLogin {
		env["ALLOW_TOKEN_LOGIN"] = "true"
	}
	if len(q.missing) > 0 {
		return fmt.Errorf("without input, init needs these too:\n  %s", strings.Join(q.missing, "\n  "))
	}

	// The same checks the server makes when it starts.
	check := map[string]string{"HOME": os.TempDir()}
	for k, v := range env {
		check[k] = v
	}
	if _, err := config.Load(func(k string) string { return check[k] }); err != nil {
		return fmt.Errorf("these settings won't start Pullabel: %w", err)
	}

	if err := os.WriteFile(envPath, []byte(envFile(env)), 0o600); err != nil {
		return err
	}
	fmt.Fprintf(out, "\nWrote %s.\n", envPath)
	if o.compose {
		compose := composeTemplate
		if o.version != "" && o.version != "dev" {
			compose = strings.Replace(compose, "pullabel-annotate:latest}", "pullabel-annotate:"+o.version+"}", 1)
		}
		path := filepath.Join(o.dir, "docker-compose.yml")
		if err := os.WriteFile(path, []byte(compose), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(out, "Wrote %s.\n\nThen run: docker compose up -d\nand open %s\n", path, shown)
		return nil
	}
	fmt.Fprintf(out, "\nThen run: %s\nin this directory, and open %s\n", o.command, shown)
	return nil
}

var envOrder = []string{"FORGE", "FORGE_URL", "FORGE_CLIENT_ID", "ALLOW_TOKEN_LOGIN", "PUBLIC_URL", "ALLOWED_GROUPS", "ADMINS", "POSTGRES_PASSWORD", "PULLABEL_PORT", "COMPOSE_PROFILES"}

// offersCaddy reports whether init can put Caddy in front of the compose
// setup: an https address on the default port, with a name Let's Encrypt
// can issue a certificate for.
func offersCaddy(publicURL string) bool {
	u, err := url.Parse(publicURL)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Port() != "" {
		return false
	}
	switch h := strings.ToLower(u.Hostname()); {
	case h == "localhost", strings.HasSuffix(h, ".localhost"), net.ParseIP(h) != nil:
		return false
	}
	return true
}

func envFile(env map[string]string) string {
	var b strings.Builder
	b.WriteString("# Written by pullabel-annotate init. Every setting is described in docs/configuration.md.\n")
	for _, k := range envOrder {
		if v := env[k]; v != "" {
			fmt.Fprintf(&b, "%s=%s\n", k, v)
		}
	}
	return b.String()
}

func checkHTTPURL(a string) error {
	u, err := url.Parse(a)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("give a full address, like https://example.com")
	}
	return nil
}

type asker struct {
	in      *bufio.Scanner
	out     io.Writer
	given   map[string]string // answers given as flags, by flag name
	noInput bool
	missing []string // under noInput, flags a question needed and didn't get
}

// answer asks until valid accepts the answer (or the default, for an empty
// answer). A flag answers without asking; under noInput the default does,
// and a question it can't answer is noted as a missing flag.
func (q *asker) answer(flag, question, def string, valid func(string) error) (string, error) {
	if a, ok := q.given[flag]; ok {
		fmt.Fprintf(q.out, "%s: %s\n", question, a)
		if valid != nil {
			if err := valid(a); err != nil {
				return "", fmt.Errorf("--%s %q: %v", flag, a, err)
			}
		}
		return a, nil
	}
	if q.noInput {
		if valid != nil && valid(def) != nil {
			q.missing = append(q.missing, fmt.Sprintf("--%s (%s)", flag, question))
		}
		return def, nil
	}
	for {
		if def != "" {
			fmt.Fprintf(q.out, "%s [%s]: ", question, def)
		} else {
			fmt.Fprintf(q.out, "%s: ", question)
		}
		if !q.in.Scan() {
			fmt.Fprintln(q.out)
			if err := q.in.Err(); err != nil {
				return "", err
			}
			return "", errors.New("setup stopped before it was finished")
		}
		a := strings.TrimSpace(q.in.Text())
		if a == "" {
			a = def
		}
		if valid == nil {
			return a, nil
		}
		err := valid(a)
		if err == nil {
			return a, nil
		}
		fmt.Fprintf(q.out, "  %v\n", err)
	}
}

func (q *asker) ask(flag, question, def string, valid func(string) error) error {
	_, err := q.answer(flag, question, def, valid)
	return err
}

// initDir is where init writes: the working directory.
func initDir() string {
	if d, err := os.Getwd(); err == nil {
		return d
	}
	return "."
}
