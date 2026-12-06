// Package forge resolves who a user is from their forge token.
//
// This is the only code on the server that talks to the forge. It calls /user
// and /groups, and /personal_access_tokens/self to check a pasted token's
// scopes. Never add calls that fetch MR or repository content.
package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

var ErrInvalidToken = errors.New("invalid forge token")

type Identity struct {
	ID       int64
	Username string
	Groups   []string // full paths
}

type IdentityProvider interface {
	Identity(ctx context.Context, token string) (Identity, error)
	// PersonalToken reports whether token is a personal access token, and if
	// so its scopes. Tokens GitLab won't describe (OAuth tokens, invalid
	// tokens) report false with no error. GitLab.com answers 400 for an OAuth
	// token, other versions 401, 403 or 404.
	PersonalToken(ctx context.Context, token string) (scopes []string, personal bool, err error)
}

type gitlab struct {
	base   string
	client *http.Client
}

func NewGitLab(baseURL string, client *http.Client) IdentityProvider {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &gitlab{base: baseURL, client: client}
}

func (g *gitlab) Identity(ctx context.Context, token string) (Identity, error) {
	var user struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	}
	if err := g.get(ctx, token, "/api/v4/user", nil, &user); err != nil {
		return Identity{}, err
	}
	id := Identity{ID: user.ID, Username: user.Username}
	const perPage = 100
	for page := 1; ; page++ {
		var groups []struct {
			FullPath string `json:"full_path"`
		}
		q := url.Values{"min_access_level": {"10"}, "per_page": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(page)}}
		if err := g.get(ctx, token, "/api/v4/groups", q, &groups); err != nil {
			return Identity{}, err
		}
		for _, gr := range groups {
			id.Groups = append(id.Groups, gr.FullPath)
		}
		if len(groups) < perPage {
			return id, nil
		}
	}
}

func (g *gitlab) PersonalToken(ctx context.Context, token string) ([]string, bool, error) {
	var t struct {
		Scopes []string `json:"scopes"`
	}
	const path = "/api/v4/personal_access_tokens/self"
	status, err := g.fetch(ctx, token, path, nil, &t)
	if err != nil {
		return nil, false, err
	}
	switch status {
	case http.StatusOK:
		return t.Scopes, true, nil
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return nil, false, nil
	}
	return nil, false, fmt.Errorf("forge %s: status %d", path, status)
}

func (g *gitlab) get(ctx context.Context, token, path string, q url.Values, out any) error {
	status, err := g.fetch(ctx, token, path, q, out)
	if err != nil {
		return err
	}
	if status == http.StatusUnauthorized {
		return ErrInvalidToken
	}
	if status != http.StatusOK {
		return fmt.Errorf("forge %s: status %d", path, status)
	}
	return nil
}

// fetch GETs path and decodes the body into out when the status is 200.
func (g *gitlab) fetch(ctx context.Context, token, path string, q url.Values, out any) (int, error) {
	u := g.base + path
	if q != nil {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := g.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return res.StatusCode, nil
	}
	return res.StatusCode, json.NewDecoder(res.Body).Decode(out)
}
