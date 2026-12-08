package store

import (
	"errors"
	"strings"
	"testing"
)

func TestClaimTenantStampsAnEmptyDatabase(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		if err := s.ClaimTenant(ctx, "gitlab", "https://gitlab.com"); err != nil {
			t.Fatal(err)
		}
		// The same tenant starts again.
		if err := s.ClaimTenant(ctx, "gitlab", "https://gitlab.com"); err != nil {
			t.Fatalf("same tenant refused: %v", err)
		}
	})
}

func TestClaimTenantRefusesAnotherForge(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		if err := s.ClaimTenant(ctx, "gitlab", "https://gitlab.com"); err != nil {
			t.Fatal(err)
		}
		err := s.ClaimTenant(ctx, "github", "https://github.com")
		if !errors.Is(err, ErrOtherTenant) {
			t.Fatalf("want ErrOtherTenant, got %v", err)
		}
		for _, want := range []string{"gitlab https://gitlab.com", "github https://github.com", "DATABASE_URL"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not mention %q", err, want)
			}
		}
	})
}

func TestClaimTenantRefusesAnotherURLOfTheSameForge(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		if err := s.ClaimTenant(ctx, "gitlab", "https://gitlab.com"); err != nil {
			t.Fatal(err)
		}
		if err := s.ClaimTenant(ctx, "gitlab", "https://gitlab.example.com"); !errors.Is(err, ErrOtherTenant) {
			t.Fatalf("want ErrOtherTenant, got %v", err)
		}
	})
}

func TestClaimTenantIgnoresCosmeticURLChanges(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		if err := s.ClaimTenant(ctx, "gitlab", "https://GitLab.Example.com/"); err != nil {
			t.Fatal(err)
		}
		for _, u := range []string{"https://gitlab.example.com", "HTTPS://gitlab.example.com/", "https://GITLAB.example.com"} {
			if err := s.ClaimTenant(ctx, "GitLab", u); err != nil {
				t.Errorf("%s refused: %v", u, err)
			}
		}
	})
}

// A database from before tenants were recorded already holds data: it is
// stamped with whichever forge starts it first, and keeps that data.
func TestClaimTenantStampsALegacyDatabase(t *testing.T) {
	dsn := sqliteFileDSN(t)
	old, err := openAt(ctx, dsn, len(migrations)-1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.db.Exec("INSERT INTO datasets (id, name, owner_id, source_project_ids, created_at) VALUES ('d1', 'old', 1, '[]', '2026-01-01T00:00:00Z')"); err != nil {
		t.Fatal(err)
	}
	old.Close()

	s, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.ClaimTenant(ctx, "github", "https://github.com"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM datasets").Scan(&n); err != nil || n != 1 {
		t.Fatalf("datasets=%d err=%v, want the old dataset kept", n, err)
	}
	if err := s.ClaimTenant(ctx, "gitlab", "https://gitlab.com"); !errors.Is(err, ErrOtherTenant) {
		t.Fatalf("want ErrOtherTenant after the stamp, got %v", err)
	}
}
