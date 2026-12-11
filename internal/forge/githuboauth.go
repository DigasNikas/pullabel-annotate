package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// GitHubDevice signs people in to GitHub with the device flow: GitHub shows
// them a short code to approve, and needs only the GitHub App's client ID,
// no client secret, both to hand out a token and to refresh it. GitHub's
// sign-in endpoints can't be called from a web page, so the server relays
// these calls and passes the answers straight back; it keeps nothing.
type GitHubDevice struct {
	base     string // https://github.com or the Enterprise Server address
	clientID string
	client   *http.Client
}

type DeviceCode struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

type OAuthToken struct {
	AccessToken           string `json:"access_token"`
	RefreshToken          string `json:"refresh_token,omitempty"`
	ExpiresIn             int    `json:"expires_in,omitempty"`
	RefreshTokenExpiresIn int    `json:"refresh_token_expires_in,omitempty"`
}

// ErrPending means the user hasn't approved the code yet. Interval, when
// set, is how many seconds GitHub now wants between checks.
type ErrPending struct{ Interval int }

func (e ErrPending) Error() string { return "waiting for approval" }

// ErrOAuth is a refusal from GitHub, such as an expired code. Code is
// GitHub's error code, Message its description.
type ErrOAuth struct{ Code, Message string }

func (e ErrOAuth) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

func NewGitHubDevice(forgeURL, clientID string, client *http.Client) *GitHubDevice {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &GitHubDevice{base: strings.TrimRight(forgeURL, "/"), clientID: clientID, client: client}
}

// Start asks GitHub for a code the user approves at its verification page.
func (d *GitHubDevice) Start(ctx context.Context) (DeviceCode, error) {
	var out struct {
		DeviceCode
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if err := d.post(ctx, "/login/device/code", url.Values{}, &out); err != nil {
		return DeviceCode{}, err
	}
	// GitHub refuses with a 200 and an error, e.g. device_flow_disabled.
	if out.Error != "" {
		return DeviceCode{}, ErrOAuth{Code: out.Error, Message: out.ErrorDescription}
	}
	if out.DeviceCode.DeviceCode == "" || out.UserCode == "" {
		return DeviceCode{}, errors.New("forge device code: no code in the answer")
	}
	return out.DeviceCode, nil
}

// Poll asks whether the user approved the code: a token, ErrPending, or
// ErrOAuth (expired, denied).
func (d *GitHubDevice) Poll(ctx context.Context, deviceCode string) (OAuthToken, error) {
	return d.token(ctx, url.Values{"device_code": {deviceCode}, "grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}})
}

// Refresh trades a refresh token for a new token. Tokens from the device
// flow refresh without the client secret.
func (d *GitHubDevice) Refresh(ctx context.Context, refreshToken string) (OAuthToken, error) {
	return d.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}})
}

func (d *GitHubDevice) token(ctx context.Context, form url.Values) (OAuthToken, error) {
	var out struct {
		OAuthToken
		Error       string `json:"error"`
		Description string `json:"error_description"`
		Interval    int    `json:"interval"`
	}
	if err := d.post(ctx, "/login/oauth/access_token", form, &out); err != nil {
		return OAuthToken{}, err
	}
	switch out.Error {
	case "":
	case "authorization_pending":
		return OAuthToken{}, ErrPending{}
	case "slow_down":
		return OAuthToken{}, ErrPending{Interval: out.Interval}
	default:
		return OAuthToken{}, ErrOAuth{Code: out.Error, Message: out.Description}
	}
	if out.AccessToken == "" {
		return OAuthToken{}, errors.New("forge token endpoint: no token in the answer")
	}
	return out.OAuthToken, nil
}

// post sends a form with the client ID and decodes GitHub's JSON answer
// (GitHub reports refusals with status 200 and an error field).
func (d *GitHubDevice) post(ctx context.Context, path string, form url.Values, out any) error {
	form.Set("client_id", d.clientID)
	req, err := http.NewRequestWithContext(ctx, "POST", d.base+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("forge %s: status %d", path, res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(out)
}
