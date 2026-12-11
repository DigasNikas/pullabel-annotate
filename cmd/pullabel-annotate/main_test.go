package main

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestHTTPServerTimeouts(t *testing.T) {
	s := newHTTPServer(":0", http.NotFoundHandler())
	if s.ReadHeaderTimeout == 0 || s.ReadTimeout == 0 || s.IdleTimeout == 0 {
		t.Fatalf("timeouts: header=%v read=%v idle=%v", s.ReadHeaderTimeout, s.ReadTimeout, s.IdleTimeout)
	}
}

// docs/install.md lists the commands as --help does, so the two can't drift.
func TestInstallDocListsTheCommands(t *testing.T) {
	doc, err := os.ReadFile("../../docs/install.md")
	if err != nil {
		t.Fatal(err)
	}
	body := usage[strings.Index(usage, "Usage:\n")+len("Usage:\n") : strings.Index(usage, "\nSettings are described")]
	for _, line := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		if !strings.Contains(string(doc), strings.TrimPrefix(line, "  ")+"\n") {
			t.Errorf("docs/install.md lacks the usage line %q", strings.TrimPrefix(line, "  "))
		}
	}
}
