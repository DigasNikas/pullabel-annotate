package main

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// With the deb and rpm, commands need root and the directory with the service's
// settings. Anywhere else they'd use another database, and make links that lead
// nowhere. So what the service tells people to run has both.
func TestServiceSaysHowToRunItsCommands(t *testing.T) {
	unit, err := os.ReadFile("../../deploy/systemd/pullabel-annotate.service")
	must(t, err)
	has(t, string(unit), "\nEnvironment=\"PULLABEL_COMMAND=cd /etc/pullabel-annotate && sudo pullabel-annotate\"\n")
}

// openAdminLink does what the admin page does with the token in a link. The
// session it gets is "admin " and the token.
func openAdminLink(st *store.Store, token string) error {
	now := time.Now()
	return st.OpenAdminLink(ctx, token, "admin "+token, now, now.Add(time.Hour))
}

// adminSignsIn makes two links to the admin page, and opens the first.
func adminSignsIn(t *testing.T, st *store.Store) {
	t.Helper()
	for _, token := range []string{"opened", "unopened"} {
		must(t, st.AddAdminLink(ctx, token, time.Now().Add(time.Minute)))
	}
	must(t, openAdminLink(st, "opened"))
}

// adminLeft says whether that session is still good, and then the other link.
func adminLeft(t *testing.T, st *store.Store) (left [2]bool) {
	t.Helper()
	for i, err := range []error{st.AdminSession(ctx, "admin opened", time.Now()), openAdminLink(st, "unopened")} {
		if left[i] = err == nil; err != nil && !errors.Is(err, store.ErrNotFound) {
			t.Fatal(err)
		}
	}
	return left
}

func TestAdminCommand(t *testing.T) {
	st := openDB(t, settings(t))
	says := regexp.MustCompile(`^Open this in your browser\. It works once, within 10 minutes, and signs you in for 8 hours:\n\n` +
		`  https://pullabel\.example\.com/admin#([0-9a-f]{32})\n$`)
	var tokens []string
	for range 2 {
		out := does(t, "admin")
		parts := says.FindStringSubmatch(out)
		if parts == nil {
			t.Fatalf("printed\n%s", out)
		}
		tokens = append(tokens, parts[1])
	}
	// A new link doesn't end the one before: someone else may have that.
	for _, token := range tokens {
		if err := openAdminLink(st, token); err != nil {
			t.Errorf("link %s: %v", token, err)
		}
	}

	got, err := data(t, "", "admin")
	must(t, err)
	url, _ := got["url"].(string)
	token, ok := strings.CutPrefix(url, "https://pullabel.example.com/admin#")
	if !ok || openAdminLink(st, token) != nil || len(got) != 2 {
		t.Errorf("as data: %v", got)
	}
	until, _ := got["expires_at"].(string)
	expires, err := time.Parse("2006-01-02T15:04:05Z", until)
	if left := time.Until(expires); err != nil || left < 9*time.Minute || left > 10*time.Minute {
		t.Errorf("expires_at = %q, %v", until, err)
	}

	fails(t, `admin: unexpected "now"`, "admin", "now")
	fails(t, `admin: unknown option "--forge"`, "admin", "--forge=acme")
}

// What a server with no forge logs last: on someone's own machine a link, which
// is theirs to open. More people may read a team's log than may add forges, so
// that has the command to run instead.
func TestFirstSteps(t *testing.T) {
	st := openDB(t, settings(t))
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })
	logs := func(cfg config.Config) string {
		var b bytes.Buffer
		slog.SetDefault(slog.New(slog.NewTextHandler(&b, nil)))
		logFirstSteps(ctx, st, cfg)
		return b.String()
	}
	local, team := config.Config{PublicURL: "http://localhost:8080", Local: true}, config.Config{PublicURL: "https://pullabel.example.com"}

	out := logs(local)
	parts := regexp.MustCompile(` msg="no forge yet: this opens the page to add one\. It works once, within 10 minutes" open=http://localhost:8080/admin#([0-9a-f]{32})\n$`).FindStringSubmatch(out)
	if parts == nil || openAdminLink(st, parts[1]) != nil {
		t.Errorf("on this machine, logged %q", out)
	}
	out = logs(team)
	if !strings.HasSuffix(out, ` msg="no forge yet: this prints a link to the page to add one" command="pullabel-annotate admin"`+"\n") || strings.Contains(out, "#") {
		t.Errorf("for a team, logged %q", out)
	}

	does(t, "forge", "add", "acme", "--name=Acme", "--kind=gitlab", "--url=https://gitlab.com", "--client-id=a", "--allowed-groups=*")
	if out := logs(local) + logs(team); out != "" {
		t.Errorf("with a forge, logged %q", out)
	}
}
