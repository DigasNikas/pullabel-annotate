package forge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func giteaServer(t *testing.T, orgPages int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token tok" && r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		page := r.URL.Query().Get("page")
		switch r.URL.Path {
		case "/api/v1/user":
			fmt.Fprint(w, `{"id":42,"login":"alice","full_name":"Alice"}`)
		case "/api/v1/user/orgs":
			// The server's page size may be smaller than asked for, so
			// only an empty page ends the list.
			switch {
			case page == "1":
				fmt.Fprint(w, `[{"id":1,"name":"acme","username":"acme"},{"id":2,"name":"Tools","username":"Tools"}]`)
			case page == "2" && orgPages > 1:
				fmt.Fprint(w, `[{"id":3,"name":"oss","username":"oss"}]`)
			default:
				fmt.Fprint(w, `[]`)
			}
		case "/api/v1/user/teams":
			if page == "1" {
				fmt.Fprint(w, `[{"id":7,"name":"platform","organization":{"id":1,"name":"acme","username":"acme"}}]`)
			} else {
				fmt.Fprint(w, `[]`)
			}
		default:
			w.WriteHeader(404)
		}
	}))
}

func TestGiteaIdentity(t *testing.T) {
	srv := giteaServer(t, 2)
	defer srv.Close()
	id, err := NewGitea(srv.URL+"/api/v1", false, srv.Client()).Identity(context.Background(), "tok")
	if err != nil {
		t.Fatal(err)
	}
	if id.ID != 42 || id.Username != "alice" {
		t.Fatalf("identity = %d %s", id.ID, id.Username)
	}
	// Organizations by name, teams as organization/team, as on GitHub.
	if want := []string{"acme", "Tools", "oss", "acme/platform"}; !reflect.DeepEqual(id.Groups, want) {
		t.Fatalf("groups = %v, want %v", id.Groups, want)
	}
}

func TestGiteaInvalidToken(t *testing.T) {
	srv := giteaServer(t, 1)
	defer srv.Close()
	if _, err := NewGitea(srv.URL+"/api/v1", false, srv.Client()).Identity(context.Background(), "nope"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("want ErrInvalidToken, got %v", err)
	}
}

// Gitea's OAuth access tokens are JWTs; its personal access tokens are 40
// hex characters. The API can't say what a personal token may do, so a
// personal token counts as read-only and the sign-in page asks for read
// scopes. Forgejo's OAuth tokens can do anything the account can, so
// Forgejo refuses them.
func TestGiteaPersonalToken(t *testing.T) {
	const jwt = "eyJhbGciOiJSUzI1NiJ9.eyJnbnQiOjF9.c2ln"
	const pat = "0123456789abcdef0123456789abcdef01234567"
	for _, c := range []struct {
		name               string
		forgejo            bool
		token              string
		personal, readOnly bool
	}{
		{"gitea oauth", false, jwt, false, false},
		{"gitea personal", false, pat, true, true},
		{"forgejo oauth", true, jwt, true, false},
		{"forgejo personal", true, pat, true, true},
	} {
		personal, readOnly, err := NewGitea("https://x/api/v1", c.forgejo, nil).PersonalToken(context.Background(), c.token)
		if err != nil || personal != c.personal || readOnly != c.readOnly {
			t.Errorf("%s: personal=%v readOnly=%v err=%v, want %v %v", c.name, personal, readOnly, err, c.personal, c.readOnly)
		}
	}
}
