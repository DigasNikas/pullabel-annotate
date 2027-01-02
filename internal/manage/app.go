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
// agent setting Pullabel up can relay it word for word, and the admin page too.
type AppSpec struct {
	Kind   string     `json:"kind"`
	NoApp  bool       `json:"no_app,omitempty"`
	App    string     `json:"app,omitempty"` // what the forge calls it, with its article
	Page   string     `json:"page,omitempty"`
	Fields []AppField `json:"fields,omitempty"`
	Note   string     `json:"note,omitempty"` // what else there is to know
}

// publicForges are where AppFor sends people who give no address.
var publicForges = map[string]string{
	"gitlab": "https://gitlab.com", "github": "https://github.com", "gitea": "https://gitea.com", "forgejo": "https://codeberg.org",
}

// AppFor is the app to create on a forge of this kind, for the Pullabel that
// people open at publicURL. Without a url, it's for the kind's public forge.
func AppFor(kind, url, publicURL string) (AppSpec, error) {
	c := forge.Conn{Kind: kind, URL: url}.Normalize()
	if c.URL == "" {
		c.URL = publicForges[c.Kind]
	}
	if err := askable(c); err != nil {
		return AppSpec{}, err
	}
	callback := publicURL + "/callback"
	switch c.Kind {
	case "github":
		return AppSpec{
			Kind: c.Kind, App: "a GitHub App", Page: c.URL + "/settings/apps/new",
			Fields: []AppField{
				{"GitHub App name", "Pullabel Annotate (any name not taken on GitHub)"},
				{"Homepage URL", publicURL},
				{"Enable Device Flow", "ticked"},
				{"Webhook: Active", "unticked"},
				{"Repository permissions", "Contents: read-only; Pull requests: read-only (Metadata: read-only comes with them)"},
				{"Organization permissions", "Members: read-only"},
			},
			Note: "No client secret is needed. Install the app on the organizations or repositories to label.",
		}, nil
	case "gitea":
		return AppSpec{
			Kind: c.Kind, App: "an OAuth2 application", Page: c.URL + "/user/settings/applications",
			Fields: []AppField{
				{"Application name", "Pullabel Annotate"},
				{"Redirect URIs", callback},
				{"Confidential client", "unchecked"},
			},
		}, nil
	case "forgejo":
		return AppSpec{
			Kind: c.Kind, NoApp: true,
			Note: "Forgejo needs no app: its app sign-ins can't be limited to reading, so people sign in with a personal access token that only reads, made at " +
				c.URL + "/user/settings/applications.",
		}, nil
	}
	return AppSpec{
		Kind: c.Kind, App: "an OAuth application", Page: c.URL + "/-/user_settings/applications",
		Fields: []AppField{
			{"Name", "Pullabel Annotate"},
			{"Redirect URI", callback},
			{"Confidential", "unchecked"},
			{"Scopes", "read_api"},
		},
		Note: "Or create it under a group (Settings > Applications) to share it.",
	}, nil
}

// String is the app in words, for people at a command line and the agents
// relaying them. It ends with the command's options for what comes next.
func (s AppSpec) String() string {
	next := "Add the forge to Pullabel with --token-login."
	var b strings.Builder
	if !s.NoApp {
		next = "Then add the forge to Pullabel with the app's client ID (--client-id)."
		fmt.Fprintf(&b, "Create %s at %s with:\n", s.App, s.Page)
		for _, f := range s.Fields {
			fmt.Fprintf(&b, "  %s: %s\n", f.Name, f.Value)
		}
	}
	b.WriteString(strings.TrimSpace(s.Note+" "+next) + "\n")
	return b.String()
}
