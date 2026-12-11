package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Check looks without changing anything: no file is created, nothing migrated.
func TestCheck(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "p.db")
	s, err := Open(ctx, "sqlite://"+existing)
	must(t, err)
	s.Close()
	before, _ := os.ReadDir(dir)

	if detail, err := Check(ctx, "sqlite://"+existing); err != nil || !strings.Contains(detail, existing) {
		t.Errorf("existing file: %q, %v", detail, err)
	}
	fresh := filepath.Join(dir, "new.db")
	if detail, err := Check(ctx, "sqlite://"+fresh); err != nil || !strings.Contains(detail, "created") {
		t.Errorf("new file in an existing directory: %q, %v", detail, err)
	}
	if _, err := Check(ctx, "sqlite://"+filepath.Join(dir, "missing", "p.db")); err == nil {
		t.Error("a directory that doesn't exist must fail")
	}
	if _, err := Check(ctx, "postgres://u:p@127.0.0.1:1/none?connect_timeout=2"); err == nil {
		t.Error("a Postgres nobody answers on must fail")
	}
	if _, err := Check(ctx, "mysql://x"); err == nil {
		t.Error("an unsupported URL must fail")
	}
	after, _ := os.ReadDir(dir)
	if len(after) != len(before) {
		t.Errorf("Check changed the directory: %d entries before, %d after", len(before), len(after))
	}
}
