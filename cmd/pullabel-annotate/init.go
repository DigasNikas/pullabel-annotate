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
	"strings"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
)

// composeTemplate is the repository's docker-compose.yml (a test keeps the
// two the same). init pins its image to this release.
//
//go:embed compose.yml
var composeTemplate string

// composeCommand is how Pullabel's commands are run where Docker Compose runs
// the server. The Compose file says so to Pullabel, for the ones it suggests.
const composeCommand = "docker compose run --rm pullabel"

// runInit asks where people will open Pullabel and writes a .env here that it,
// or with --compose Docker Compose, reads. The forge people sign in with comes
// after that, so init ends by showing the commands for it.
func runInit(in io.Reader, out io.Writer, args []string) error {
	opts, words, err := parseArgs(args, []string{"public-url", "caddy"}, []string{"compose", "force", "no-input"})
	if err == nil && len(words) > 0 {
		err = fmt.Errorf("unexpected %q", words[0])
	}
	if err != nil {
		return fmt.Errorf("init: %w", err)
	}
	compose := opts["compose"] == "true"
	if _, err := os.Stat(".env"); err == nil && opts["force"] != "true" {
		return errors.New("there's a .env here already; run init --force to replace it")
	}
	q := &asker{in: bufio.NewScanner(in), out: out, given: opts, noInput: opts["no-input"] == "true"}
	env := map[string]string{}

	fmt.Fprint(out, "Pullabel Annotate setup. Press Enter to take the answer in [brackets].\n\n")
	question, def := "Where people will open Pullabel (empty to run it for yourself, on this machine only)", ""
	if compose {
		question, def = "Where people will open Pullabel", "http://localhost:8080"
	}
	publicURL, err := q.answer("public-url", question, def, checkPublicURL)
	if err != nil {
		return err
	}
	publicURL = strings.TrimRight(publicURL, "/")
	env["PUBLIC_URL"] = publicURL

	if compose {
		if err := composeSettings(q, env, publicURL); err != nil {
			return err
		}
	}

	// The same checks the server makes when it starts.
	cfg, err := config.Load(func(k string) string {
		if k == "HOME" {
			return os.TempDir()
		}
		return env[k]
	})
	if err != nil {
		return fmt.Errorf("these settings won't start Pullabel: %w", err)
	}
	if err := os.WriteFile(".env", []byte(envFile(env)), 0o600); err != nil {
		return err
	}
	fmt.Fprint(out, "\nWrote .env.\n")
	if compose {
		template := composeTemplate
		if version != "dev" {
			template = strings.Replace(template, "pullabel-annotate:latest}", "pullabel-annotate:"+version+"}", 1)
		}
		if err := os.WriteFile("docker-compose.yml", []byte(template), 0o644); err != nil {
			return err
		}
		fmt.Fprint(out, "Wrote docker-compose.yml.\n")
	}
	fmt.Fprint(out, nextSteps(compose, cfg))
	return nil
}

// composeSettings are the settings only Docker Compose reads: who Pullabel's
// port is open to, whether Caddy runs in front of it, and the password for its
// Postgres.
func composeSettings(q *asker, env map[string]string, publicURL string) error {
	u, err := url.Parse(publicURL)
	if err != nil {
		return err
	}
	if offersCaddy(u) {
		fmt.Fprintf(q.out, "\nCaddy can run in front of Pullabel and get an HTTPS certificate for %s\n", u.Hostname())
		fmt.Fprintln(q.out, "from Let's Encrypt. That needs the name to point at this machine, and ports")
		fmt.Fprintln(q.out, "80 and 443 open to the internet. Say no if you have your own proxy.")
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
	// The compose file publishes to this machine only (127.0.0.1:8080).
	// Another local port stays local; plain HTTP opened from elsewhere
	// has to face the network, on the port people open.
	if u.Scheme == "http" {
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
	return nil
}

// nextSteps says how to start Pullabel and add the forge people sign in with.
func nextSteps(compose bool, cfg config.Config) string {
	command, start := commandName(), "Start Pullabel, and leave it running:\n  "+commandName()
	if compose {
		command, start = composeCommand, "Start Pullabel:\n  docker compose up -d"
	}
	groups, who := "acme", `the groups whose members may sign in ("*" for anyone with an account there)`
	if cfg.Local {
		groups, who = `"*"`, `who may sign in ("*" is anyone with an account there; only this machine reaches it)`
	}
	return fmt.Sprintf(`
%[2]s

Then connect the GitLab, GitHub, Gitea or Forgejo that people sign in with. This
says how to create the app that lets them, on gitlab.com for example:
  %[1]s forge app --kind gitlab --url https://gitlab.com

And this adds it, with that app's client ID and
%[4]s:
  %[1]s forge add gitlab --name GitLab --kind gitlab --url https://gitlab.com --client-id ID --allowed-groups %[3]s

Without an app, give --token-login instead of --client-id: people then paste a
read-only personal access token to sign in. Pullabel is at %[5]s
`, command, start, groups, who, cfg.PublicURL)
}

// offersCaddy reports whether init can put Caddy in front of the compose
// setup: an https address on the default port, with a name Let's Encrypt
// can issue a certificate for.
func offersCaddy(u *url.URL) bool {
	if !strings.EqualFold(u.Scheme, "https") || u.Port() != "" {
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
	for _, k := range []string{"PUBLIC_URL", "POSTGRES_PASSWORD", "PULLABEL_PORT", "COMPOSE_PROFILES"} {
		if v := env[k]; v != "" {
			fmt.Fprintf(&b, "%s=%s\n", k, v)
		}
	}
	return b.String()
}

// checkPublicURL is what the server will say about the address, sooner.
func checkPublicURL(a string) error {
	if a == "" {
		return nil
	}
	u, err := url.Parse(a)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("give a full address, like https://pullabel.example.com")
	}
	if strings.Trim(u.Path, "/") != "" {
		return errors.New("give it without a path, like https://pullabel.example.com")
	}
	return nil
}

type asker struct {
	in      *bufio.Scanner
	out     io.Writer
	given   map[string]string // answers given as flags, by flag name
	noInput bool
}

// answer asks until valid accepts the answer (or the default, for an empty
// answer). A flag answers without asking; under noInput the default does.
func (q *asker) answer(flag, question, def string, valid func(string) error) (string, error) {
	if a, ok := q.given[flag]; ok {
		fmt.Fprintf(q.out, "%s: %s\n", question, a)
		if err := valid(a); err != nil {
			return "", fmt.Errorf("--%s %q: %v", flag, a, err)
		}
		return a, nil
	}
	if q.noInput {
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
		err := valid(a)
		if err == nil {
			return a, nil
		}
		fmt.Fprintf(q.out, "  %v\n", err)
	}
}
