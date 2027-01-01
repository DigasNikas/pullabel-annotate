// Package config loads Pullabel Annotate settings from environment variables.
// The forges people sign in with aren't among them: those are in the database.
package config

import (
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	PublicURL   string // where people open Pullabel, without a path or a slash at the end
	DatabaseURL string
	ListenAddr  string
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

	c := Config{
		PublicURL:   strings.TrimRight(get("PUBLIC_URL"), "/"),
		Local:       get("PUBLIC_URL") == "",
		DatabaseURL: get("DATABASE_URL"),
		ListenAddr:  get("LISTEN_ADDR"),
		TLSCertFile: get("TLS_CERT_FILE"),
		TLSKeyFile:  get("TLS_KEY_FILE"),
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
		if c.Local {
			c.ListenAddr = "127.0.0.1:8080"
		}
	}
	if c.Local {
		_, port, err := net.SplitHostPort(c.ListenAddr)
		if err != nil {
			return Config{}, fmt.Errorf("LISTEN_ADDR must be host:port or :port, got %q", c.ListenAddr)
		}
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
		c.DatabaseURL = "sqlite://" + filepath.Join(c.DataDir, "pullabel.db")
	}

	u, err := url.Parse(c.PublicURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Config{}, fmt.Errorf("PUBLIC_URL must be an http(s) URL, got %q", c.PublicURL)
	}
	if u.Path != "" {
		return Config{}, fmt.Errorf("PUBLIC_URL must not have a path, got %q", c.PublicURL)
	}
	// Browsers send Origin in this canonical form, and the origin guard compares exactly.
	host := strings.ToLower(u.Host)
	if (u.Scheme == "https" && strings.HasSuffix(host, ":443")) || (u.Scheme == "http" && strings.HasSuffix(host, ":80")) {
		host = host[:strings.LastIndex(host, ":")]
	}
	c.PublicURL = strings.ToLower(u.Scheme) + "://" + host
	return c, nil
}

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
