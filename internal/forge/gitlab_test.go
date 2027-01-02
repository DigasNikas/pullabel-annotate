package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestGitLabIdentity(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/v4/user":
			fmt.Fprint(w, `{"id":1234,"username":"alice","name":"Alice"}`)
		case "/api/v4/groups":
			if r.URL.Query().Get("min_access_level") != "10" || r.URL.Query().Get("per_page") != "100" {
				t.Errorf("groups query = %s", r.URL.RawQuery)
			}
			n := 100
			if r.URL.Query().Get("page") == "2" {
				n = 3
			}
			var gs []map[string]any
			for i := 0; i < n; i++ {
				gs = append(gs, map[string]any{"full_path": fmt.Sprintf("g/p%s-%d", r.URL.Query().Get("page"), i)})
			}
			json.NewEncoder(w).Encode(gs)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	id, err := NewGitLab(srv.URL, srv.Client()).Identity(context.Background(), "tok")
	if err != nil {
		t.Fatal(err)
	}
	if id.ID != 1234 || id.Username != "alice" || len(id.Groups) != 103 || id.Groups[0] != "g/p1-0" {
		t.Fatalf("identity = %d %s %d groups", id.ID, id.Username, len(id.Groups))
	}
	for _, p := range paths {
		if p != "/api/v4/user" && p != "/api/v4/groups" {
			t.Errorf("unexpected forge call %s", p)
		}
	}
	if !reflect.DeepEqual(paths[:1], []string{"/api/v4/user"}) {
		t.Errorf("calls = %v", paths)
	}
}

// GitLab cuts a page first and then leaves out what the person can't see, so
// a short page can have others after it: the Link header says.
func TestGitLabIdentityReadsPastAShortPage(t *testing.T) {
	sizes := map[string]int{"1": 40, "2": 100, "3": 2}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v4/user" {
			fmt.Fprint(w, `{"id":1234,"username":"alice"}`)
			return
		}
		page := r.URL.Query().Get("page")
		if page != "3" {
			w.Header().Set("Link", `<https://gitlab.example.com/api/v4/groups?page=9>; rel="next", <https://gitlab.example.com/api/v4/groups?page=3>; rel="last"`)
		} else {
			w.Header().Set("Link", `<https://gitlab.example.com/api/v4/groups?page=3>; rel="last"`)
		}
		gs := []map[string]any{}
		for i := range sizes[page] {
			gs = append(gs, map[string]any{"full_path": fmt.Sprintf("g/p%s-%d", page, i)})
		}
		json.NewEncoder(w).Encode(gs)
	}))
	defer srv.Close()

	id, err := NewGitLab(srv.URL, srv.Client()).Identity(context.Background(), "tok")
	if err != nil {
		t.Fatal(err)
	}
	if len(id.Groups) != 142 || id.Groups[141] != "g/p3-1" {
		t.Errorf("%d groups", len(id.Groups))
	}
}

func TestGitLabPersonalToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch r.URL.Path {
		case "/api/v4/personal_access_tokens/self":
			switch tok {
			case "pat":
				fmt.Fprint(w, `{"id":7,"name":"Pullabel","scopes":["read_api","read_user"],"active":true}`)
			case "oauth-404", "old-pat":
				// Versions without the endpoint answer 404 to every token.
				w.WriteHeader(404)
			case "oauth-403", "pat-403":
				w.WriteHeader(403)
			case "oauth-400":
				// What GitLab.com returns for an OAuth token.
				w.WriteHeader(400)
			case "down":
				w.WriteHeader(500)
			default:
				w.WriteHeader(401)
			}
		case "/oauth/token/info":
			switch tok {
			case "oauth-404", "oauth-403", "oauth-400":
				fmt.Fprint(w, `{"resource_owner_id":1,"scope":["read_api"],"expires_in":7200}`)
			case "info-down":
				w.WriteHeader(502)
			default:
				w.WriteHeader(401)
			}
		default:
			t.Errorf("unexpected forge call %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	g := NewGitLab(srv.URL, srv.Client())
	ctx := context.Background()

	personal, readOnly, err := g.PersonalToken(ctx, "pat")
	if err != nil || !personal || !readOnly {
		t.Fatalf("pat: %v %v %v", personal, readOnly, err)
	}
	// GitLab confirms an OAuth token through /oauth/token/info.
	for _, tok := range []string{"oauth-400", "oauth-404", "oauth-403"} {
		if personal, _, err := g.PersonalToken(ctx, tok); personal || err != nil {
			t.Errorf("%s: personal=%v err=%v", tok, personal, err)
		}
	}
	// Neither endpoint vouches for it: a personal token whose scopes are
	// unknown, so one that may write.
	for _, tok := range []string{"old-pat", "pat-403"} {
		if personal, readOnly, err := g.PersonalToken(ctx, tok); !personal || readOnly || err != nil {
			t.Errorf("%s: personal=%v readOnly=%v err=%v, want a personal token that can write", tok, personal, readOnly, err)
		}
	}
	// Both answer 401: not a token at all, which /user then reports.
	if personal, _, err := g.PersonalToken(ctx, "unknown"); personal || err != nil {
		t.Errorf("unknown: personal=%v err=%v", personal, err)
	}
	for _, tok := range []string{"down", "info-down"} {
		if _, _, err := g.PersonalToken(ctx, tok); err == nil {
			t.Errorf("%s: a server error must be an error", tok)
		}
	}
}

func TestGitLabInvalidToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer srv.Close()
	_, err := NewGitLab(srv.URL, srv.Client()).Identity(context.Background(), "bad")
	if !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v", err)
	}
}

func TestGitLabReadOnly(t *testing.T) {
	for _, tc := range []struct {
		scopes []string
		want   bool
	}{
		{[]string{"read_api"}, true},
		{[]string{"read_api", "read_user"}, true},
		{[]string{"api"}, false},
		{[]string{"read_api", "write_repository"}, false},
		{[]string{"read_user"}, false},
	} {
		if got := GitLabReadOnly(tc.scopes); got != tc.want {
			t.Errorf("%v: %v", tc.scopes, got)
		}
	}
}
