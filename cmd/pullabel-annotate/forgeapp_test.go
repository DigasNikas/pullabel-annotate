package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func field(s appSpec, name string) string {
	for _, f := range s.Fields {
		if f.Name == name {
			return f.Value
		}
	}
	return ""
}

func TestForgeAppPerForge(t *testing.T) {
	gl := forgeApp("gitlab", "https://gitlab.example.com", "https://pullabel.example.com")
	if gl.Page != "https://gitlab.example.com/-/user_settings/applications" || field(gl, "Redirect URI") != "https://pullabel.example.com/callback" ||
		field(gl, "Confidential") != "unchecked" || field(gl, "Scopes") != "read_api" {
		t.Errorf("gitlab = %+v", gl)
	}
	gh := forgeApp("github", "", "https://pullabel.example.com")
	if gh.Page != "https://github.com/settings/apps/new" || field(gh, "Enable Device Flow") != "ticked" || field(gh, "Webhook: Active") != "unticked" ||
		!strings.Contains(field(gh, "Repository permissions"), "Pull requests: read-only") || !strings.Contains(field(gh, "Organization permissions"), "Members: read-only") {
		t.Errorf("github = %+v", gh)
	}
	gt := forgeApp("gitea", "https://gitea.example.com", "")
	if gt.Page != "https://gitea.example.com/user/settings/applications" || field(gt, "Redirect URIs") != "http://localhost:8080/callback" ||
		field(gt, "Confidential client") != "unchecked" {
		t.Errorf("gitea = %+v", gt)
	}
	fj := forgeApp("forgejo", "https://codeberg.org", "")
	if !fj.NoApp || len(fj.Fields) != 0 || !strings.Contains(fj.Note, "personal access token") {
		t.Errorf("forgejo = %+v", fj)
	}
}

// forge-app reads .env, as init wrote it; flags override it.
func TestForgeAppCommand(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".env"), []byte("FORGE=gitea\nFORGE_URL=https://gitea.acme.com\nPUBLIC_URL=https://pl.acme.com\n"), 0o600)
	getenv := func(k string) string { return "" }

	var out bytes.Buffer
	if err := runForgeApp(filepath.Join(dir, ".env"), getenv, nil, &out); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"https://gitea.acme.com/user/settings/applications", "https://pl.acme.com/callback", "--client-id"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("output lacks %q:\n%s", s, out.String())
		}
	}

	out.Reset()
	if err := runForgeApp(filepath.Join(dir, ".env"), getenv, []string{"--forge", "gitlab", "--forge-url=https://gl.acme.com", "--json"}, &out); err != nil {
		t.Fatal(err)
	}
	var s appSpec
	if err := json.Unmarshal(out.Bytes(), &s); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out.String())
	}
	if s.Forge != "gitlab" || s.Page != "https://gl.acme.com/-/user_settings/applications" || field(s, "Redirect URI") != "https://pl.acme.com/callback" {
		t.Errorf("json = %+v", s)
	}
	if err := runForgeApp(filepath.Join(dir, ".env"), getenv, []string{"--forge", "bitbucket"}, &out); err == nil {
		t.Error("an unknown forge must be refused")
	}
}
