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
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/certs"
	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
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
  pullabel-annotate init [--compose] [--force] [--no-input] [answers]
                            answer a few questions and write .env; with
                            --compose, also a docker-compose.yml with Postgres.
                            Each question has a flag: --forge, --forge-url,
                            --public-url, --client-id, --allowed-groups,
                            --admins, --caddy y|n, and --token-login. With
                            --no-input nothing is asked, and init stops naming
                            any answer it still needs
  pullabel-annotate forge-app [--forge F] [--forge-url URL] [--public-url URL] [--json]
                            say how to create the app people sign in with, on
                            the forge (settings from .env unless given)
  pullabel-annotate check [--json]
                            say whether the settings will work: the database,
                            the forge and its app (changes nothing; exits 1 on
                            a problem)
  pullabel-annotate sign-out <username>... | --all
                            end those users' sessions (or everyone's), so
                            they sign in again and their groups are reread
  pullabel-annotate healthcheck
                            exit 0 if the server running here is up
  pullabel-annotate version print the version

Settings are described at
https://github.com/DigasNikas/pullabel-annotate/blob/main/docs/configuration.md
Setting it up through an AI agent:
https://github.com/DigasNikas/pullabel-annotate/blob/main/docs/agents.md
`

func main() {
	if err := dispatch(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "pullabel-annotate:", err)
		os.Exit(1)
	}
}

func dispatch(args []string) error {
	if len(args) == 0 || args[0] == "serve" {
		return run()
	}
	switch args[0] {
	case "init":
		o, err := parseInitArgs(args[1:])
		if err != nil {
			return fmt.Errorf("%w\n\n%s", err, usage)
		}
		o.dir, o.version, o.command = initDir(), version, "pullabel-annotate"
		if c := os.Getenv("PULLABEL_COMMAND"); c != "" {
			o.command = c // set by the npm wrapper: npx pullabel-annotate
		}
		return runInit(os.Stdin, os.Stdout, o)
	case "check":
		getenv, err := config.WithEnvFile(".env", os.Getenv)
		if err != nil {
			return err
		}
		if !runCheck(getenv, args[1:], os.Stdout) {
			os.Exit(1)
		}
		return nil
	case "forge-app":
		return runForgeApp(".env", os.Getenv, args[1:], os.Stdout)
	case "sign-out":
		getenv, err := config.WithEnvFile(".env", os.Getenv)
		if err != nil {
			return err
		}
		return runSignOut(context.Background(), getenv, args[1:], os.Stdout)
	case "healthcheck":
		getenv, err := config.WithEnvFile(".env", os.Getenv)
		if err != nil {
			return err
		}
		return runHealthcheck(getenv)
	case "version", "--version", "-v":
		fmt.Println(version)
		return nil
	case "help", "--help", "-h":
		fmt.Print(usage)
		return nil
	}
	return fmt.Errorf("unknown command %q\n\n%s", args[0], usage)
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
		if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
			return fmt.Errorf("data directory: %w", err)
		}
		slog.Info("no DATABASE_URL: keeping data in SQLite", "path", strings.TrimPrefix(cfg.DatabaseURL, "sqlite://"))
	}
	if cfg.PlainHTTPAcrossNetwork() {
		slog.Warn("PUBLIC_URL is plain http:// on a host other than this machine: sign-in tokens and session cookies cross the network unencrypted. Serve Pullabel over HTTPS: see docs/operations.md#https",
			"public_url", cfg.PublicURL)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer st.Close()
	if err := st.ClaimTenant(ctx, cfg.Forge, cfg.ForgeURL); err != nil {
		return fmt.Errorf("database: %w", err)
	}

	ui := webui.FS()
	if ui == nil {
		slog.Warn("web app not built; serving the API only")
	}
	var draining atomic.Bool
	srv := newHTTPServer(cfg.ListenAddr, httpapi.AccessLog(logger, httpapi.DrainGate(&draining, httpapi.NewServer(cfg, st, identityProvider(cfg), ui))))
	if cfg.TLSCertFile != "" {
		reloader, err := certs.New(cfg.TLSCertFile, cfg.TLSKeyFile)
		if err != nil {
			return err
		}
		srv.TLSConfig = &tls.Config{GetCertificate: reloader.GetCertificate, MinVersion: tls.VersionTLS12}
	}
	go purgeSessions(ctx, st)
	errc := make(chan error, 1)
	go func() {
		if srv.TLSConfig != nil {
			slog.Info("listening", "version", version, "addr", cfg.ListenAddr, "https", true)
			errc <- srv.ListenAndServeTLS("", "")
			return
		}
		slog.Info("listening", "version", version, "addr", cfg.ListenAddr, "https", false)
		if cfg.Local {
			slog.Info("running for this machine only", "open", cfg.PublicURL)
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

func identityProvider(cfg config.Config) forge.IdentityProvider {
	switch cfg.Forge {
	case "github":
		return forge.NewGitHub(cfg.ForgeAPIURL, nil)
	case "gitea", "forgejo":
		return forge.NewGitea(cfg.ForgeAPIURL, cfg.Forge == "forgejo", nil)
	}
	return forge.NewGitLab(cfg.ForgeURL, nil)
}
