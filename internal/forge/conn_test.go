package forge

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func validConn() Conn {
	return Conn{
		Slug:          "acme",
		Name:          "GitLab (Acme)",
		Kind:          "gitlab",
		URL:           "https://gitlab.example.com",
		ClientID:      "abc123",
		AllowedGroups: []string{"acme/eng", "acme/ops"},
		Admins:        []string{"id:1234", "alice"},
	}
}

func TestConnValidate(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Conn)
		want   string // a word the error must contain; empty: valid
	}{
		{"valid", func(c *Conn) {}, ""},

		{"slug of 2", func(c *Conn) { c.Slug = "a1" }, ""},
		{"slug of 40", func(c *Conn) { c.Slug = strings.Repeat("a", 40) }, ""},
		{"slug that starts like a refused one", func(c *Conn) { c.Slug = "api-eu" }, ""},
		{"slug empty", func(c *Conn) { c.Slug = "" }, "slug"},
		{"slug of 1", func(c *Conn) { c.Slug = "a" }, "slug"},
		{"slug of 41", func(c *Conn) { c.Slug = strings.Repeat("a", 41) }, "slug"},
		{"slug in capitals", func(c *Conn) { c.Slug = "Acme" }, "slug"},
		{"slug starting with a dash", func(c *Conn) { c.Slug = "-acme" }, "slug"},
		{"slug ending with a dash", func(c *Conn) { c.Slug = "acme-" }, "slug"},
		{"slug with an underscore", func(c *Conn) { c.Slug = "acme_eu" }, "slug"},
		{"slug admin", func(c *Conn) { c.Slug = "admin" }, "slug"},
		{"slug api", func(c *Conn) { c.Slug = "api" }, "slug"},
		{"slug assets", func(c *Conn) { c.Slug = "assets" }, "slug"},
		{"slug callback", func(c *Conn) { c.Slug = "callback" }, "slug"},
		{"slug healthz", func(c *Conn) { c.Slug = "healthz" }, "slug"},
		{"slug readyz", func(c *Conn) { c.Slug = "readyz" }, "slug"},

		{"no name", func(c *Conn) { c.Name = "" }, "--name"},
		{"unknown kind", func(c *Conn) { c.Kind = "bitbucket" }, "gitlab, github, gitea or forgejo"},

		{"http url", func(c *Conn) { c.URL = "http://gitlab.internal:8080" }, ""},
		{"url with a path", func(c *Conn) { c.URL = "https://example.com/gitlab" }, ""},
		{"no url", func(c *Conn) { c.URL = "" }, "--url"},
		{"url without a scheme", func(c *Conn) { c.URL = "gitlab.example.com" }, "--url"},
		{"url without a host", func(c *Conn) { c.URL = "https://:8443" }, "--url"},
		{"ftp url", func(c *Conn) { c.URL = "ftp://x" }, "--url"},
		{"url with a query", func(c *Conn) { c.URL = "https://x?y" }, "--url"},
		{"url with an empty query", func(c *Conn) { c.URL = "https://x?" }, "--url"},
		{"url with a fragment", func(c *Conn) { c.URL = "https://x#y" }, "--url"},
		{"url with a password", func(c *Conn) { c.URL = "https://user:pw@x" }, "--url"},

		{"token sign-in only", func(c *Conn) { c.ClientID, c.TokenLogin = "", true }, ""},
		{"no way to sign in", func(c *Conn) { c.ClientID = "" }, "--client-id"},

		{"everyone", func(c *Conn) { c.AllowedGroups = []string{"*"} }, ""},
		{"no allowed groups", func(c *Conn) { c.AllowedGroups = nil }, "--allowed-groups"},
		{"everyone and a group", func(c *Conn) { c.AllowedGroups = []string{"acme", "*"} }, "--allowed-groups"},
		{"everyone, in quotes", func(c *Conn) { c.AllowedGroups = []string{"'*'"} }, "--allowed-groups can't have quotes"},
		{"groups in double quotes", func(c *Conn) { c.AllowedGroups = []string{`"acme/eng`, `acme/ops"`} }, "--allowed-groups can't have quotes"},

		{"no admins", func(c *Conn) { c.Admins = nil }, ""},
		{"admin ID in letters", func(c *Conn) { c.Admins = []string{"alice", "id:abc"} }, "--admins"},
		{"admin ID empty", func(c *Conn) { c.Admins = []string{"id:"} }, "--admins"},
		{"admin ID 0", func(c *Conn) { c.Admins = []string{"id:0"} }, "--admins"},
		{"admin ID below 0", func(c *Conn) { c.Admins = []string{"id:-3"} }, "--admins"},
		{"admins in quotes", func(c *Conn) { c.Admins = []string{"'id:1234", "alice'"} }, "--admins can't have quotes"},

		{"forgejo", func(c *Conn) { c.Kind, c.ClientID, c.TokenLogin = "forgejo", "", true }, ""},
		{"forgejo without token sign-in", func(c *Conn) { c.Kind = "forgejo" }, "--token-login"},
		{"forgejo with a client ID", func(c *Conn) { c.Kind, c.TokenLogin = "forgejo", true }, "--client-id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := validConn()
			tc.change(&c)
			err := c.Validate()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want an error with %q, got %v", tc.want, err)
			}
		})
	}
}

