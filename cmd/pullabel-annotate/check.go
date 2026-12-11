package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// checkResult is one line of check's report.
type checkResult struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warn, fail or skip
	Detail string `json:"detail"`
}

// checkTimeout bounds each network check, so check never hangs.
const checkTimeout = 5 * time.Second

// runCheck says whether the settings will work, before anyone signs in: it
// reads them as the server does and asks the database and the forge, but
// changes nothing. It reports one line per check (--json: as data) and
// returns false if any failed.
func runCheck(getenv func(string) string, args []string, out io.Writer) bool {
	asJSON := false
	for _, a := range args {
		if a == "--json" {
			asJSON = true
		}
	}
	results := checks(getenv)
	ok := true
	for _, r := range results {
		if r.Status == "fail" {
			ok = false
		}
	}
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		enc.Encode(struct {
			OK     bool          `json:"ok"`
			Checks []checkResult `json:"checks"`
		}{ok, results})
		return ok
	}
	for _, r := range results {
		fmt.Fprintf(out, "%-4s %s: %s\n", r.Status, r.Name, r.Detail)
	}
	return ok
}

func checks(getenv func(string) string) []checkResult {
	cfg, err := config.Load(getenv)
	if err != nil {
		return []checkResult{
			{"settings", "fail", err.Error()},
			{"database", "skip", "the settings don't load"},
			{"forge", "skip", "the settings don't load"},
			{"app", "skip", "the settings don't load"},
		}
	}
	mode := "for a team at " + cfg.PublicURL
	if cfg.Local {
		mode = "on this machine only, at " + cfg.PublicURL
	}
	results := []checkResult{{"settings", "ok", cfg.Forge + " at " + cfg.ForgeURL + ", " + mode}}

	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	switch detail, err := store.Check(ctx, cfg.DatabaseURL); {
	case err != nil && cfg.DataDir != "" && strings.Contains(err.Error(), "directory"):
		// The default SQLite directory is made at first start.
		results = append(results, checkResult{"database", "ok", "SQLite in " + cfg.DataDir + " (created at first start)"})
	case err != nil:
		results = append(results, checkResult{"database", "fail", err.Error()})
	default:
		results = append(results, checkResult{"database", "ok", detail})
	}

	client := &http.Client{
		Timeout: checkTimeout,
		// Look at the forge's answer itself, not where it sends us.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	results = append(results, checkForge(client, cfg))
	results = append(results, checkApp(client, cfg))

	if cfg.PlainHTTPAcrossNetwork() {
		results = append(results, checkResult{"public-url", "warn",
			"plain HTTP to " + cfg.PublicURL + ": sign-in tokens and session cookies cross the network unencrypted; serve it over HTTPS"})
	}
	var byName []string
	for _, a := range cfg.Admins {
		if !strings.HasPrefix(a, "id:") {
			byName = append(byName, a)
		}
	}
	if len(byName) > 0 {
		results = append(results, checkResult{"admins", "warn",
			"matched by username (" + strings.Join(byName, ", ") + "), which someone else could take after a rename; prefer id:<forge user ID>"})
	}
	return results
}

// checkForge asks whether the forge's API answers at all.
func checkForge(client *http.Client, cfg config.Config) checkResult {
	res, err := client.Get(cfg.ForgeAPIURL)
	if err != nil {
		return checkResult{"forge", "fail", fmt.Sprintf("%s doesn't answer: %v", cfg.ForgeAPIURL, err)}
	}
	res.Body.Close()
	if res.StatusCode >= 500 {
		return checkResult{"forge", "fail", fmt.Sprintf("%s answered %s", cfg.ForgeAPIURL, res.Status)}
	}
	return checkResult{"forge", "ok", cfg.ForgeAPIURL + " answers"}
}

// checkApp asks the forge, without signing in, whether it knows the app.
func checkApp(client *http.Client, cfg config.Config) checkResult {
	if cfg.ForgeClientID == "" {
		return checkResult{"app", "skip", "no app: people sign in with personal access tokens"}
	}
	callback := cfg.PublicURL + "/callback"
	switch cfg.Forge {
	case "github":
		ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
		defer cancel()
		_, err := forge.NewGitHubDevice(cfg.ForgeURL, cfg.ForgeClientID, client).Start(ctx)
		var refused forge.ErrOAuth
		switch {
		case err == nil:
			return checkResult{"app", "ok", "the GitHub App " + cfg.ForgeClientID + " signs people in with device flow"}
		case errors.As(err, &refused) && refused.Code == "device_flow_disabled":
			return checkResult{"app", "fail", "the GitHub App " + cfg.ForgeClientID + " needs Enable Device Flow ticked"}
		default:
			return checkResult{"app", "fail", fmt.Sprintf("GitHub refused client ID %s: %v", cfg.ForgeClientID, err)}
		}
	case "gitlab", "gitea", "forgejo":
		path := "/oauth/authorize"
		if cfg.Forge != "gitlab" {
			path = "/login/oauth/authorize"
		}
		q := url.Values{
			"client_id": {cfg.ForgeClientID}, "redirect_uri": {callback}, "response_type": {"code"},
			"state": {"check"}, "code_challenge": {"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"}, "code_challenge_method": {"S256"},
		}
		if cfg.Forge == "gitlab" {
			q.Set("scope", "read_api")
		}
		res, err := client.Get(cfg.ForgeURL + path + "?" + q.Encode())
		if err != nil {
			return checkResult{"app", "fail", fmt.Sprintf("couldn't ask the forge about the app: %v", err)}
		}
		res.Body.Close()
		switch {
		case res.StatusCode >= 300 && res.StatusCode < 400:
			return checkResult{"app", "ok", "the forge knows client ID " + cfg.ForgeClientID}
		case res.StatusCode == http.StatusUnauthorized:
			return checkResult{"app", "fail", "the forge doesn't know client ID " + cfg.ForgeClientID + ": copy the application's ID again"}
		case res.StatusCode == http.StatusBadRequest:
			return checkResult{"app", "fail", "the forge refused the app's redirect: its redirect URI must be " + callback}
		}
		return checkResult{"app", "skip", fmt.Sprintf("couldn't tell whether the forge knows client ID %s (it answered %s)", cfg.ForgeClientID, res.Status)}
	}
	return checkResult{"app", "skip", "not checked"}
}
