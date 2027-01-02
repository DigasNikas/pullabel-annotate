package forge

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Conn is a connection to one forge: where it is, how people sign in, who may
// sign in, and who the admins are. Two can point at the same address and share
// nothing. It holds no secrets: no forge needs one.
type Conn struct {
	ID string `json:"-"`
	// Slug is the first part of the forge's address in Pullabel, as in
	// /acme/datasets.
	Slug string `json:"slug"`
	Name string `json:"name"`
	// Kind is gitlab, github, gitea or forgejo.
	Kind string `json:"kind"`
	URL  string `json:"url"`
	// ClientID is the sign-in app's. Without one, people sign in with
	// personal access tokens only.
	ClientID string `json:"client_id"`
	// TokenLogin lets people sign in by pasting a read-only personal access
	// token instead of using the app.
	TokenLogin    bool     `json:"token_login"`
	AllowedGroups []string `json:"allowed_groups"` // ["*"]: anyone with an account on the forge
	Admins        []string `json:"admins"`         // "id:1234" or a username
}

var (
	slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,38}[a-z0-9]$`)
	// reservedSlugs are addresses Pullabel uses itself.
	reservedSlugs = []string{"admin", "api", "assets", "callback", "healthz", "readyz"}
)

// Normalize returns c the way it's stored: trimmed, with the kind and the
// URL's scheme and host in lower case, no slash at the end of the URL, and
// GitHub.com as the address of a GitHub connection that has none.
func (c Conn) Normalize() Conn {
	c.Slug = strings.TrimSpace(c.Slug)
	c.Name = strings.TrimSpace(c.Name)
	c.Kind = strings.ToLower(strings.TrimSpace(c.Kind))
	c.ClientID = strings.TrimSpace(c.ClientID)
	c.URL = strings.TrimRight(strings.TrimSpace(c.URL), "/")
	if c.URL == "" && c.Kind == "github" {
		c.URL = "https://github.com"
	}
	if u, err := url.Parse(c.URL); err == nil && u.Host != "" {
		u.Host = strings.ToLower(u.Host) // Parse did the scheme
		c.URL = u.String()
	}
	c.AllowedGroups = trimList(c.AllowedGroups)
	c.Admins = trimList(c.Admins)
	return c
}

// CheckKind says whether Pullabel can connect to this kind of forge.
func CheckKind(kind string) error {
	switch kind {
	case "gitlab", "github", "gitea", "forgejo":
		return nil
	}
	return fmt.Errorf("--kind must be gitlab, github, gitea or forgejo, got %q", kind)
}

// CheckURL says whether this can be a forge's address. It never repeats it: it
// may have a password or token in it.
func CheckURL(address string) error {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return errors.New("--url must be the forge's http:// or https:// address, such as https://gitlab.example.com")
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return errors.New("--url must be the forge's address alone, without a username, password, query or fragment")
	}
	return nil
}

// Validate says what's wrong with a normalized connection, naming the field by
// its flag.
func (c Conn) Validate() error {
	if !slugPattern.MatchString(c.Slug) {
		return fmt.Errorf("slug must be 2 to 40 lowercase letters, digits and dashes, starting and ending with a letter or digit, got %q", c.Slug)
	}
	if slices.Contains(reservedSlugs, c.Slug) {
		return fmt.Errorf("slug can't be %q: Pullabel uses that address itself", c.Slug)
	}
	if c.Name == "" {
		return errors.New("--name is required")
	}
	if err := CheckKind(c.Kind); err != nil {
		return err
	}
	if err := CheckURL(c.URL); err != nil {
		return err
	}
	// Forgejo's OAuth tokens can do anything the account can, so Pullabel
	// takes only read-only personal access tokens there.
	if c.Kind == "forgejo" {
		if !c.TokenLogin {
			return errors.New("--token-login is required with Forgejo, where people sign in with personal access tokens only")
		}
		if c.ClientID != "" {
			return errors.New("--client-id can't be used with Forgejo: its apps' tokens can't be limited to reading")
		}
	}
	if c.ClientID == "" && !c.TokenLogin {
		return errors.New("--client-id or --token-login is required: an app to sign in with, or personal access tokens")
	}
	if len(c.AllowedGroups) == 0 {
		return errors.New("--allowed-groups is required: groups on the forge, or * for anyone with an account there")
	}
	if slices.Contains(c.AllowedGroups, "*") && !c.AllowsEveryone() {
		return errors.New("--allowed-groups must be * alone or a list of groups, not both")
	}
	if err := checkQuotes("--allowed-groups", c.AllowedGroups); err != nil {
		return err
	}
	if err := checkQuotes("--admins", c.Admins); err != nil {
		return err
	}
	for _, a := range c.Admins {
		if rest, ok := strings.CutPrefix(a, "id:"); ok {
			if n, err := strconv.ParseInt(rest, 10, 64); err != nil || n <= 0 {
				return fmt.Errorf("--admins: %q must be id: and a forge user ID, such as id:1234", a)
			}
		}
	}
	return nil
}

// checkQuotes refuses quotes in a list of groups or people. The Windows command
// prompt passes single ones along, and no forge has any in a name: nobody would
// match, without a word about why.
func checkQuotes(flag string, list []string) error {
	for _, s := range list {
		if strings.ContainsAny(s, `'"`) {
			return fmt.Errorf("%s can't have quotes in it, got %s (in the Windows command prompt, use double ones or none)", flag, s)
		}
	}
	return nil
}

// APIURL is where the forge's REST API is.
func (c Conn) APIURL() string {
	switch c.Kind {
	case "github":
		if u, err := url.Parse(c.URL); err == nil && strings.EqualFold(u.Host, "github.com") {
			return "https://api.github.com"
		}
		return c.URL + "/api/v3" // GitHub Enterprise Server
	case "gitea", "forgejo":
		return c.URL + "/api/v1"
	}
	return c.URL + "/api/v4"
}

// AllowsEveryone reports whether anyone with an account on the forge may sign in.
func (c Conn) AllowsEveryone() bool { return slices.Equal(c.AllowedGroups, []string{"*"}) }

// GroupsInherit reports whether members of a group also belong to its
// subgroups: true on GitLab; on GitHub, Gitea and Forgejo an organization
// member isn't on every team.
func (c Conn) GroupsInherit() bool { return c.Kind == "gitlab" }

// Identity returns the client that asks this forge who a token belongs to.
func (c Conn) Identity() IdentityProvider {
	switch c.Kind {
	case "github":
		return NewGitHub(c.APIURL(), nil)
	case "gitea", "forgejo":
		return NewGitea(c.APIURL(), c.Kind == "forgejo", nil)
	}
	return NewGitLab(c.URL, nil)
}

// trimList trims each entry and leaves out the empty ones, in a new list.
func trimList(list []string) []string {
	var out []string
	for _, s := range list {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}
