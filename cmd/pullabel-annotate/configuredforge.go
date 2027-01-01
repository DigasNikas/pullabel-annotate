package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// configuredForge puts the one connection the configuration describes in the
// database, and returns it. Its slug is its kind. The forge commands replace
// this.
func configuredForge(ctx context.Context, cfg config.Config, st *store.Store) (forge.Conn, error) {
	groups := cfg.AllowedGroups
	if cfg.AllowAll {
		groups = []string{"*"}
	}
	c := forge.Conn{
		Slug: cfg.Forge, Name: cfg.Forge, Kind: cfg.Forge, URL: cfg.ForgeURL, ClientID: cfg.ForgeClientID,
		TokenLogin: cfg.AllowTokenLogin, AllowedGroups: groups, Admins: cfg.Admins,
	}.Normalize()
	have, err := st.ForgeBySlug(ctx, c.Slug)
	if errors.Is(err, store.ErrNotFound) {
		return st.AddForge(ctx, c)
	}
	if err != nil {
		return c, err
	}
	if have.URL != c.URL {
		return c, fmt.Errorf("its %s is %s, and the configuration says %s", c.Kind, have.URL, c.URL)
	}
	c.ID = have.ID
	return c, st.UpdateForge(ctx, c)
}
