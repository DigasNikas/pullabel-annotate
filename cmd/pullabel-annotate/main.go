package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/certs"
	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/httpapi"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
	"github.com/DigasNikas/pullabel-annotate/internal/webui"
)

// version is set at build time (-ldflags "-X main.version=1.2.3").
var version = "dev"

const usage = `Pullabel Annotate: blind, multi-rater labeling of merged MRs and PRs.

Usage:
  pullabel-annotate         start the server (reads settings from the
                            environment, then from .env in this directory)
  pullabel-annotate init [--public-url URL] [--compose] [--caddy y|n]
                         [--force] [--no-input]
                            ask where people will open Pullabel and write
                            .env; with --compose, also a docker-compose.yml
                            with Postgres. What's given isn't asked, and with
                            --no-input nothing is
  pullabel-annotate admin   print a link to the admin page, where forges are
                            added and changed in the browser. It works once,
                            within 10 minutes
  pullabel-annotate forge app --kind K [--url U]
                            say how to create the app people sign in with, on
                            their forge. K is gitlab, github, gitea or forgejo
  pullabel-annotate forge add <slug> --name N --kind K [--url U]
                         [--client-id ID] [--token-login]
                         --allowed-groups G [--admins A]
                            let people sign in with a forge, at /<slug>. G is
                            who may: groups, or "*" for anyone with an account.
                            A is who sees and manages every dataset there.
                            Both are lists with commas
  pullabel-annotate forge list
                            show the forges and their settings
  pullabel-annotate forge edit <slug> [--slug S] [--name N] [--client-id ID]
                         [--token-login=true|false] [--allowed-groups G]
                         [--admins A] [--yes]
                            change what's given and leave the rest. A new slug
                            is asked first: old links stop working
  pullabel-annotate forge remove <slug> [--yes]
                            delete a forge with its datasets, answers and
                            sessions, after asking for the slug
  pullabel-annotate forge test <slug>
                            say whether the forge answers and knows the app
  pullabel-annotate sign-out [--forge <slug>] <username>... | --all
                            end those users' sessions (or everyone's), so
                            they sign in again and their groups are reread.
                            --all alone ends the admin page's too
  pullabel-annotate check
                            say whether the settings, the database and every
                            forge will work (changes nothing; exits 1 on a
                            problem)
  pullabel-annotate healthcheck
                            exit 0 if the server running here is up
  pullabel-annotate version print the version

admin, the forge commands, sign-out and check print data with --json, or
{"error": "..."} if they fail.

Settings are described at
https://github.com/DigasNikas/pullabel-annotate/blob/main/docs/configuration.md
Setting it up through an AI agent:
https://github.com/DigasNikas/pullabel-annotate/blob/main/docs/agents.md
`

func main() {
	err := dispatch(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	if err != nil && !errors.Is(err, errReported) {
		fmt.Fprintln(os.Stderr, "pullabel-annotate:", err)
	}
	if err != nil {
		os.Exit(1)
	}
}

// commandName is how the person runs Pullabel, for the commands it suggests.
func commandName() string {
	if c := os.Getenv("PULLABEL_COMMAND"); c != "" {
		return c // the npm wrapper, the Compose file, the Helm chart and the systemd service set it
	}
	return "pullabel-annotate"
}

// dispatch runs a command, or the server. What the command prints goes to out;
// questions go to ask, so that they don't end up among it.
func dispatch(args []string, in io.Reader, out, ask io.Writer) error {
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		args = []string{"help"}
	}
	if len(args) == 0 || args[0] == "serve" {
		return run()
	}
	command, rest := args[0], args[1:]
	switch command {
	case "init":
		return runInit(in, out, rest)
	case "admin", "forge", "sign-out", "check":
		var a answer
		getenv, err := config.WithEnvFile(".env", os.Getenv)
		switch {
		case err != nil:
		case command == "admin":
			a, err = runAdmin(context.Background(), getenv, rest)
		case command == "forge":
			a, err = runForge(context.Background(), getenv, rest, in, ask)
		case command == "sign-out":
			a, err = runSignOut(context.Background(), getenv, rest)
		default:
			a, err = runCheck(context.Background(), getenv, rest)
		}
		return reply(out, rest, a, err)
	case "healthcheck":
		getenv, err := config.WithEnvFile(".env", os.Getenv)
		if err != nil {
			return err
		}
		return runHealthcheck(getenv)
	case "version", "--version", "-v":
		fmt.Fprintln(out, version)
		return nil
	case "help":
		fmt.Fprint(out, usage)
		return nil
	}
	return fmt.Errorf("unknown command %q\n\n%s", command, usage)
}

