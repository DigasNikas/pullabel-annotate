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

// GitHubOAuth finishes GitHub App sign-in. GitHub only hands out a token for
// a code, or a fresh one for a refresh token, when the app's client secret
// comes along, and its token endpoint can't be called from a browser. So the
// server makes these two calls and passes the tokens straight back to the
// browser; it doesn't keep them.
type GitHubOAuth struct {
	base         string // https://github.com or the Enterprise Server address
	clientID     string
	clientSecret string
	client       *http.Client
}

type OAuthToken struct {
	AccessToken           string `json:"access_token"`
	RefreshToken          string `json:"refresh_token,omitempty"`
	ExpiresIn             int    `json:"expires_in,omitempty"`
	RefreshTokenExpiresIn int    `json:"refresh_token_expires_in,omitempty"`
}

func NewGitHubOAuth(forgeURL, clientID, clientSecret string, client *http.Client) *GitHubOAuth {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &GitHubOAuth{base: strings.TrimRight(forgeURL, "/"), clientID: clientID, clientSecret: clientSecret, client: client}
}

// ErrOAuth is a refusal from GitHub, such as an expired code. Its message is
// GitHub's description, fit to show the user.
type ErrOAuth struct{ Message string }

func (e ErrOAuth) Error() string { return e.Message }

func (o *GitHubOAuth) Exchange(ctx context.Context, code, verifier, redirectURI string) (OAuthToken, error) {
	return o.token(ctx, url.Values{"code": {code}, "code_verifier": {verifier}, "redirect_uri": {redirectURI}})
}

func (o *GitHubOAuth) Refresh(ctx context.Context, refreshToken string) (OAuthToken, error) {
	return o.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}})
}

func (o *GitHubOAuth) token(ctx context.Context, form url.Values) (OAuthToken, error) {
	form.Set("client_id", o.clientID)
	form.Set("client_secret", o.clientSecret)
	req, err := http.NewRequestWithContext(ctx, "POST", o.base+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return OAuthToken{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := o.client.Do(req)
	if err != nil {
		return OAuthToken{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return OAuthToken{}, fmt.Errorf("forge token endpoint: status %d", res.StatusCode)
	}
	var out struct {
		OAuthToken
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return OAuthToken{}, err
	}
	if out.Error != "" {
		msg := out.Description
		if msg == "" {
			msg = out.Error
		}
		return OAuthToken{}, ErrOAuth{Message: msg}
	}
	if out.AccessToken == "" {
		return OAuthToken{}, errors.New("forge token endpoint: no token in the answer")
	}
	return out.OAuthToken, nil
}
