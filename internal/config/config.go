// Package config loads Pullabel Annotate settings from environment variables.
package config

import (
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	// Forge is "gitlab" (the default), "github", "gitea" or "forgejo". One
	// forge per server.
	Forge    string
	ForgeURL string
	// ForgeAPIURL is where the forge's REST API is: FORGE_URL/api/v4 on
	// GitLab, api.github.com for GitHub.com, FORGE_URL/api/v3 for GitHub
	// Enterprise Server, FORGE_URL/api/v1 for Gitea and Forgejo.
	ForgeAPIURL   string
	ForgeClientID string
	PublicURL     string
	DatabaseURL   string
	ListenAddr    string
	AllowedGroups []string
	AllowAll      bool
	Admins        []string
	// AllowTokenLogin lets people sign in by pasting a read_api personal access
	// token instead of using the OAuth app. Off by default.
	AllowTokenLogin bool
	// Local is true when no PUBLIC_URL is set: Pullabel runs for one person
	// on their own machine, on localhost only.
	Local bool
	// DataDir is where the default SQLite database lives (PULLABEL_DATA, or
	// ~/.pullabel), when DATABASE_URL isn't set.
	DataDir string
	// TLSCertFile and TLSKeyFile make Pullabel serve HTTPS itself, with
	// this certificate and key (PEM). Both or neither.
	TLSCertFile string
	TLSKeyFile  string
	// SessionTTL is how long a sign-in lasts. Groups and admin rights are
	// read at sign-in, so it's also how long a change to them can take to
	// count. SESSION_TTL, 12h by default.
	SessionTTL time.Duration
	// LogFormat is text (the default, for people) or json (for log
	// collectors). LOG_FORMAT.
	LogFormat string
}

const (
	DefaultSessionTTL = 12 * time.Hour
	minSessionTTL     = 5 * time.Minute
	maxSessionTTL     = 30 * 24 * time.Hour
)

