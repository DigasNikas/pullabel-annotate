package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/auth"
	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// runAdmin prints a link to the admin page. It's made in the database the
// server uses, so being able to run this is what it takes to get in.
func runAdmin(ctx context.Context, getenv func(string) string, args []string) (answer, error) {
	_, words, err := parseArgs(args, nil, []string{"json"})
	if err == nil && len(words) > 0 {
		err = fmt.Errorf("unexpected %q", words[0])
	}
	if err != nil {
		return answer{}, fmt.Errorf("admin: %w", err)
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return answer{}, err
	}
	st, err := openStore(ctx, cfg)
	if err != nil {
		return answer{}, fmt.Errorf("database: %w", err)
	}
	defer st.Close()
	link, expires, err := auth.AdminLink(ctx, st, cfg.PublicURL, time.Now())
	if err != nil {
		return answer{}, fmt.Errorf("database: %w", err)
	}
	return answer{
		text: "Open this in your browser. It works once, within 10 minutes, and signs you in for 8 hours:\n\n  " + link + "\n",
		data: map[string]string{"url": link, "expires_at": expires.UTC().Format("2006-01-02T15:04:05Z")},
	}, nil
}

// logFirstSteps says how to add the first forge, when there's none. Someone who
// runs Pullabel for themselves has the log in front of them, and gets a link to
// open. More people may read a team's log than may add forges, so that gets the
// command that prints one.
func logFirstSteps(ctx context.Context, st *store.Store, cfg config.Config) {
	forges, err := st.Forges(ctx)
	if err != nil {
		slog.Error("reading the forges failed", "err", err)
		return
	}
	if len(forges) > 0 {
		return
	}
	if !cfg.Local {
		slog.Info("no forge yet: this prints a link to the page to add one", "command", commandName()+" admin")
		return
	}
	link, _, err := auth.AdminLink(ctx, st, cfg.PublicURL, time.Now())
	if err != nil {
		slog.Error("making a link to the admin page failed", "err", err)
		return
	}
	slog.Info("no forge yet: this opens the page to add one. It works once, within 10 minutes", "open", link)
}
