package config

import (
	"reflect"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func validEnv() map[string]string {
	return map[string]string{
		"FORGE_URL":       "https://gitlab.example.com/",
		"FORGE_CLIENT_ID": "abc123",
		"ALLOWED_GROUPS":  " acme/eng , acme/ops ",
		"ADMINS":          "alice,bob",
		"DATABASE_URL":    "sqlite::memory:",
		"PUBLIC_URL":      "https://pullabel.example.com",
	}
}

func TestLoadValid(t *testing.T) {
	c, err := Load(env(validEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.AllowedGroups, []string{"acme/eng", "acme/ops"}) {
		t.Errorf("AllowedGroups = %q", c.AllowedGroups)
	}
	if !reflect.DeepEqual(c.Admins, []string{"alice", "bob"}) {
		t.Errorf("Admins = %q", c.Admins)
	}
	if c.ListenAddr != ":8080" {
		t.Errorf("ListenAddr = %q", c.ListenAddr)
	}
	if c.ForgeURL != "https://gitlab.example.com" {
		t.Errorf("ForgeURL = %q", c.ForgeURL)
	}
	if c.AllowAll {
		t.Error("AllowAll should be false")
	}
}

func TestLoadAllowAll(t *testing.T) {
	e := validEnv()
	e["ALLOWED_GROUPS"] = "*"
	c, err := Load(env(e))
	if err != nil {
		t.Fatal(err)
	}
	if !c.AllowAll || len(c.AllowedGroups) != 0 {
		t.Errorf("AllowAll=%v AllowedGroups=%q", c.AllowAll, c.AllowedGroups)
	}
}

func TestLoadMissingRequired(t *testing.T) {
	for _, k := range []string{"FORGE_URL", "FORGE_CLIENT_ID", "ALLOWED_GROUPS", "DATABASE_URL", "PUBLIC_URL"} {
		t.Run(k, func(t *testing.T) {
			e := validEnv()
			delete(e, k)
			_, err := Load(env(e))
			if err == nil || !strings.Contains(err.Error(), k) {
				t.Fatalf("want error naming %s, got %v", k, err)
			}
		})
	}
}

func TestLoadRejectsBadURLs(t *testing.T) {
	cases := map[string]string{
		"FORGE_URL":  "gitlab.com",
		"PUBLIC_URL": "https://x/path",
	}
	for k, v := range cases {
		t.Run(k, func(t *testing.T) {
			e := validEnv()
			e[k] = v
			_, err := Load(env(e))
			if err == nil || !strings.Contains(err.Error(), k) {
				t.Fatalf("want error naming %s, got %v", k, err)
			}
		})
	}
}

func TestLoadTokenLogin(t *testing.T) {
	e := validEnv()
	delete(e, "FORGE_CLIENT_ID")
	e["ALLOW_TOKEN_LOGIN"] = "true"
	c, err := Load(env(e))
	if err != nil {
		t.Fatal(err)
	}
	if !c.AllowTokenLogin || c.ForgeClientID != "" {
		t.Errorf("AllowTokenLogin=%v ForgeClientID=%q", c.AllowTokenLogin, c.ForgeClientID)
	}
	if c, _ := Load(env(validEnv())); c.AllowTokenLogin {
		t.Error("token login must be off by default")
	}
	e["ALLOW_TOKEN_LOGIN"] = "yes please"
	if _, err := Load(env(e)); err == nil || !strings.Contains(err.Error(), "ALLOW_TOKEN_LOGIN") {
		t.Errorf("want error naming ALLOW_TOKEN_LOGIN, got %v", err)
	}
}

func TestLoadNormalizesPublicURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://Pullabel.Example.com:443/": "https://pullabel.example.com",
		"HTTP://localhost:80":               "http://localhost",
		"http://localhost:8080":             "http://localhost:8080",
	} {
		e := validEnv()
		e["PUBLIC_URL"] = in
		c, err := Load(env(e))
		if err != nil || c.PublicURL != want {
			t.Errorf("PUBLIC_URL %q → %q (%v), want %q", in, c.PublicURL, err, want)
		}
	}
}

