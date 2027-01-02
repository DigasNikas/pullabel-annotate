package forge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// github resolves identities on GitHub.com or GitHub Enterprise Server. It
// calls /user, /user/orgs and /user/teams only. Groups are organization
// names and organization/team slugs.
type github struct {
	api    string // https://api.github.com, or https://host/api/v3
	client *http.Client
}

func NewGitHub(apiURL string, client *http.Client) IdentityProvider {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &github{api: strings.TrimRight(apiURL, "/"), client: client}
}

func (g *github) Identity(ctx context.Context, token string) (Identity, error) {
	var user struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	status, _, err := g.fetch(ctx, token, "/user", nil, &user)
	if err != nil {
		return Identity{}, err
	}
	if status == http.StatusUnauthorized {
		return Identity{}, ErrInvalidToken
	}
	if status != http.StatusOK {
		return Identity{}, fmt.Errorf("forge /user: status %d", status)
	}
	id := Identity{ID: user.ID, Username: user.Login}

	var orgs []struct {
		Login string `json:"login"`
	}
	if err := g.list(ctx, token, "/user/orgs", func(page json.RawMessage) (int, error) {
		orgs = orgs[:0]
		if err := json.Unmarshal(page, &orgs); err != nil {
			return 0, err
		}
		for _, o := range orgs {
			id.Groups = append(id.Groups, o.Login)
		}
		return len(orgs), nil
	}); err != nil {
		return Identity{}, err
	}

	var teams []struct {
		Slug string `json:"slug"`
		Org  struct {
			Login string `json:"login"`
		} `json:"organization"`
	}
	if err := g.list(ctx, token, "/user/teams", func(page json.RawMessage) (int, error) {
		teams = teams[:0]
		if err := json.Unmarshal(page, &teams); err != nil {
			return 0, err
		}
		for _, t := range teams {
			id.Groups = append(id.Groups, t.Org.Login+"/"+t.Slug)
		}
		return len(teams), nil
	}); err != nil {
		return Identity{}, err
	}
	return id, nil
}

// PersonalToken tells tokens apart by their prefix; GitHub has no endpoint
// that describes a token. Sign-in hands out OAuth (gho_) or GitHub App user
// (ghu_) tokens. Fine-grained personal tokens can be made read-only. Classic
// tokens can't read a private repository without the repo scope, which also
// writes, so they never count as read-only; nor does anything unrecognised,
// such as a classic token from before prefixes (40 hex characters).
func (g *github) PersonalToken(_ context.Context, token string) (bool, bool, error) {
	switch {
	case strings.HasPrefix(token, "gho_"), strings.HasPrefix(token, "ghu_"):
		return false, false, nil
	case strings.HasPrefix(token, "github_pat_"):
		return true, true, nil
	}
	return true, false, nil
}

const githubPerPage = 100

// list pages through a GitHub list endpoint. A 403 or 404 (the token or app
// lacks access to that list) ends it without an error.
func (g *github) list(ctx context.Context, token, path string, each func(json.RawMessage) (int, error)) error {
	for page := 1; ; page++ {
		var raw json.RawMessage
		q := url.Values{"per_page": {strconv.Itoa(githubPerPage)}, "page": {strconv.Itoa(page)}}
		status, header, err := g.fetch(ctx, token, path, q, &raw)
		if err != nil {
			return err
		}
		switch status {
		case http.StatusOK:
		case http.StatusForbidden, http.StatusNotFound:
			return nil
		case http.StatusUnauthorized:
			return ErrInvalidToken
		default:
			return fmt.Errorf("forge %s: status %d", path, status)
		}
		n, err := each(raw)
		if err != nil {
			return err
		}
		if !hasNext(header, n, githubPerPage) {
			return nil
		}
	}
}

// fetch GETs path and decodes the body into out when the status is 200.
func (g *github) fetch(ctx context.Context, token, path string, q url.Values, out any) (int, http.Header, error) {
	u := g.api + path
	if q != nil {
		u += "?" + q.Encode()
	}
	req, err := NewRequest(ctx, "GET", u, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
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
