package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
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

func TestGitLabPersonalToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4/personal_access_tokens/self" {
			t.Errorf("unexpected forge call %s", r.URL.Path)
		}
		switch r.Header.Get("Authorization") {
		case "Bearer pat":
			fmt.Fprint(w, `{"id":7,"name":"Pullabel","scopes":["read_api","read_user"],"active":true}`)
		case "Bearer oauth-404":
			w.WriteHeader(404)
		case "Bearer oauth-403":
			w.WriteHeader(403)
		case "Bearer oauth-400":
			// What GitLab.com returns for an OAuth token.
			w.WriteHeader(400)
		case "Bearer down":
			w.WriteHeader(500)
		default:
			w.WriteHeader(401)
		}
	}))
	defer srv.Close()
	g := NewGitLab(srv.URL, srv.Client())
	ctx := context.Background()

	personal, readOnly, err := g.PersonalToken(ctx, "pat")
	if err != nil || !personal || !readOnly {
		t.Fatalf("pat: %v %v %v", personal, readOnly, err)
	}
	// Anything GitLab won't describe as a personal token is treated as not one;
	// /user then decides whether it's valid at all.
	for _, tok := range []string{"oauth-400", "oauth-404", "oauth-403", "unknown"} {
		if personal, _, err := g.PersonalToken(ctx, tok); personal || err != nil {
			t.Errorf("%s: personal=%v err=%v", tok, personal, err)
		}
	}
	if _, _, err := g.PersonalToken(ctx, "down"); err == nil {
		t.Error("server error must be an error")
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
