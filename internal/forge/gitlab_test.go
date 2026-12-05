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

func TestGitLabInvalidToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer srv.Close()
	_, err := NewGitLab(srv.URL, srv.Client()).Identity(context.Background(), "bad")
	if !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v", err)
	}
}
