package main

import (
	"context"
	"fmt"
	"io"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// runSignOut ends sessions in the database the server uses: a user's, by
// forge username, or everyone's with --all. Pullabel reads groups and admin
// rights at sign-in, so this is how a removal from a group takes effect at
// once instead of when the session expires.
func runSignOut(ctx context.Context, getenv func(string) string, args []string, out io.Writer) error {
	all := len(args) == 1 && args[0] == "--all"
	if len(args) == 0 || (!all && hasOption(args)) {
		return fmt.Errorf("sign-out: name the users to sign out, or --all\n\n%s", usage)
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer st.Close()
	conn, err := configuredForge(ctx, cfg, st)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	f := st.Forge(conn.ID)
	if all {
		n, err := f.DeleteAllSessions(ctx)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "signed out of %s\n", sessions(n))
		return nil
	}
	for _, u := range args {
		n, err := f.DeleteUserSessions(ctx, u)
		if err != nil {
			return err
		}
		if n == 0 {
			fmt.Fprintf(out, "%s: no sessions\n", u)
		} else {
			fmt.Fprintf(out, "%s: signed out of %s\n", u, sessions(n))
		}
	}
	return nil
}

func sessions(n int64) string {
	if n == 1 {
		return "1 session"
	}
	return fmt.Sprintf("%d sessions", n)
}

// hasOption: usernames never start with a dash, so anything that
// does is an option this command doesn't have.
func hasOption(args []string) bool {
	for _, a := range args {
		if len(a) > 0 && a[0] == '-' {
			return true
		}
	}
	return false
}
