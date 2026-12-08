package store

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// ErrOtherTenant means the database was stamped by a different forge.
var ErrOtherTenant = errors.New("database belongs to another forge")

// ClaimTenant ties the database to one forge. An unstamped database (new, or
// from before tenants were recorded) is stamped with forge and forgeURL. A
// stamped one must match them, or ClaimTenant returns ErrOtherTenant: each
// forge is a tenant with its own database.
func (s *Store) ClaimTenant(ctx context.Context, forge, forgeURL string) error {
	forge, forgeURL = strings.ToLower(strings.TrimSpace(forge)), normalizeForgeURL(forgeURL)
	if _, err := s.db.ExecContext(ctx, s.q(
		"INSERT INTO instance (id, forge, forge_url) VALUES (1, ?, ?) ON CONFLICT (id) DO NOTHING"),
		forge, forgeURL); err != nil {
		return err
	}
	var haveForge, haveURL string
	if err := s.db.QueryRowContext(ctx, "SELECT forge, forge_url FROM instance WHERE id = 1").Scan(&haveForge, &haveURL); err != nil {
		return err
	}
	if haveForge != forge || haveURL != forgeURL {
		return fmt.Errorf("%w (%s %s), configuration says %s %s; give each forge its own DATABASE_URL",
			ErrOtherTenant, haveForge, haveURL, forge, forgeURL)
	}
	return nil
}

// normalizeForgeURL drops differences that don't change the forge: case in
// the scheme and host, and trailing slashes.
func normalizeForgeURL(raw string) string {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	return u.String()
}
