package httpapi

import (
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

type datasetJSON struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	SourceProjectIDs []int64 `json:"source_project_ids"`
	OwnerID          int64   `json:"owner_id"`
	Keys             []struct {
		Key     string `json:"key"`
		Retired bool   `json:"retired"`
	} `json:"keys"`
	Members []struct {
		Kind string `json:"kind"`
		Ref  string `json:"ref"`
	} `json:"members"`
	Role     string `json:"role"`
	Progress struct {
		Items, Mine, Raters, Left int
	} `json:"progress"`
}

func validInput() map[string]any {
	return map[string]any{
		"name":               "risk",
		"source_project_ids": []int64{42},
		"keys":               []string{"low", "medium", "high"},
		"members": []map[string]string{
			{"kind": "group", "ref": "acme/platform"},
			{"kind": "user", "ref": "200"},
		},
	}
}

func createDataset(t *testing.T, c *client) datasetJSON {
	t.Helper()
	var d datasetJSON
	if code := c.json("POST", "/api/datasets", validInput(), &d); code != 201 {
		t.Fatalf("create: %d", code)
	}
	return d
}

func TestCreateDataset(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	if d.OwnerID != 100 || d.Role != "owner" || d.Name != "risk" {
		t.Fatalf("dataset = %+v", d)
	}
	if len(d.Keys) != 3 || d.Keys[0].Key != "low" || d.Keys[2].Key != "high" || d.Keys[0].Retired {
		t.Fatalf("keys = %+v", d.Keys)
	}
	if len(d.Members) != 2 || len(d.SourceProjectIDs) != 1 {
		t.Fatalf("members/sources = %+v", d)
	}
}

func TestCreateDatasetValidation(t *testing.T) {
	_, _, login := newTestServer(t)
	c := login(100, "olivia", nil, false)
	mut := func(f func(m map[string]any)) map[string]any { m := validInput(); f(m); return m }
	cases := map[string]map[string]any{
		"empty name":     mut(func(m map[string]any) { m["name"] = " " }),
		"raters per MR":  mut(func(m map[string]any) { m["raters_per_mr"] = 2 }),
		"no keys":        mut(func(m map[string]any) { m["keys"] = []string{} }),
		"blank key":      mut(func(m map[string]any) { m["keys"] = []string{"ok", "  "} }),
		"newline key":    mut(func(m map[string]any) { m["keys"] = []string{"a\nb"} }),
		"65-char key":    mut(func(m map[string]any) { m["keys"] = []string{strings.Repeat("x", 65)} }),
		"duplicate keys": mut(func(m map[string]any) { m["keys"] = []string{"low", " low"} }),
		"member kind":    mut(func(m map[string]any) { m["members"] = []map[string]string{{"kind": "team", "ref": "x"}} }),
		"user ref":       mut(func(m map[string]any) { m["members"] = []map[string]string{{"kind": "user", "ref": "alice"}} }),
		"no sources":     mut(func(m map[string]any) { m["source_project_ids"] = []int64{} }),
		"dup sources":    mut(func(m map[string]any) { m["source_project_ids"] = []int64{1, 1} }),
		"unknown field":  mut(func(m map[string]any) { m["owner_id"] = 5 }),
		"dup members": mut(func(m map[string]any) {
			m["members"] = []map[string]string{{"kind": "user", "ref": "1"}, {"kind": "user", "ref": "1"}}
		}),
		"negative source": mut(func(m map[string]any) { m["source_project_ids"] = []int64{-3} }),
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			var e struct{ Error string }
			if code := c.json("POST", "/api/datasets", in, &e); code != 400 || e.Error != "invalid" {
				t.Fatalf("status %d error %q", code, e.Error)
			}
		})
	}
}

func TestCreateDatasetTrimsKeys(t *testing.T) {
	_, _, login := newTestServer(t)
	c := login(100, "olivia", nil, false)
	in := validInput()
	in["keys"] = []string{" low ", "high"}
	var d datasetJSON
	c.json("POST", "/api/datasets", in, &d)
	if d.Keys[0].Key != "low" {
		t.Fatalf("keys = %+v", d.Keys)
	}
}

func TestListDatasetsVisibility(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	createDataset(t, owner)
	cases := []struct {
		name string
		c    *client
		role string
	}{
		{"owner", owner, "owner"},
		{"member user", login(200, "uma", nil, false), "rater"},
		{"subgroup of member group", login(300, "sam", []string{"acme/platform/sre"}, false), "rater"},
		{"unrelated", login(400, "nina", []string{"acme/platform-old"}, false), ""},
		{"admin", login(500, "ada", nil, true), "admin"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var list []struct{ ID, Name, Role string }
			if code := c.c.json("GET", "/api/datasets", nil, &list); code != 200 {
				t.Fatalf("status %d", code)
			}
			if c.role == "" {
				if len(list) != 0 {
					t.Fatalf("unrelated user sees %+v", list)
				}
				return
			}
			if len(list) != 1 || list[0].Role != c.role {
				t.Fatalf("list = %+v, want role %s", list, c.role)
			}
		})
	}
}

