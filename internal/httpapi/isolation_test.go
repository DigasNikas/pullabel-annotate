package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// Every address with a dataset's ID in it, called with the ID of another
// forge's dataset: 404. The caller is an admin on both forges, with the same
// user ID, and the same call on the dataset's own forge works.
func TestEveryDatasetRouteIsIsolated(t *testing.T) {
	// What to send to each route; nil is no body.
	bodies := map[string]any{
		"GET /api/datasets/{id}":                                      nil,
		"PATCH /api/datasets/{id}":                                    map[string]any{"name": "renamed"},
		"DELETE /api/datasets/{id}":                                   map[string]any{"name": "risk"},
		"POST /api/datasets/{id}/keys":                                map[string]any{"key": "new"},
		"PATCH /api/datasets/{id}/keys":                               map[string]any{"retired": true},
		"DELETE /api/datasets/{id}/keys":                              map[string]any{},
		"GET /api/datasets/{id}/items":                                nil,
		"POST /api/datasets/{id}/items":                               map[string]any{"items": []any{ref(2)}},
		"GET /api/datasets/{id}/queue":                                nil,
		"PUT /api/datasets/{id}/items/{project_id}/{mr_iid}/label":    map[string]any{"key": "low"},
		"DELETE /api/datasets/{id}/items/{project_id}/{mr_iid}/label": map[string]any{},
		"POST /api/datasets/{id}/items/{project_id}/{mr_iid}/skip":    map[string]any{},
		"DELETE /api/datasets/{id}/items/{project_id}/{mr_iid}/skip":  map[string]any{},
		"GET /api/datasets/{id}/mine":                                 nil,
		"GET /api/datasets/{id}/export":                               nil,
		"GET /api/datasets/{id}/history":                              nil,
		"GET /api/datasets/{id}/progress":                             nil,
	}

	ctx, st := context.Background(), openStore(t)
	_, acme := addForge(t, st, forge.Conn{Slug: "acme", Admins: []string{"id:500"}})
	addForge(t, st, forge.Conn{Slug: "globex", Admins: []string{"id:500"}})
	ts := serve(t, newRouter(st, tokenIdP{"ada-token": {ID: 500, Username: "ada"}}, nil))
	onAcme, onGlobex := signIn(t, ts.URL+"/acme", "ada-token"), signIn(t, ts.URL+"/globex", "ada-token")

	routes := &routeMux{ServeMux: http.NewServeMux()}
	(&server{}).routes(routes, func(h http.Handler) http.Handler { return h })
	tried := 0
	for _, pattern := range routes.patterns {
		if !strings.Contains(pattern, "{id}") {
			continue
		}
		tried++
		t.Run(pattern, func(t *testing.T) {
			body, ok := bodies[pattern]
			if !ok {
				t.Fatal("this route has no entry in the test")
			}
			// One that ada owns and labels in, with everything labeled.
			d, err := acme.CreateDataset(ctx, store.Dataset{
				Name: "risk", OwnerID: 500, SourceProjectIDs: []int64{42},
				Keys: []store.Key{{Key: "low"}, {Key: "high"}}, Members: []store.Member{{Kind: "user", Ref: "500"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := acme.AddItems(ctx, d.ID, itemsFor(42, 1)); err != nil {
				t.Fatal(err)
			}
			if err := acme.SetLabel(ctx, d.ID, 42, 1, 500, "low", time.Now()); err != nil {
				t.Fatal(err)
			}
			method, path, _ := strings.Cut(pattern, " ")
			path = strings.NewReplacer("{id}", d.ID, "{project_id}", "42", "{mr_iid}", "1").Replace(path) + "?key=high" // a label, for those that take one
			if code := onGlobex.json(method, path, body, nil); code != 404 {
				t.Errorf("on another forge: %d, want 404", code)
			}
			if code := onAcme.json(method, path, body, nil); code < 200 || code > 299 {
				t.Errorf("on its own forge: %d, want it to work, or the 404 proves nothing", code)
			}
		})
	}
	if tried != len(bodies) {
		t.Errorf("%d routes tried, %d entries", tried, len(bodies))
	}
	var list []map[string]any
	if code := onGlobex.json("GET", "/api/datasets", nil, &list); code != 200 || len(list) != 0 {
		t.Errorf("the other forge lists %d %v, want none", code, list)
	}
}
