// Package config loads Pullabel Annotate settings from environment variables.
package config

import (
	"fmt"
	"net/url"
	"strings"
)

type Config struct {
	ForgeURL      string
	ForgeClientID string
	PublicURL     string
	DatabaseURL   string
	ListenAddr    string
	AllowedGroups []string
	AllowAll      bool
	Admins        []string
}

// Load reads configuration through getenv (os.Getenv in production).
func Load(getenv func(string) string) (Config, error) {
	get := func(k string) string { return strings.TrimSpace(getenv(k)) }

	for _, k := range []string{"FORGE_URL", "FORGE_CLIENT_ID", "ALLOWED_GROUPS", "DATABASE_URL", "PUBLIC_URL"} {
		if get(k) == "" {
			return Config{}, fmt.Errorf("%s is required", k)
		}
	}

	c := Config{
		ForgeURL:      strings.TrimRight(get("FORGE_URL"), "/"),
		ForgeClientID: get("FORGE_CLIENT_ID"),
		PublicURL:     strings.TrimRight(get("PUBLIC_URL"), "/"),
		DatabaseURL:   get("DATABASE_URL"),
		ListenAddr:    get("LISTEN_ADDR"),
		Admins:        splitList(get("ADMINS")),
	}
	if c.ListenAddr == "" {
		c.ListenAddr = ":8080"
	}

	if err := checkURL("FORGE_URL", c.ForgeURL); err != nil {
		return Config{}, err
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

	if get("ALLOWED_GROUPS") == "*" {
		c.AllowAll = true
	} else {
		c.AllowedGroups = splitList(get("ALLOWED_GROUPS"))
	}
	return c, nil
}

// SecureCookies reports whether session cookies need the Secure flag.
func (c Config) SecureCookies() bool {
	return strings.HasPrefix(c.PublicURL, "https://")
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
