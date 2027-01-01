package manage

import (
	"fmt"
	"strings"

	"github.com/DigasNikas/pullabel-annotate/internal/forge"
)

// AppField is one thing to enter on the forge's form.
type AppField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// AppSpec says how to create the app people sign in with: the page to open and
// what to enter there. It's what a person does in their own browser, so an
// agent setting Pullabel up can relay it word for word.
type AppSpec struct {
	Kind   string     `json:"kind"`
	NoApp  bool       `json:"no_app,omitempty"`
	App    string     `json:"app,omitempty"` // what the forge calls it, with its article
	Page   string     `json:"page,omitempty"`
	Fields []AppField `json:"fields,omitempty"`
	Note   string     `json:"note,omitempty"` // what to do after, or instead
}

// publicForges are where AppFor sends people who give no address.
var publicForges = map[string]string{
	"gitlab": "https://gitlab.com", "github": "https://github.com", "gitea": "https://gitea.com", "forgejo": "https://codeberg.org",
}

// AppFor is the app to create on a forge of this kind, for the Pullabel that
// people open at publicURL. Without a url, it's for the kind's public forge.
func AppFor(kind, url, publicURL string) AppSpec {
	if url == "" {
		url = publicForges[kind]
	}
	url = forge.Conn{Kind: kind, URL: url}.Normalize().URL
	callback := publicURL + "/callback"
	const then = "Then add the forge to Pullabel with the app's client ID (--client-id)."
	switch kind {
	case "github":
		return AppSpec{
			Kind: kind, App: "a GitHub App", Page: url + "/settings/apps/new",
			Fields: []AppField{
				{"GitHub App name", "Pullabel Annotate (any name not taken on GitHub)"},
				{"Homepage URL", publicURL},
				{"Enable Device Flow", "ticked"},
				{"Webhook: Active", "unticked"},
				{"Repository permissions", "Contents: read-only; Pull requests: read-only (Metadata: read-only comes with them)"},
				{"Organization permissions", "Members: read-only"},
			},
			Note: "No client secret is needed. Install the app on the organizations or repositories to label. " + then,
		}
	case "gitea":
		return AppSpec{
			Kind: kind, App: "an OAuth2 application", Page: url + "/user/settings/applications",
			Fields: []AppField{
				{"Application name", "Pullabel Annotate"},
				{"Redirect URIs", callback},
				{"Confidential client", "unchecked"},
			},
			Note: then,
		}
	case "forgejo":
		return AppSpec{
			Kind: kind, NoApp: true,
			Note: "Forgejo needs no app: its app sign-ins can't be limited to reading, so people sign in with a personal access token that only reads, made at " +
				url + "/user/settings/applications. Add the forge to Pullabel with --token-login.",
		}
	}
	return AppSpec{
		Kind: kind, App: "an OAuth application", Page: url + "/-/user_settings/applications",
		Fields: []AppField{
			{"Name", "Pullabel Annotate"},
			{"Redirect URI", callback},
			{"Confidential", "unchecked"},
			{"Scopes", "read_api"},
		},
		Note: "Or create it under a group (Settings > Applications) to share it. " + then,
	}
}

// String is the app in words, for people and the agents relaying them.
func (s AppSpec) String() string {
	if s.NoApp {
		return s.Note + "\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Create %s at %s with:\n", s.App, s.Page)
	for _, f := range s.Fields {
		fmt.Fprintf(&b, "  %s: %s\n", f.Name, f.Value)
	}
	b.WriteString(s.Note + "\n")
	return b.String()
}