func TestSecureCookies(t *testing.T) {
	e := validEnv()
	c, _ := Load(env(e))
	if !c.SecureCookies() {
		t.Error("https PUBLIC_URL should give secure cookies")
	}
	e["PUBLIC_URL"] = "http://localhost:8080"
	c, _ = Load(env(e))
	if c.SecureCookies() {
		t.Error("http PUBLIC_URL should not give secure cookies")
	}
}

func TestLoadForge(t *testing.T) {
	c, err := Load(env(validEnv()))
	if err != nil || c.Forge != "gitlab" || c.ForgeAPIURL != "https://gitlab.example.com/api/v4" || !c.GroupsInherit() {
		t.Fatalf("default forge: %+v %v", c, err)
	}

	gh := validEnv()
	gh["FORGE"] = "GitHub"
	delete(gh, "FORGE_URL")
	c, err = Load(env(gh))
	if err != nil {
		t.Fatal(err)
	}
	if c.Forge != "github" || c.ForgeURL != "https://github.com" || c.ForgeAPIURL != "https://api.github.com" || c.GroupsInherit() {
		t.Fatalf("github.com: %+v", c)
	}

	gh["FORGE_URL"] = "https://ghe.acme.com/"
	c, err = Load(env(gh))
	if err != nil || c.ForgeAPIURL != "https://ghe.acme.com/api/v3" {
		t.Fatalf("enterprise: %+v %v", c, err)
	}

	gh["ALLOW_TOKEN_LOGIN"] = "true"
	delete(gh, "FORGE_CLIENT_ID")
	if _, err := Load(env(gh)); err != nil {
		t.Fatalf("github with token sign-in only needs no app: %v", err)
	}

	bad := validEnv()
	bad["FORGE"] = "bitbucket"
	if _, err := Load(env(bad)); err == nil {
		t.Fatal("unknown forge accepted")
	}
}

func TestLoadGitea(t *testing.T) {
	e := validEnv()
	e["FORGE"] = "Gitea"
	e["FORGE_URL"] = "https://gitea.example.com/"
	c, err := Load(env(e))
	if err != nil {
		t.Fatal(err)
	}
	if c.Forge != "gitea" || c.ForgeURL != "https://gitea.example.com" || c.ForgeAPIURL != "https://gitea.example.com/api/v1" || c.GroupsInherit() {
		t.Fatalf("gitea: %+v", c)
	}

	delete(e, "FORGE_URL")
	if _, err := Load(env(e)); err == nil || !strings.Contains(err.Error(), "FORGE_URL") {
		t.Fatalf("gitea without FORGE_URL: %v", err)
	}
}

// Forgejo's OAuth tokens can't be limited to reading, so Forgejo signs in
// with personal access tokens only.
func TestLoadForgejo(t *testing.T) {
	e := validEnv()
	e["FORGE"] = "forgejo"
	e["FORGE_URL"] = "https://codeberg.org"
	if _, err := Load(env(e)); err == nil || !strings.Contains(err.Error(), "ALLOW_TOKEN_LOGIN") {
		t.Fatalf("forgejo with an OAuth app: %v", err)
	}

	e["ALLOW_TOKEN_LOGIN"] = "true"
	if _, err := Load(env(e)); err == nil || !strings.Contains(err.Error(), "FORGE_CLIENT_ID") {
		t.Fatalf("forgejo with token login and a client ID: %v", err)
	}

	delete(e, "FORGE_CLIENT_ID")
	c, err := Load(env(e))
	if err != nil {
		t.Fatal(err)
	}
	if c.Forge != "forgejo" || c.ForgeAPIURL != "https://codeberg.org/api/v1" || c.GroupsInherit() {
		t.Fatalf("forgejo: %+v", c)
	}
}