// Load reads configuration through getenv (os.Getenv in production).
func Load(getenv func(string) string) (Config, error) {
	get := func(k string) string { return strings.TrimSpace(getenv(k)) }

	var allowToken bool
	switch strings.ToLower(get("ALLOW_TOKEN_LOGIN")) {
	case "", "false", "0":
	case "true", "1":
		allowToken = true
	default:
		return Config{}, fmt.Errorf("ALLOW_TOKEN_LOGIN must be true or false, got %q", get("ALLOW_TOKEN_LOGIN"))
	}

	forge := strings.ToLower(get("FORGE"))
	switch forge {
	case "":
		forge = "gitlab"
	case "gitlab", "github", "gitea", "forgejo":
	default:
		return Config{}, fmt.Errorf("FORGE must be gitlab, github, gitea or forgejo, got %q", get("FORGE"))
	}
	// Forgejo's OAuth tokens can do anything the account can, so Pullabel
	// takes only read-only personal access tokens there.
	if forge == "forgejo" {
		if !allowToken {
			return Config{}, fmt.Errorf("FORGE=forgejo signs in with personal access tokens only: set ALLOW_TOKEN_LOGIN=true")
		}
		if get("FORGE_CLIENT_ID") != "" {
			return Config{}, fmt.Errorf("FORGE=forgejo can't use an OAuth app, whose tokens can't be limited to reading: leave FORGE_CLIENT_ID unset")
		}
	}
	forgeURL := get("FORGE_URL")
	if forgeURL == "" && forge == "github" {
		forgeURL = "https://github.com"
	}

	local := get("PUBLIC_URL") == ""
	for _, k := range []string{"FORGE_URL", "FORGE_CLIENT_ID", "ALLOWED_GROUPS"} {
		if k == "FORGE_CLIENT_ID" && allowToken {
			continue // token login works without an OAuth app
		}
		if k == "FORGE_URL" {
			if forgeURL == "" {
				return Config{}, fmt.Errorf("%s is required", k)
			}
			continue
		}
		if k == "ALLOWED_GROUPS" && local {
			continue // only this machine can reach a local instance
		}
		if get(k) == "" {
			return Config{}, fmt.Errorf("%s is required", k)
		}
	}

	c := Config{
		Forge:         forge,
		ForgeURL:      strings.TrimRight(forgeURL, "/"),
		ForgeClientID: get("FORGE_CLIENT_ID"),
		PublicURL:     strings.TrimRight(get("PUBLIC_URL"), "/"),
		DatabaseURL:   get("DATABASE_URL"),
		ListenAddr:    get("LISTEN_ADDR"),
		Admins:        splitList(get("ADMINS")),

		AllowTokenLogin: allowToken,
		TLSCertFile:     get("TLS_CERT_FILE"),
		TLSKeyFile:      get("TLS_KEY_FILE"),
	}
	for _, a := range c.Admins {
		if rest, ok := strings.CutPrefix(a, "id:"); ok {
			if n, err := strconv.ParseInt(rest, 10, 64); err != nil || n <= 0 {
				return Config{}, fmt.Errorf("ADMINS: %q must be id: and a forge user ID, such as id:1234", a)
			}
		}
	}
	switch c.LogFormat = strings.ToLower(get("LOG_FORMAT")); c.LogFormat {
	case "":
		c.LogFormat = "text"
	case "text", "json":
	default:
		return Config{}, fmt.Errorf("LOG_FORMAT must be text or json, got %q", get("LOG_FORMAT"))
	}
	c.SessionTTL = DefaultSessionTTL
	if v := get("SESSION_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < minSessionTTL || d > maxSessionTTL {
			return Config{}, fmt.Errorf("SESSION_TTL must be a duration between 5m and 720h, such as 8h or 30m, got %q", v)
		}
		c.SessionTTL = d
	}
	if (c.TLSCertFile == "") != (c.TLSKeyFile == "") {
		return Config{}, fmt.Errorf("TLS_CERT_FILE and TLS_KEY_FILE go together: set both, or neither")
	}
	if c.TLSCertFile != "" && !strings.HasPrefix(strings.ToLower(c.PublicURL), "https://") {
		return Config{}, fmt.Errorf("TLS_CERT_FILE makes Pullabel serve HTTPS, so PUBLIC_URL must be the https:// address people open, got %q", c.PublicURL)
	}
	if c.ListenAddr == "" {
		c.ListenAddr = ":8080"
		if local {
			c.ListenAddr = "127.0.0.1:8080"
		}
	}
	if local {
		_, port, err := net.SplitHostPort(c.ListenAddr)
		if err != nil {
			return Config{}, fmt.Errorf("LISTEN_ADDR must be host:port or :port, got %q", c.ListenAddr)
		}
		c.Local = true
		c.PublicURL = "http://localhost:" + port
	}
	if c.DatabaseURL == "" {
		c.DataDir = get("PULLABEL_DATA")
		if c.DataDir == "" && get("HOME") != "" {
			c.DataDir = filepath.Join(get("HOME"), ".pullabel")
		}
		if c.DataDir == "" {
			return Config{}, fmt.Errorf("DATABASE_URL is required (or PULLABEL_DATA, a directory for a SQLite database)")
		}
		c.DatabaseURL = "sqlite://" + filepath.Join(c.DataDir, "pullabel-"+forge+".db")
	}

	if err := checkURL("FORGE_URL", c.ForgeURL); err != nil {
		return Config{}, err
	}
	c.ForgeAPIURL = c.ForgeURL + "/api/v4"
	if forge == "gitea" || forge == "forgejo" {
		c.ForgeAPIURL = c.ForgeURL + "/api/v1"
	}
	if forge == "github" {
		c.ForgeAPIURL = c.ForgeURL + "/api/v3"
		if fu, _ := url.Parse(c.ForgeURL); strings.EqualFold(fu.Host, "github.com") {
			c.ForgeAPIURL = "https://api.github.com"
		}
	}
	if err := checkURL("PUBLIC_URL", c.PublicURL); err != nil {
		return Config{}, err
	}
	u, _ := url.Parse(c.PublicURL)
	if u.Path != "" {
		return Config{}, fmt.Errorf("PUBLIC_URL must not have a path, got %q", c.PublicURL)
	}
	// Browsers send Origin in this canonical form, and the origin guard compares exactly.
	host := strings.ToLower(u.Host)
	if (u.Scheme == "https" && strings.HasSuffix(host, ":443")) || (u.Scheme == "http" && strings.HasSuffix(host, ":80")) {
		host = host[:strings.LastIndex(host, ":")]
	}
	c.PublicURL = strings.ToLower(u.Scheme) + "://" + host

	if get("ALLOWED_GROUPS") == "*" || (local && get("ALLOWED_GROUPS") == "") {
		c.AllowAll = true
	} else {
		c.AllowedGroups = splitList(get("ALLOWED_GROUPS"))
	}
	return c, nil
}

// GroupsInherit reports whether members of a group also belong to its
// subgroups: true on GitLab; on GitHub, Gitea and Forgejo an organization
// member isn't on every team.
func (c Config) GroupsInherit() bool { return c.Forge == "gitlab" }

// SecureCookies reports whether session cookies need the Secure flag.
func (c Config) SecureCookies() bool {
	return strings.HasPrefix(c.PublicURL, "https://")
}

// PlainHTTPAcrossNetwork reports a PUBLIC_URL that's http:// on a host other
// than this machine: sign-in tokens and session cookies then cross the
// network unencrypted.
func (c Config) PlainHTTPAcrossNetwork() bool {
	u, err := url.Parse(c.PublicURL)
	if err != nil || u.Scheme != "http" {
		return false
	}
	switch h := u.Hostname(); h {
	case "localhost", "127.0.0.1", "::1":
		return false
	}
	return true
}

func checkURL(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s must be an http(s) URL, got %q", name, raw)
	}
	return nil
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