func TestAdminMemberCanManage(t *testing.T) {
	_, _, login := newTestServer(t)
	d := createDataset(t, login(100, "olivia", nil, false))
	ada := login(500, "ada", []string{"acme/platform"}, true) // admin and member
	var got struct {
		Role      string `json:"role"`
		CanManage bool   `json:"can_manage"`
	}
	ada.json("GET", "/api/datasets/"+d.ID, nil, &got)
	if got.Role != "rater" || !got.CanManage {
		t.Fatalf("role=%q can_manage=%v", got.Role, got.CanManage)
	}
	if code := ada.json("PATCH", "/api/datasets/"+d.ID, map[string]any{"name": "x"}, nil); code != 200 {
		t.Fatalf("admin-member patch %d", code)
	}
	if code := ada.json("GET", "/api/datasets/"+d.ID+"/export", nil, nil); code != 200 {
		t.Fatalf("admin-member export %d", code)
	}
	var list []struct {
		CanManage bool `json:"can_manage"`
	}
	ada.json("GET", "/api/datasets", nil, &list)
	if len(list) != 1 || !list[0].CanManage {
		t.Fatalf("list = %+v", list)
	}
	var rater struct {
		CanManage bool `json:"can_manage"`
	}
	login(200, "uma", nil, false).json("GET", "/api/datasets/"+d.ID, nil, &rater)
	if rater.CanManage {
		t.Fatal("plain rater must not manage")
	}
}

func TestGetDatasetForbidden(t *testing.T) {
	_, _, login := newTestServer(t)
	d := createDataset(t, login(100, "olivia", nil, false))
	var e struct{ Error string }
	if code := login(400, "nina", nil, false).json("GET", "/api/datasets/"+d.ID, nil, &e); code != 404 || e.Error != "not_found" {
		t.Fatalf("status %d %q", code, e.Error)
	}
}

func TestPatchDatasetOwnerOnly(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	rater := login(200, "uma", nil, false)
	if code := rater.json("PATCH", "/api/datasets/"+d.ID, map[string]any{"name": "x"}, nil); code != 403 {
		t.Fatalf("rater patch %d", code)
	}
	var got datasetJSON
	if code := owner.json("PATCH", "/api/datasets/"+d.ID, map[string]any{"name": "renamed"}, &got); code != 200 {
		t.Fatalf("owner patch %d", code)
	}
	if got.Name != "renamed" || len(got.Members) != 2 {
		t.Fatalf("patched = %+v (unspecified fields must stay)", got)
	}
	if code := owner.json("PATCH", "/api/datasets/"+d.ID, map[string]any{"keys": []string{"x"}}, nil); code != 400 {
		t.Fatalf("patching keys should be rejected, got %d", code)
	}
	if code := owner.json("PATCH", "/api/datasets/"+d.ID, map[string]any{"raters_per_mr": 3}, nil); code != 400 {
		t.Fatalf("invalid patch accepted: %d", code)
	}
}

func TestDeleteDataset(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	rater := login(200, "uma", nil, false)
	if code := rater.json("DELETE", "/api/datasets/"+d.ID, map[string]any{"name": "risk"}, nil); code != 403 {
		t.Fatalf("rater delete %d", code)
	}
	// The dataset's name must be typed back, so a stray request can't delete it.
	if code := owner.json("DELETE", "/api/datasets/"+d.ID, map[string]any{"name": "Risk"}, nil); code != 400 {
		t.Fatalf("delete with the wrong name %d", code)
	}
	if code := owner.json("DELETE", "/api/datasets/"+d.ID, nil, nil); code != 400 {
		t.Fatalf("delete without a name %d", code)
	}
	if code := owner.json("DELETE", "/api/datasets/"+d.ID, map[string]any{"name": "risk"}, nil); code != 204 {
		t.Fatalf("owner delete %d", code)
	}
	if code := owner.json("GET", "/api/datasets/"+d.ID, nil, nil); code != 404 {
		t.Fatalf("get after delete %d", code)
	}
	// Admins can delete datasets they don't own.
	d2 := createDataset(t, owner)
	if code := login(500, "ada", nil, true).json("DELETE", "/api/datasets/"+d2.ID, map[string]any{"name": "risk"}, nil); code != 204 {
		t.Fatalf("admin delete %d", code)
	}
}

