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

func TestAppFor(t *testing.T) {
	const public = "https://pullabel.example.com"
	gl := AppFor("gitlab", "https://gitlab.example.com", public)
	if gl.Page != "https://gitlab.example.com/-/user_settings/applications" || field(gl, "Redirect URI") != public+"/callback" ||
		field(gl, "Confidential") != "unchecked" || field(gl, "Scopes") != "read_api" {
		t.Errorf("gitlab = %+v", gl)
	}
	gh := AppFor("github", "https://ghe.example.com/", public)
	if gh.Page != "https://ghe.example.com/settings/apps/new" || field(gh, "Homepage URL") != public || field(gh, "Enable Device Flow") != "ticked" ||
		field(gh, "Webhook: Active") != "unticked" || !strings.Contains(field(gh, "Repository permissions"), "Pull requests: read-only") ||
		!strings.Contains(field(gh, "Organization permissions"), "Members: read-only") {
		t.Errorf("github = %+v", gh)
	}
	gt := AppFor("gitea", "https://gitea.example.com", public)
	if gt.Page != "https://gitea.example.com/user/settings/applications" || field(gt, "Redirect URIs") != public+"/callback" ||
		field(gt, "Confidential client") != "unchecked" {
		t.Errorf("gitea = %+v", gt)
	}
	fj := AppFor("forgejo", "https://forgejo.example.com", public)
	if !fj.NoApp || len(fj.Fields) != 0 || !strings.Contains(fj.Note, "personal access token") || !strings.Contains(fj.Note, "https://forgejo.example.com/user/settings/applications") {
		t.Errorf("forgejo = %+v", fj)
	}
	for _, s := range []AppSpec{gl, gh, gt} {
		if !strings.Contains(s.Note, "--client-id") || s.App == "" {
			t.Errorf("%s doesn't say what the app is or where its client ID goes: %+v", s.Kind, s)
		}
	}
	if !strings.Contains(fj.Note, "--token-login") {
		t.Errorf("forgejo doesn't say how people sign in: %+v", fj)
	}
}

// Without an address, it's the one everybody means.
func TestAppForThePublicForges(t *testing.T) {
	for kind, want := range map[string]string{
		"gitlab": "https://gitlab.com/-/user_settings/applications",
		"github": "https://github.com/settings/apps/new",
		"gitea":  "https://gitea.com/user/settings/applications",
	} {
		if got := AppFor(kind, "", "http://localhost:8080").Page; got != want {
			t.Errorf("%s: page = %q, want %q", kind, got, want)
		}
	}
	if fj := AppFor("forgejo", "", "http://localhost:8080"); !strings.Contains(fj.Note, "https://codeberg.org/user/settings/applications") {
		t.Errorf("forgejo = %+v", fj)
	}
}