// The command and the admin page both say this. Advice for a shell would be wrong
// on the page.
func TestConnValidateOnQuotes(t *testing.T) {
	c := validConn()
	c.AllowedGroups = []string{"'*'"}
	if err, want := c.Validate(), "--allowed-groups can't have quotes in it, got '*'"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

// Errors end up in terminals, logs and the admin page.
func TestConnValidateKeepsSecretsOut(t *testing.T) {
	for _, u := range []string{"https://user:hunter2@x", "ftp://user:hunter2@x", "https://x?private_token=hunter2"} {
		c := validConn()
		c.URL = u
		if err := c.Validate(); err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("want an error without the secret, got %v", err)
		}
	}
}

func TestConnNormalize(t *testing.T) {
	groups := []string{" acme/eng ", "", "Acme/Ops"}
	got := Conn{
		ID: "f1", Slug: " acme ", Name: " GitLab (Acme) ", Kind: " GitLab ",
		URL: " HTTPS://GitLab.Example.com:8443/Git/ ", ClientID: " abc123 ", TokenLogin: true,
		AllowedGroups: groups, Admins: []string{" id:1234 ", "  ", "Alice"},
	}.Normalize()
	want := Conn{
		ID: "f1", Slug: "acme", Name: "GitLab (Acme)", Kind: "gitlab",
		// Only the scheme and host ignore case, not the path.
		URL: "https://gitlab.example.com:8443/Git", ClientID: "abc123", TokenLogin: true,
		AllowedGroups: []string{"acme/eng", "Acme/Ops"}, Admins: []string{"id:1234", "Alice"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if groups[0] != " acme/eng " {
		t.Errorf("the caller's list changed: %q", groups)
	}
	// Refused by Validate, not quietly turned into another address.
	if got := (Conn{Slug: "Acme"}).Normalize().Slug; got != "Acme" {
		t.Errorf("slug = %q", got)
	}
}

func TestConnNormalizeFillsInGitHub(t *testing.T) {
	for kind, want := range map[string]string{"GitHub": "https://github.com", "gitlab": "", "gitea": "", "forgejo": ""} {
		if got := (Conn{Kind: kind}).Normalize().URL; got != want {
			t.Errorf("%s without a URL: %q, want %q", kind, got, want)
		}
	}
	if got := (Conn{Kind: "github", URL: "https://ghe.acme.com/"}).Normalize().URL; got != "https://ghe.acme.com" {
		t.Errorf("GitHub Enterprise: %q", got)
	}
}

func TestConnAPIURL(t *testing.T) {
	cases := []struct{ kind, url, want string }{
		{"gitlab", "https://gitlab.com", "https://gitlab.com/api/v4"},
		{"gitlab", "https://example.com/gitlab", "https://example.com/gitlab/api/v4"},
		{"github", "https://github.com", "https://api.github.com"},
		{"github", "https://GitHub.com", "https://api.github.com"},
		{"github", "https://ghe.acme.com", "https://ghe.acme.com/api/v3"},
		{"gitea", "https://gitea.com", "https://gitea.com/api/v1"},
		{"forgejo", "https://codeberg.org", "https://codeberg.org/api/v1"},
	}
	for _, c := range cases {
		if got := (Conn{Kind: c.kind, URL: c.url}).APIURL(); got != c.want {
			t.Errorf("%s at %s: %q, want %q", c.kind, c.url, got, c.want)
		}
	}
}

func TestConnAllowsEveryone(t *testing.T) {
	if !(Conn{AllowedGroups: []string{"*"}}).AllowsEveryone() {
		t.Error("* should let everyone in")
	}
	for _, groups := range [][]string{nil, {"acme"}, {"*", "acme"}} {
		if (Conn{AllowedGroups: groups}).AllowsEveryone() {
			t.Errorf("%q shouldn't let everyone in", groups)
		}
	}
}

func TestConnGroupsInherit(t *testing.T) {
	for kind, want := range map[string]bool{"gitlab": true, "github": false, "gitea": false, "forgejo": false} {
		if got := (Conn{Kind: kind}).GroupsInherit(); got != want {
			t.Errorf("%s: %v, want %v", kind, got, want)
		}
	}
}

func TestConnIdentity(t *testing.T) {
	cases := []struct{ kind, api, auth string }{
		{"gitlab", "/api/v4", "Bearer tok"},
		{"github", "/api/v3", "Bearer tok"},
		{"gitea", "/api/v1", "token tok"},
		{"forgejo", "/api/v1", "token tok"},
	}
	for _, c := range cases {
		t.Run(c.kind, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != c.auth {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				switch r.URL.Path {
				case c.api + "/user":
					fmt.Fprint(w, `{"id":42,"username":"alice","login":"alice"}`)
				case c.api + "/groups", c.api + "/user/orgs", c.api + "/user/teams":
					fmt.Fprint(w, `[]`)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()
			id, err := Conn{Kind: c.kind, URL: srv.URL}.Identity().Identity(context.Background(), "tok")
			if err != nil || id.ID != 42 || id.Username != "alice" {
				t.Fatalf("identity = %+v, %v", id, err)
			}
		})
	}
}

// An app's token can be limited to reading on Gitea but not on Forgejo, so
// sign-in has to know which of the two it's talking to.
func TestConnIdentityTellsForgejoFromGitea(t *testing.T) {
	const appToken = "eyJhbGciOi.eyJnbnQiOj.c2lnbmF0dXJl"
	for kind, want := range map[string]bool{"gitea": false, "forgejo": true} {
		personal, readOnly, err := Conn{Kind: kind, URL: "https://x"}.Identity().PersonalToken(context.Background(), appToken)
		if err != nil || readOnly || personal != want {
			t.Errorf("%s: personal=%v readOnly=%v err=%v, want personal=%v", kind, personal, readOnly, err, want)
		}
	}
}

// What a person is told before there's a whole connection to check.
func TestCheckKindAndURL(t *testing.T) {
	for _, kind := range []string{"gitlab", "github", "gitea", "forgejo"} {
		if err := CheckKind(kind); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
	for _, kind := range []string{"", "bitbucket", "GitLab"} {
		if err := CheckKind(kind); err == nil || !strings.Contains(err.Error(), "--kind") {
			t.Errorf("%q: err = %v, want one about --kind", kind, err)
		}
	}
	if err := CheckURL("https://example.com/gitlab"); err != nil {
		t.Error(err)
	}
	for _, url := range []string{"", "gitlab.example.com", "https://x?y"} {
		if err := CheckURL(url); err == nil || !strings.Contains(err.Error(), "--url") {
			t.Errorf("%q: err = %v, want one about --url", url, err)
		}
	}
}
