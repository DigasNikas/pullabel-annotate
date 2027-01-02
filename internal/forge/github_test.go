package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestGitHubIdentity(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		if r.Header.Get("Accept") != "application/vnd.github+json" {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		switch r.URL.Path {
		case "/user":
			fmt.Fprint(w, `{"id":583231,"login":"Octocat","name":"The Octocat"}`)
		case "/user/orgs":
			var orgs []map[string]any
			n := 100
			if r.URL.Query().Get("page") == "2" {
				n = 1
			}
			for i := 0; i < n; i++ {
				orgs = append(orgs, map[string]any{"login": fmt.Sprintf("org%s-%d", r.URL.Query().Get("page"), i)})
			}
			json.NewEncoder(w).Encode(orgs)
		case "/user/teams":
			fmt.Fprint(w, `[{"slug":"platform","organization":{"login":"Acme"}},{"slug":"sre","organization":{"login":"Acme"}}]`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	id, err := NewGitHub(srv.URL, srv.Client()).Identity(context.Background(), "tok")
	if err != nil {
		t.Fatal(err)
	}
	if id.ID != 583231 || id.Username != "Octocat" {
		t.Fatalf("identity = %d %s", id.ID, id.Username)
	}
	// Organizations by name, teams as organization/team.
	if len(id.Groups) != 103 || id.Groups[0] != "org1-0" || !reflect.DeepEqual(id.Groups[101:], []string{"Acme/platform", "Acme/sre"}) {
		t.Fatalf("groups = %d %v", len(id.Groups), id.Groups[99:])
	}
	for _, p := range paths {
		if p != "/user" && p != "/user/orgs" && p != "/user/teams" {
			t.Errorf("unexpected forge call %s", p)
		}
	}
}

// A short page can have others after it: the Link header says.
func TestGitHubIdentityReadsPastAShortPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			fmt.Fprint(w, `{"id":583231,"login":"Octocat"}`)
		case "/user/orgs":
			if r.URL.Query().Get("page") == "1" {
				w.Header().Set("Link", `<https://api.github.com/user/orgs?page=2>; rel="next", <https://api.github.com/user/orgs?page=2>; rel="last"`)
				fmt.Fprint(w, `[{"login":"acme"}]`)
				return
			}
			fmt.Fprint(w, `[{"login":"umbrella"}]`)
		default:
			fmt.Fprint(w, `[]`)
		}
	}))
	defer srv.Close()

	id, err := NewGitHub(srv.URL, srv.Client()).Identity(context.Background(), "tok")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(id.Groups, []string{"acme", "umbrella"}) {
		t.Errorf("groups = %v", id.Groups)
	}
}

// A GitHub App without organization member access can't list teams; the
// user still signs in, with the organizations GitHub shows.
func TestGitHubIdentityWithoutTeamAccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			fmt.Fprint(w, `{"id":1,"login":"uma"}`)
		case "/user/orgs":
			fmt.Fprint(w, `[{"login":"acme"}]`)
		default:
			w.WriteHeader(403)
		}
	}))
	defer srv.Close()
	id, err := NewGitHub(srv.URL, srv.Client()).Identity(context.Background(), "tok")
	if err != nil || !reflect.DeepEqual(id.Groups, []string{"acme"}) {
		t.Fatalf("identity = %+v, %v", id, err)
	}
}

func TestGitHubInvalidToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer srv.Close()
	if _, err := NewGitHub(srv.URL, srv.Client()).Identity(context.Background(), "bad"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v", err)
	}
}

// GitHub can't describe a token's permissions, so the kind comes from its
// prefix: fine-grained personal tokens can be read-only, classic ones can't
// read private repositories without write access too.
func TestGitHubPersonalToken(t *testing.T) {
	g := NewGitHub("http://unused.invalid", nil)
	for tok, want := range map[string][2]bool{
		"github_pat_11ABC": {true, true},
		"ghp_abc":          {true, false},
		"ghu_abc":          {false, false}, // GitHub App user token from sign-in
		"gho_abc":          {false, false},
		// A classic token from before prefixes, and anything else unknown,
		// counts as a personal token that can write.
		"0123456789abcdef0123456789abcdef01234567": {true, false},
		"ghs_abc": {true, false},
	} {
		personal, readOnly, err := g.PersonalToken(context.Background(), tok)
		if err != nil || personal != want[0] || readOnly != want[1] {
			t.Errorf("%s: personal=%v readOnly=%v err=%v", tok, personal, readOnly, err)
		}
	}
}
