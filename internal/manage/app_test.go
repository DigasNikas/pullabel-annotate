package manage

import (
	"strings"
	"testing"
)

func field(s AppSpec, name string) string {
	for _, f := range s.Fields {
		if f.Name == name {
			return f.Value
		}
	}
	return ""
}

func appFor(t *testing.T, kind, url, publicURL string) AppSpec {
	t.Helper()
	s, err := AppFor(kind, url, publicURL)
	must(t, err)
	return s
}

func TestAppFor(t *testing.T) {
	const public = "https://pullabel.example.com"
	gl := appFor(t, "gitlab", "https://gitlab.example.com", public)
	if gl.Page != "https://gitlab.example.com/-/user_settings/applications" || field(gl, "Redirect URI") != public+"/callback" ||
		field(gl, "Confidential") != "unchecked" || field(gl, "Scopes") != "read_api" {
		t.Errorf("gitlab = %+v", gl)
	}
	gh := appFor(t, " GitHub", "https://ghe.example.com/", public)
	if gh.Page != "https://ghe.example.com/settings/apps/new" || field(gh, "Homepage URL") != public || field(gh, "Enable Device Flow") != "ticked" ||
		field(gh, "Webhook: Active") != "unticked" || !strings.Contains(field(gh, "Repository permissions"), "Pull requests: read-only") ||
		!strings.Contains(field(gh, "Organization permissions"), "Members: read-only") {
		t.Errorf("github = %+v", gh)
	}
	gt := appFor(t, "gitea", "https://gitea.example.com", public)
	if gt.Page != "https://gitea.example.com/user/settings/applications" || field(gt, "Redirect URIs") != public+"/callback" ||
		field(gt, "Confidential client") != "unchecked" {
		t.Errorf("gitea = %+v", gt)
	}
	fj := appFor(t, "forgejo", "https://forgejo.example.com", public)
	if !fj.NoApp || len(fj.Fields) != 0 || !strings.Contains(fj.Note, "personal access token") || !strings.Contains(fj.Note, "https://forgejo.example.com/user/settings/applications") {
		t.Errorf("forgejo = %+v", fj)
	}
	// The command says what to do next in its own options. The admin page shows
	// the rest, where they'd mean nothing.
	for _, tc := range []struct {
		app  AppSpec
		next string
	}{{gl, "--client-id"}, {gh, "--client-id"}, {gt, "--client-id"}, {fj, "--token-login"}} {
		if s := tc.app; s.Kind == "" || s.NoApp != (s.App == "") || strings.Contains(s.Note, "--") || !strings.Contains(s.String(), tc.next) {
			t.Errorf("%+v, in words\n%s", s, s)
		}
	}

	_, err := AppFor("bitbucket", "https://bitbucket.org", public)
	refused(t, "another kind", err, "--kind must be")
	_, err = AppFor("gitlab", "gitlab.example.com", public)
	refused(t, "a bad address", err, "--url must be")
}

// Without an address, it's the one everybody means.
func TestAppForThePublicForges(t *testing.T) {
	for kind, want := range map[string]string{
		"gitlab": "https://gitlab.com/-/user_settings/applications",
		"github": "https://github.com/settings/apps/new",
		"gitea":  "https://gitea.com/user/settings/applications",
	} {
		if got := appFor(t, kind, "", "http://localhost:8080").Page; got != want {
			t.Errorf("%s: page = %q, want %q", kind, got, want)
		}
	}
	if fj := appFor(t, "forgejo", "", "http://localhost:8080"); !strings.Contains(fj.Note, "https://codeberg.org/user/settings/applications") {
		t.Errorf("forgejo = %+v", fj)
	}
}