func TestKeyLifecycle(t *testing.T) {
	_, st, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	base := "/api/datasets/" + d.ID + "/keys"
	if code := owner.json("POST", base, map[string]string{"key": "critical"}, nil); code != 201 {
		t.Fatalf("add %d", code)
	}
	if code := owner.json("POST", base, map[string]string{"key": "critical"}, nil); code != 409 {
		t.Fatalf("dup add %d", code)
	}
	if code := owner.json("POST", base, map[string]string{"key": "\t"}, nil); code != 400 {
		t.Fatalf("invalid add %d", code)
	}
	if code := owner.json("PATCH", base+"?key=critical", map[string]bool{"retired": true}, nil); code != 204 {
		t.Fatalf("retire %d", code)
	}
	var got datasetJSON
	owner.json("GET", "/api/datasets/"+d.ID, nil, &got)
	if last := got.Keys[len(got.Keys)-1]; last.Key != "critical" || !last.Retired {
		t.Fatalf("keys = %+v", got.Keys)
	}
	if code := owner.json("DELETE", base+"?key=critical", nil, nil); code != 204 {
		t.Fatalf("delete unused %d", code)
	}
	ctx := context.Background()
	if _, _, err := st.AddItems(ctx, d.ID, nil); err != nil {
		t.Fatal(err)
	}
	st.AddItems(ctx, d.ID, itemsFor(42, 1))
	if err := st.SetLabel(ctx, d.ID, 42, 1, 100, "low", time.Now()); err != nil {
		t.Fatal(err)
	}
	if code := owner.json("DELETE", base+"?key=low", nil, nil); code != 409 {
		t.Fatalf("delete used %d", code)
	}
	if code := login(200, "uma", nil, false).json("POST", base, map[string]string{"key": "x"}, nil); code != 403 {
		t.Fatalf("rater add key %d", code)
	}
	if code := owner.json("PATCH", base+"?key=nope", map[string]bool{"retired": true}, nil); code != 404 {
		t.Fatalf("retire unknown %d", code)
	}
}

// Authors label their own MRs like anyone else: there's no setting for it.
func TestDatasetHasNoAuthorSetting(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	res := owner.do("GET", "/api/datasets/"+d.ID, nil)
	if body := readBody(t, res); strings.Contains(body, "exclude_authors") {
		t.Fatalf("dataset still has exclude_authors: %s", body)
	}
	if code := owner.json("PATCH", "/api/datasets/"+d.ID, map[string]any{"exclude_authors": true}, nil); code != 400 {
		t.Fatalf("patch with exclude_authors: %d", code)
	}
}

// A label may be any text, also what means something else in an address.
func TestOddLabels(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	keys := "/api/datasets/" + d.ID + "/keys"
	for _, label := range []string{"a/b", "a//b", "/", "//", ".", "..", "../x", "%2F", "a b", "a+b", "?key=low&x=#1", "não é", "🙂"} {
		one := keys + "?key=" + url.QueryEscape(label)
		if code := owner.json("POST", keys, map[string]string{"key": label}, nil); code != 201 {
			t.Errorf("add %q: %d, want 201", label, code)
		}
		if code := owner.json("PATCH", one, map[string]bool{"retired": true}, nil); code != 204 {
			t.Errorf("retire %q: %d, want 204", label, code)
		}
		if code := owner.json("DELETE", one, map[string]any{}, nil); code != 204 {
			t.Errorf("delete %q: %d, want 204", label, code)
		}
	}
	var got datasetJSON
	owner.json("GET", "/api/datasets/"+d.ID, nil, &got)
	if len(got.Keys) != 3 {
		t.Errorf("labels after = %+v, want the 3 it began with", got.Keys)
	}
	// Without saying which, it's none.
	for _, method := range []string{"PATCH", "DELETE"} {
		if code := owner.json(method, keys, map[string]bool{"retired": true}, nil); code != 404 {
			t.Errorf("%s with no label: %d, want 404", method, code)
		}
	}
}

// before runs do when somebody starts reading it.
type before struct {
	io.Reader
	do func()
}

func (b *before) Read(p []byte) (int, error) {
	if b.do != nil {
		b.do()
		b.do = nil
	}
	return b.Reader.Read(p)
}

