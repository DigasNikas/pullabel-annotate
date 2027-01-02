// Package forge resolves who a user is from their forge token.
//
// This is the only code on the server that talks to the forge. On GitLab it
// calls /user and /groups, and /personal_access_tokens/self to check a pasted
// token's scopes; on GitHub /user, /user/orgs and /user/teams. Never add calls
// that fetch merge request or repository content.
package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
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
	// so whether it can only read. Tokens the forge won't describe as personal
	// (OAuth tokens, invalid tokens) report false with no error.
	PersonalToken(ctx context.Context, token string) (personal, readOnly bool, err error)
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
	if _, err := g.get(ctx, token, "/api/v4/user", nil, &user); err != nil {
		return Identity{}, err
	}
	id := Identity{ID: user.ID, Username: user.Username}
	const perPage = 100
	for page := 1; ; page++ {
		var groups []struct {
			FullPath string `json:"full_path"`
		}
		q := url.Values{"min_access_level": {"10"}, "per_page": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(page)}}
		header, err := g.get(ctx, token, "/api/v4/groups", q, &groups)
		if err != nil {
			return Identity{}, err
		}
		for _, gr := range groups {
			id.Groups = append(id.Groups, gr.FullPath)
		}
		if !hasNext(header, len(groups), perPage) {
			return id, nil
		}
	}
}

// Scopes a GitLab personal access token may carry to count as read-only: it
// must read the API and may read the user profile, and nothing else.
var gitlabReadOnlyScopes = []string{"read_api", "read_user"}

// GitLabReadOnly reports whether a GitLab token with these scopes only reads.
func GitLabReadOnly(scopes []string) bool {
	for _, s := range scopes {
		if !slices.Contains(gitlabReadOnlyScopes, s) {
			return false
		}
	}
	return slices.Contains(scopes, "read_api")
}

// PersonalToken asks GitLab what the token is. A personal token describes
// itself at /personal_access_tokens/self. Anything else must be confirmed as
// an OAuth token by /oauth/token/info: versions without the first endpoint
// answer 404 to every token, so a 404 alone proves nothing. A token neither
// endpoint vouches for counts as a personal token that may write, unless
// both answer 401: then it's no token at all, and /user says so.
func (g *gitlab) PersonalToken(ctx context.Context, token string) (bool, bool, error) {
	var t struct {
		Scopes []string `json:"scopes"`
	}
	const self = "/api/v4/personal_access_tokens/self"
	status, _, err := g.fetch(ctx, token, self, nil, &t)
	if err != nil {
		return false, false, err
	}
	switch status {
	case http.StatusOK:
		return true, GitLabReadOnly(t.Scopes), nil
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
	default:
		return false, false, fmt.Errorf("forge %s: status %d", self, status)
	}
	const info = "/oauth/token/info"
	var tokenInfo struct {
		ResourceOwnerID int64 `json:"resource_owner_id"`
	}
	infoStatus, _, err := g.fetch(ctx, token, info, nil, &tokenInfo)
	if err != nil {
		return false, false, err
	}
	switch {
	case infoStatus == http.StatusOK:
		return false, false, nil
	case infoStatus == http.StatusUnauthorized && status == http.StatusUnauthorized:
		return false, false, nil
	case infoStatus >= 500:
		return false, false, fmt.Errorf("forge %s: status %d", info, infoStatus)
	}
	return true, false, nil
}

func (g *gitlab) get(ctx context.Context, token, path string, q url.Values, out any) (http.Header, error) {
	status, header, err := g.fetch(ctx, token, path, q, out)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized {
		return nil, ErrInvalidToken
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("forge %s: status %d", path, status)
	}
	return header, nil
}

// fetch GETs path and decodes the body into out when the status is 200.
func (g *gitlab) fetch(ctx context.Context, token, path string, q url.Values, out any) (int, http.Header, error) {
	u := g.base + path
	if q != nil {
		u += "?" + q.Encode()
	}
	req, err := NewRequest(ctx, "GET", u, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := g.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return res.StatusCode, res.Header, nil
	}
	return res.StatusCode, res.Header, json.NewDecoder(res.Body).Decode(out)
}
