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

// gitea resolves identities on Gitea or Forgejo, whose APIs agree on what
// this needs. It calls /user, /user/orgs and /user/teams only. Groups are
// organization names and organization/team names, as on GitHub.
type gitea struct {
	api     string // https://host/api/v1
	forgejo bool
	client  *http.Client
}

func NewGitea(apiURL string, forgejo bool, client *http.Client) IdentityProvider {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &gitea{api: strings.TrimRight(apiURL, "/"), forgejo: forgejo, client: client}
}

func (g *gitea) Identity(ctx context.Context, token string) (Identity, error) {
	var user struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	status, err := g.fetch(ctx, token, "/user", nil, &user)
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

	type org struct {
		Name     string `json:"name"`
		Username string `json:"username"`
	}
	orgName := func(o org) string {
		if o.Username != "" {
			return o.Username
		}
		return o.Name
	}
	if err := g.list(ctx, token, "/user/orgs", func(page json.RawMessage) (int, error) {
		var orgs []org
		if err := json.Unmarshal(page, &orgs); err != nil {
			return 0, err
		}
		for _, o := range orgs {
			id.Groups = append(id.Groups, orgName(o))
		}
		return len(orgs), nil
	}); err != nil {
		return Identity{}, err
	}
	if err := g.list(ctx, token, "/user/teams", func(page json.RawMessage) (int, error) {
		var teams []struct {
			Name string `json:"name"`
			Org  org    `json:"organization"`
		}
		if err := json.Unmarshal(page, &teams); err != nil {
			return 0, err
		}
		for _, t := range teams {
			id.Groups = append(id.Groups, orgName(t.Org)+"/"+t.Name)
		}
		return len(teams), nil
	}); err != nil {
		return Identity{}, err
	}
	return id, nil
}

// PersonalToken tells tokens apart by their form: OAuth access tokens are
// JWTs, personal access tokens are not. Neither forge has an endpoint that
// says what a personal token may do, so one counts as read-only, and the
// sign-in page asks for read scopes only. Forgejo doesn't limit what an OAuth
// token may do, so on Forgejo such a token counts as a personal token that
// can write, which sign-in refuses.
func (g *gitea) PersonalToken(_ context.Context, token string) (bool, bool, error) {
	jwt := strings.HasPrefix(token, "eyJ") && strings.Count(token, ".") == 2
	switch {
	case jwt && g.forgejo:
		return true, false, nil
	case jwt:
		return false, false, nil
	}
	return true, true, nil
}

const giteaPerPage = 50

// list pages through a list endpoint until a page comes back empty: the
// server may cap pages below giteaPerPage. A 403 or 404 ends it without an
// error.
func (g *gitea) list(ctx context.Context, token, path string, each func(json.RawMessage) (int, error)) error {
	for page := 1; page <= 100; page++ {
		var raw json.RawMessage
		q := url.Values{"limit": {strconv.Itoa(giteaPerPage)}, "page": {strconv.Itoa(page)}}
		status, err := g.fetch(ctx, token, path, q, &raw)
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
		if n == 0 {
			return nil
		}
	}
	return nil
}

// fetch GETs path and decodes the body into out when the status is 200.
func (g *gitea) fetch(ctx context.Context, token, path string, q url.Values, out any) (int, error) {
	u := g.api + path
	if q != nil {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "token "+token)
	req.Header.Set("Accept", "application/json")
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