// A dataset deleted between a request's check that it's there and the change:
// there's no such dataset, and nothing wrong with the server.
func TestDatasetDeletedMeanwhile(t *testing.T) {
	ctx := context.Background()
	ts, st, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	home, _ := url.Parse(ts.URL + "/")
	for _, c := range []struct{ method, path, body string }{
		{"PATCH", "", `{"name": "new"}`},
		{"DELETE", "", `{"name": "risk"}`},
		{"POST", "/keys", `{"key": "new"}`},
		{"PATCH", "/keys?key=low", `{"retired": true}`},
		{"POST", "/items", `{"items": [{"project_id": 42, "mr_iid": 2, "merge_sha": "abcdef1", "head_sha": "1111111", "sampled_by": "all"}]}`},
		{"PUT", "/items/42/1/label", `{"key": "low"}`},
		{"POST", "/items/42/1/skip", `{}`},
	} {
		d, err := st.CreateDataset(ctx, store.Dataset{
			Name: "risk", OwnerID: 100, SourceProjectIDs: []int64{42},
			Keys: []store.Key{{Key: "low"}}, Members: []store.Member{{Kind: "user", Ref: "100"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := st.AddItems(ctx, d.ID, itemsFor(42, 1)); err != nil {
			t.Fatal(err)
		}
		// Handlers look the dataset up first, and read the body then.
		body := &before{strings.NewReader(c.body), func() {
			if err := st.DeleteDataset(ctx, d.ID); err != nil {
				t.Errorf("%s %s: deleting the dataset: %v", c.method, c.path, err)
			}
		}}
		r := httptest.NewRequest(c.method, "/test/api/datasets/"+d.ID+c.path, body)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		for _, cookie := range owner.http.Jar.Cookies(home) {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		ts.Config.Handler.ServeHTTP(w, r)
		if w.Code != 404 || body.do != nil {
			t.Errorf("%s %s: %d %s, want 404", c.method, c.path, w.Code, strings.TrimSpace(w.Body.String()))
		}
	}
}

// can_rate tells the UI whether to offer labeling: listed raters only.
func TestDatasetCanRate(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	var got struct {
		CanRate   bool `json:"can_rate"`
		CanManage bool `json:"can_manage"`
	}
	owner.json("GET", "/api/datasets/"+d.ID, nil, &got)
	if got.CanRate || !got.CanManage {
		t.Fatalf("unlisted owner: %+v", got)
	}
	login(200, "uma", nil, false).json("GET", "/api/datasets/"+d.ID, nil, &got)
	if !got.CanRate || got.CanManage {
		t.Fatalf("listed rater: %+v", got)
	}
	var list []struct {
		CanRate bool `json:"can_rate"`
	}
	owner.json("GET", "/api/datasets", nil, &list)
	if len(list) != 1 || list[0].CanRate {
		t.Fatalf("list for unlisted owner: %+v", list)
	}
}

// The owner picks which parts of an MR raters see; everything by default.
func TestDatasetHidden(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	rater := login(200, "uma", nil, false)
	in := validInput()
	in["hidden"] = []string{"title"}
	var d struct {
		ID     string   `json:"id"`
		Hidden []string `json:"hidden"`
	}
	if code := owner.json("POST", "/api/datasets", in, &d); code != 201 || fmt.Sprint(d.Hidden) != "[title]" {
		t.Fatalf("create: %d %v", code, d.Hidden)
	}
	path := "/api/datasets/" + d.ID
	var got struct {
		Hidden []string `json:"hidden"`
	}
	if rater.json("GET", path, nil, &got); fmt.Sprint(got.Hidden) != "[title]" {
		t.Errorf("rater sees hidden = %v", got.Hidden)
	}
	owner.json("PATCH", path, map[string]any{"name": "renamed"}, &got)
	if fmt.Sprint(got.Hidden) != "[title]" {
		t.Errorf("a PATCH without hidden changed it: %v", got.Hidden)
	}
	if code := owner.json("PATCH", path, map[string]any{"hidden": []string{}}, &got); code != 200 || got.Hidden == nil || len(got.Hidden) != 0 {
		t.Errorf("clear: %d %#v", code, got.Hidden)
	}
	all := []string{"title", "author", "description", "changes", "commits", "discussions", "forge_links"}
	for _, bad := range [][]string{{"diff"}, {"title", "title"}, all} {
		if code := owner.json("PATCH", path, map[string]any{"hidden": bad}, nil); code != 400 {
			t.Errorf("hidden %v: %d, want 400", bad, code)
		}
		in := validInput()
		in["hidden"] = bad
		if code := owner.json("POST", "/api/datasets", in, nil); code != 400 {
			t.Errorf("create with hidden %v: %d, want 400", bad, code)
		}
	}
	if code := owner.json("PATCH", path, map[string]any{"hidden": all[1:]}, &got); code != 200 || len(got.Hidden) != 6 {
		t.Errorf("all but one: %d %v", code, got.Hidden)
	}
}