// drainDelay is how long readiness fails before the listener closes.
const drainDelay = 5 * time.Second

// newHTTPServer sets timeouts so slow or idle clients can't hold connections
// open forever. There's no write timeout: exports stream and can be large.
func newHTTPServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
}

// purgeSessions deletes expired sessions every hour until ctx ends.
func purgeSessions(ctx context.Context, st *store.Store) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if n, err := st.DeleteExpiredSessions(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.Error("purging expired sessions failed", "err", err)
		} else if n > 0 {
			slog.Info("purged expired sessions", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// openStore opens the database in the settings, and makes it if it isn't there.
func openStore(ctx context.Context, cfg config.Config) (*store.Store, error) {
	if cfg.DataDir != "" {
		if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
			return nil, err
		}
	}
	return store.Open(ctx, cfg.DatabaseURL)
}

// peekStore opens it to look, as it is.
func peekStore(ctx context.Context, cfg config.Config) (*store.Store, error) {
	return store.Peek(ctx, cfg.DatabaseURL)
}

const bypassesRowSecurity = "the database role is a superuser or has BYPASSRLS, so Postgres doesn't check that forges are kept apart. Connect as an ordinary role: see docs/operations.md#how-forges-are-kept-apart"

func run() error {
	getenv, err := config.WithEnvFile(".env", os.Getenv)
	if err != nil {
		return err
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	logger := newLogger(cfg.LogFormat, os.Stderr)
	slog.SetDefault(logger)
	if cfg.DataDir != "" {
		slog.Info("no DATABASE_URL: keeping data in SQLite", "path", strings.TrimPrefix(cfg.DatabaseURL, "sqlite://"))
	}
	if cfg.PlainHTTPAcrossNetwork() {
		slog.Warn("PUBLIC_URL is plain http:// on a host other than this machine: sign-in tokens and session cookies cross the network unencrypted. Serve Pullabel over HTTPS: see docs/operations.md#https",
			"public_url", cfg.PublicURL)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := openStore(ctx, cfg)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer st.Close()
	if bypasses, err := st.BypassesRowSecurity(ctx); err != nil {
		return fmt.Errorf("database: %w", err)
	} else if bypasses {
		slog.Warn(bypassesRowSecurity)
	}

	ui := webui.FS()
	if ui == nil {
		slog.Warn("web app not built; serving the API only")
	}
	var draining atomic.Bool
	app := httpapi.NewRouter(cfg, st, ui, httpapi.RouterOptions{Command: commandName()})
	srv := newHTTPServer(cfg.ListenAddr, httpapi.AccessLog(logger, httpapi.DrainGate(&draining, app)))
	if cfg.TLSCertFile != "" {
		reloader, err := certs.New(cfg.TLSCertFile, cfg.TLSKeyFile)
		if err != nil {
			return err
		}
		srv.TLSConfig = &tls.Config{GetCertificate: reloader.GetCertificate, MinVersion: tls.VersionTLS12}
	}
	go purgeSessions(ctx, st)
	slog.Info("listening", "version", version, "addr", cfg.ListenAddr, "https", srv.TLSConfig != nil)
	if cfg.Local {
		slog.Info("running for this machine only", "open", cfg.PublicURL)
	}
	logFirstSteps(ctx, st, cfg)
	errc := make(chan error, 1)
	go func() {
		if srv.TLSConfig != nil {
			errc <- srv.ListenAndServeTLS("", "")
			return
		}
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	slog.Info("shutting down")
	// Fail readiness first and give load balancers time to notice, so
	// in-flight rollouts don't send requests to a closed listener.
	draining.Store(true)
	time.Sleep(drainDelay)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// newLogger writes text for people or JSON for log collectors (LOG_FORMAT).
func newLogger(format string, w io.Writer) *slog.Logger {
	if format == "json" {
		return slog.New(slog.NewJSONHandler(w, nil))
	}
	return slog.New(slog.NewTextHandler(w, nil))
}
