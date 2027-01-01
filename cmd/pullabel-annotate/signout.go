package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/manage"
)

// signedOut is how many sessions ended on one forge: a user's, or everyone's.
type signedOut struct {
	Forge    string `json:"forge"`
	Username string `json:"username,omitempty"`
	Sessions int    `json:"sessions"`
}

// runSignOut ends sessions in the database the server uses: some users', by
// their username on the forge, or everyone's with --all. That's on every forge,
// or the one --forge names. Pullabel reads groups and admin rights at sign-in,
// so this is how a removal from a group takes effect at once instead of when
// the session expires.
func runSignOut(ctx context.Context, getenv func(string) string, args []string) (answer, error) {
	opts, users, err := parseArgs(args, []string{"forge"}, []string{"all", "json"})
	if everyone := opts["all"] == "true"; err == nil && everyone == (len(users) > 0) {
		err = errors.New("name the users to sign out, or --all")
	}
	if err != nil {
		return answer{}, fmt.Errorf("sign-out: %w", err)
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

	m := manage.New(st, cfg.PublicURL)
	var forges []forge.Conn
	if slug, one := opts["forge"]; one {
		c, err := m.Find(ctx, slug)
		if err != nil {
			return answer{}, err
		}
		forges = []forge.Conn{c}
	} else if forges, err = m.List(ctx); err != nil {
		return answer{}, err
	}

	if len(users) == 0 {
		users = []string{""} // everyone
	}
	ended, text := []signedOut{}, ""
	for _, user := range users {
		who, before := user, len(ended)
		if user == "" {
			who = "everyone"
		}
		for _, c := range forges {
			f := st.Forge(c.ID)
			n, err := int64(0), error(nil)
			if user == "" {
				n, err = f.DeleteAllSessions(ctx)
			} else {
				n, err = f.DeleteUserSessions(ctx, user)
			}
			if err != nil {
				return answer{}, err
			}
			if n > 0 {
				ended = append(ended, signedOut{c.Slug, user, int(n)})
				text += fmt.Sprintf("%s: signed out of %s on %s\n", who, count(int(n), "session"), c.Slug)
			}
		}
		if len(ended) == before {
			text += who + ": no sessions\n"
		}
	}
	return answer{text: text, data: map[string]any{"signed_out": ended}}, nil
}
