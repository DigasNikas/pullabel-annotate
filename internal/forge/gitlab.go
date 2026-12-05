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
	// TokenScopes returns the scopes of a personal access token.
	TokenScopes(ctx context.Context, token string) ([]string, error)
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

func (g *gitlab) TokenScopes(ctx context.Context, token string) ([]string, error) {
	var t struct {
		Scopes []string `json:"scopes"`
	}
	if err := g.get(ctx, token, "/api/v4/personal_access_tokens/self", nil, &t); err != nil {
		return nil, err
	}
	return t.Scopes, nil
}

func (g *gitlab) get(ctx context.Context, token, path string, q url.Values, out any) error {
	u := g.base + path
	if q != nil {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := g.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return ErrInvalidToken
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("forge %s: status %d", path, res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(out)
}
