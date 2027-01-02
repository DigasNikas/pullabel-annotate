package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/manage"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// databaseTimeout bounds the questions to the database, so check never hangs.
const databaseTimeout = 5 * time.Second

// runCheck says whether Pullabel will work, before anyone signs in: it reads
// the settings as the server does, and asks the database and every forge. It
// changes nothing.
func runCheck(ctx context.Context, getenv func(string) string, args []string) (answer, error) {
	_, words, err := parseArgs(args, nil, []string{"json"})
	if err == nil && len(words) > 0 {
		err = fmt.Errorf("unexpected %q", words[0])
	}
	if err != nil {
		return answer{}, fmt.Errorf("check: %w", err)
	}
	return report(checks(ctx, getenv)), nil
}

func found(name, status, detail string) manage.Result {
	return manage.Result{Name: name, Status: status, Detail: detail}
}

func checks(ctx context.Context, getenv func(string) string) []manage.Result {
	cfg, err := config.Load(getenv)
	if err != nil {
		const skipped = "the settings don't load"
		return []manage.Result{found("settings", "fail", err.Error()), found("database", "skip", skipped), found("forges", "skip", skipped)}
	}
	where := "for a team at " + cfg.PublicURL
	if cfg.Local {
		where = "on this machine only, at " + cfg.PublicURL
	}
	results := []manage.Result{found("settings", "ok", where)}
	if cfg.PlainHTTPAcrossNetwork() {
		results = append(results, found("public-url", "warn",
			"plain HTTP to "+cfg.PublicURL+": sign-in tokens and session cookies cross the network unencrypted; serve it over HTTPS"))
	}

	detail, st, err := lookAtDatabase(ctx, cfg)
	if err != nil {
		return append(results, found("database", "fail", err.Error()), found("forges", "skip", "the database can't be used"))
	}
	defer st.Close()
	results = append(results, found("database", "ok", detail))

	m := manage.New(st, cfg.PublicURL)
	forges, err := m.List(ctx)
	if err != nil {
		return append(results, found("forges", "fail", err.Error()))
	}
	if len(forges) == 0 {
		return append(results, found("forges", "warn", "no forges yet, so nobody can sign in: "+commandName()+" admin prints a link to the page to add one"))
	}
	if len(forges) > 1 {
		if bypasses, err := st.BypassesRowSecurity(ctx); err != nil {
			results = append(results, found("row-level security", "fail", err.Error()))
		} else if bypasses {
			results = append(results, found("row-level security", "warn", bypassesRowSecurity))
		}
	}
	// All at once: one that doesn't answer takes a while to give up on.
	answers := make([][]manage.Result, len(forges))
	var wg sync.WaitGroup
	for i, c := range forges {
		wg.Go(func() { answers[i] = checkForge(ctx, m, c) })
	}
	wg.Wait()
	for _, a := range answers {
		results = append(results, a...)
	}
	return results
}

// lookAtDatabase says what the database is and opens it to read, as it is.
func lookAtDatabase(ctx context.Context, cfg config.Config) (string, *store.Store, error) {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	detail, err := store.Check(ctx, cfg.DatabaseURL)
	if err != nil && cfg.DataDir != "" && strings.Contains(err.Error(), "directory") {
		// The default SQLite directory is made at first start.
		detail, err = "SQLite in "+cfg.DataDir+" (created at first start)", nil
	}
	if err != nil {
		return "", nil, err
	}
	st, err := peekStore(ctx, cfg)
	return detail, st, err
}

// checkForge tests one connection, and looks at its admins.
func checkForge(ctx context.Context, m *manage.Manager, c forge.Conn) []manage.Result {
	results, err := m.Test(ctx, c.Slug)
	if err != nil {
		results = []manage.Result{found("forge", "fail", err.Error())}
	}
	var byName []string
	for _, a := range c.Admins {
		if !strings.HasPrefix(a, "id:") {
			byName = append(byName, a)
		}
	}
	if len(byName) > 0 {
		results = append(results, found("admins", "warn",
			"matched by username ("+strings.Join(byName, ", ")+"), which someone else could take after a rename; prefer id:<forge user ID>"))
	}
	for i := range results {
		results[i].Name += " " + c.Slug
	}
	return results
}
