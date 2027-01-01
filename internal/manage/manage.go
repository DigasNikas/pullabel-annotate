// Package manage adds, changes, removes, tests and describes forge
// connections. Every way to manage forges goes through it, so the rules and
// the messages are the same everywhere.
package manage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// Manager manages the connections in one database.
type Manager struct {
	st        *store.Store
	publicURL string
	timeout   time.Duration // for each question to a forge
}

// New manages the forges in st, for the Pullabel that people open at publicURL.
func New(st *store.Store, publicURL string) *Manager {
	return &Manager{st: st, publicURL: publicURL, timeout: 5 * time.Second}
}

// List returns the connections, by name.
func (m *Manager) List(ctx context.Context) ([]forge.Conn, error) { return m.st.Forges(ctx) }

// Find returns the connection with this slug.
func (m *Manager) Find(ctx context.Context, slug string) (forge.Conn, error) {
	c, err := m.st.ForgeBySlug(ctx, slug)
	return c, explain(err, slug)
}

// Add checks a connection and stores it. It returns what it stored.
func (m *Manager) Add(ctx context.Context, c forge.Conn) (forge.Conn, error) {
	c = c.Normalize()
	if err := c.Validate(); err != nil {
		return forge.Conn{}, err
	}
	added, err := m.st.AddForge(ctx, c)
	return added, explain(err, c.Slug)
}

// Changes are new settings for a connection; nil leaves one as it is. Its kind
// and URL aren't here: the datasets are about MRs there.
type Changes struct {
	Slug, Name, ClientID  *string
	TokenLogin            *bool
	AllowedGroups, Admins *[]string
}

// Preview returns a connection as Edit would leave it, or why it wouldn't.
func (m *Manager) Preview(ctx context.Context, slug string, ch Changes) (forge.Conn, error) {
	c, err := m.Find(ctx, slug)
	if err != nil {
		return forge.Conn{}, err
	}
	set(&c.Slug, ch.Slug)
	set(&c.Name, ch.Name)
	set(&c.ClientID, ch.ClientID)
	set(&c.TokenLogin, ch.TokenLogin)
	set(&c.AllowedGroups, ch.AllowedGroups)
	set(&c.Admins, ch.Admins)
	c = c.Normalize()
	if err := c.Validate(); err != nil {
		return forge.Conn{}, err
	}
	if there, err := m.st.ForgeBySlug(ctx, c.Slug); err == nil && there.ID != c.ID {
		return forge.Conn{}, explain(store.ErrConflict, c.Slug)
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return forge.Conn{}, err
	}
	return c, nil
}

// Edit changes a connection and returns it as it is then. A new slug is a new
// address: old links stop working, and everyone on the forge is signed out.
func (m *Manager) Edit(ctx context.Context, slug string, ch Changes) (forge.Conn, error) {
	c, err := m.Preview(ctx, slug, ch)
	if err != nil {
		return forge.Conn{}, err
	}
	if err := m.st.UpdateForge(ctx, c); err != nil {
		return forge.Conn{}, explain(err, c.Slug)
	}
	return c, nil
}

func set[T any](to, from *T) {
	if from != nil {
		*to = *from
	}
}

// Counts is what removing the forge would delete.
func (m *Manager) Counts(ctx context.Context, slug string) (store.ForgeCounts, error) {
	c, err := m.Find(ctx, slug)
	if err != nil {
		return store.ForgeCounts{}, err
	}
	return m.st.ForgeCounts(ctx, c.ID)
}

// Remove deletes the forge with its datasets, answers and sessions. There's no
// way back.
func (m *Manager) Remove(ctx context.Context, slug string) error {
	c, err := m.Find(ctx, slug)
	if err != nil {
		return err
	}
	return explain(m.st.DeleteForge(ctx, c.ID), slug)
}

// explain puts what the store says about a slug in words.
func explain(err error, slug string) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return fmt.Errorf("there's no forge %q", slug)
	case errors.Is(err, store.ErrConflict):
		return fmt.Errorf("there's already a forge %q", slug)
	}
	return err
}
