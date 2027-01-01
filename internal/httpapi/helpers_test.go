package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/auth"
	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

const origin = "https://pullabel.example.com"

// tokenIdP maps tokens to identities so tests can sign in as anyone.
type tokenIdP map[string]forge.Identity

func (m tokenIdP) Identity(_ context.Context, token string) (forge.Identity, error) {
	id, ok := m[token]
	if !ok {
		return forge.Identity{}, forge.ErrInvalidToken
	}
	return id, nil
}

func (m tokenIdP) PersonalToken(context.Context, string) (bool, bool, error) {
	return false, false, nil
}

type loginFunc func(id int64, username string, groups []string, admin bool) *client

// openStore opens an empty database in memory.
func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// addForge adds a connection, by default to GitLab and open to everyone, and
// returns it with its store.
func addForge(t *testing.T, st *store.Store, c forge.Conn) (forge.Conn, *store.ForgeStore) {
	t.Helper()
	if c.Slug == "" {
		c.Slug = "test"
	}
	if c.Kind == "" {
		c.Kind, c.URL, c.ClientID = "gitlab", "https://gitlab.example.com", "client-1"
	}
	if c.AllowedGroups == nil {
		c.AllowedGroups = []string{"*"}
	}
	c, err := st.AddForge(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	return c, st.Forge(c.ID)
}

func newTestServer(t *testing.T) (*httptest.Server, *store.ForgeStore, loginFunc) {
	t.Helper()
	conn, st := addForge(t, openStore(t), forge.Conn{})
	cfg := config.Config{PublicURL: origin}
	idp := tokenIdP{}
	ts := httptest.NewServer(NewServer(cfg, conn, st, idp, nil))
	t.Cleanup(ts.Close)

	login := func(id int64, username string, groups []string, admin bool) *client {
		t.Helper()
		token := username + "-token"
		idp[token] = forge.Identity{ID: id, Username: username, Groups: groups}
		if admin {
			conn.Admins = append(conn.Admins, username)
			ts.Config.Handler = NewServer(cfg, conn, st, idp, nil)
		}
		jar, _ := cookiejar.New(nil)
		c := &client{t: t, base: ts.URL, http: &http.Client{Jar: jar, Timeout: 10 * time.Second}}
		if res := c.do("POST", "/api/session", map[string]string{"access_token": token}); res.StatusCode != 200 {
			t.Fatalf("login %s: %d", username, res.StatusCode)
		}
		return c
	}
	return ts, st, login
}

type client struct {
	t    *testing.T
	base string
	http *http.Client
}

func (c *client) do(method, path string, body any) *http.Response {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, r)
	req.Header.Set("Origin", origin)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	return res
}

// json does a request and decodes the response into out (if non-nil), returning the status.
func (c *client) json(method, path string, body, out any) int {
	c.t.Helper()
	res := c.do(method, path, body)
	defer res.Body.Close()
	if out != nil {
		json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}

func readBody(t *testing.T, res *http.Response) string {
	t.Helper()
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var _ = auth.CookieName

func itemsFor(projectID int64, iids ...int64) []store.Item {
	var out []store.Item
	for _, iid := range iids {
		out = append(out, store.Item{ProjectID: projectID, MRIID: iid, MergeSHA: "abcdef1", HeadSHA: "1111111", SampledBy: "random"})
	}
	return out
}
