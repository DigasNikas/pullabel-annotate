package main

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
)

// appField is one thing to enter on the forge's form.
type appField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// appSpec says how to create the forge app Pullabel signs people in with:
// the page to open and what to enter there. It's what a person does in their
// own browser, so an agent setting Pullabel up can relay it word for word.
type appSpec struct {
	Forge  string     `json:"forge"`
	NoApp  bool       `json:"no_app,omitempty"`
	Kind   string     `json:"kind,omitempty"` // what the forge calls it, with its article
	Page   string     `json:"page,omitempty"`
	Fields []appField `json:"fields,omitempty"`
	Note   string     `json:"note,omitempty"` // what to do after, or instead
}

// forgeApp is the app for a forge at forgeURL (empty for github.com), for
// Pullabel at publicURL (empty: on this machine, http://localhost:8080).
func forgeApp(forge, forgeURL, publicURL string) appSpec {
	forgeURL = strings.TrimRight(forgeURL, "/")
	if forgeURL == "" && forge == "github" {
		forgeURL = "https://github.com"
	}
	public := strings.TrimRight(publicURL, "/")
	if public == "" {
		public = "http://localhost:8080"
	}
	callback := public + "/callback"
	const then = "Then give Pullabel the app's client ID: init --client-id <ID>, or FORGE_CLIENT_ID in .env."
	switch forge {
	case "github":
		return appSpec{
			Forge: forge, Kind: "a GitHub App", Page: forgeURL + "/settings/apps/new",
			Fields: []appField{
				{"GitHub App name", "Pullabel Annotate (any name not taken on GitHub)"},
				{"Homepage URL", public},
				{"Enable Device Flow", "ticked"},
				{"Webhook: Active", "unticked"},
				{"Repository permissions", "Contents: read-only; Pull requests: read-only (Metadata: read-only comes with them)"},
				{"Organization permissions", "Members: read-only"},
			},
			Note: "No client secret is needed. Install the app on the organizations or repositories to label. " + then,
		}
	case "gitea":
		return appSpec{
			Forge: forge, Kind: "an OAuth2 application", Page: forgeURL + "/user/settings/applications",
			Fields: []appField{
				{"Application name", "Pullabel Annotate"},
				{"Redirect URIs", callback},
				{"Confidential client", "unchecked"},
			},
			Note: then,
		}
	case "forgejo":
		return appSpec{
			Forge: forge, NoApp: true,
			Note: "Forgejo needs no app: its app sign-ins can't be limited to reading, so people sign in with a personal access token that only reads, made at " +
				forgeURL + "/user/settings/applications. Token sign-in is on (ALLOW_TOKEN_LOGIN=true).",
		}
	}
	return appSpec{
		Forge: "gitlab", Kind: "an OAuth application", Page: forgeURL + "/-/user_settings/applications",
		Fields: []appField{
			{"Name", "Pullabel Annotate"},
			{"Redirect URI", callback},
			{"Confidential", "unchecked"},
			{"Scopes", "read_api"},
		},
		Note: "Or create it under a group (Settings > Applications) to share it. " + then,
	}
}

// text is the spec in words, for people and the agents relaying them.
func (s appSpec) text() string {
	var b strings.Builder
	if s.NoApp {
		b.WriteString(s.Note + "\n")
		return b.String()
	}
	fmt.Fprintf(&b, "Create %s at %s with:\n", s.Kind, s.Page)
	for _, f := range s.Fields {
		fmt.Fprintf(&b, "  %s: %s\n", f.Name, f.Value)
	}
	b.WriteString(s.Note + "\n")
	return b.String()
}

// runForgeApp prints the app to create: from flags (--forge, --forge-url,
// --public-url), else from the environment and envPath as init wrote it.
// --json prints it as data.
func runForgeApp(envPath string, getenv func(string) string, args []string, out io.Writer) error {
	get, err := config.WithEnvFile(envPath, getenv)
	if err != nil {
		return err
	}
	forge, forgeURL, publicURL := get("FORGE"), get("FORGE_URL"), get("PUBLIC_URL")
	asJSON := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--json" {
			asJSON = true
			continue
		}
		name, value, ok := strings.Cut(strings.TrimPrefix(a, "--"), "=")
		if !strings.HasPrefix(a, "--") || !slices.Contains([]string{"forge", "forge-url", "public-url"}, name) {
			return fmt.Errorf("forge-app: unknown option %q", a)
		}
		if !ok {
			if i+1 >= len(args) {
				return fmt.Errorf("forge-app: --%s needs a value", name)
			}
			i++
			value = args[i]
		}
		switch name {
		case "forge":
			forge = value
		case "forge-url":
			forgeURL = value
		case "public-url":
			publicURL = value
		}
	}
	if forge == "" {
		forge = "gitlab"
	}
	known := false
	for _, f := range forges {
		if f.name == forge {
			known = true
			if forgeURL == "" {
				forgeURL = f.url
			}
		}
	}
	if !known {
		return fmt.Errorf("forge-app: %q isn't a forge Pullabel knows: gitlab, github, gitea or forgejo", forge)
	}
	s := forgeApp(forge, forgeURL, publicURL)
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(s)
	}
	_, err = io.WriteString(out, s.text())
	return err
}
