package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/httpapi"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
	"github.com/DigasNikas/pullabel-annotate/internal/webui"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "pullabel:", err)
		os.Exit(1)
	}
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
			log.Printf("purge sessions: %v", err)
		} else if n > 0 {
			log.Printf("purged %d expired sessions", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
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
		log.Print("web app not built; serving the API only")
	}
	var draining atomic.Bool
	srv := newHTTPServer(cfg.ListenAddr, httpapi.DrainGate(&draining, httpapi.NewServer(cfg, st, identityProvider(cfg), ui)))
	go purgeSessions(ctx, st)
	errc := make(chan error, 1)
	go func() {
		log.Printf("pullabel listening on %s", cfg.ListenAddr)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Print("shutting down")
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

func identityProvider(cfg config.Config) forge.IdentityProvider {
	switch cfg.Forge {
	case "github":
		return forge.NewGitHub(cfg.ForgeAPIURL, nil)
	case "gitea", "forgejo":
		return forge.NewGitea(cfg.ForgeAPIURL, cfg.Forge == "forgejo", nil)
	}
	return forge.NewGitLab(cfg.ForgeURL, nil)
}
