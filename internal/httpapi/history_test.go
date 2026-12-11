package httpapi

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

type historyJSON []struct {
	At     string         `json:"at"`
	By     map[string]any `json:"by"`
	Kind   string         `json:"kind"`
	Detail map[string]any `json:"detail"`
}

func history(t *testing.T, c *client, id string) historyJSON {
	t.Helper()
	var h historyJSON
	if code := c.json("GET", "/api/datasets/"+id+"/history", nil, &h); code != 200 {
		t.Fatalf("history %d", code)
	}
	return h
}

func TestDatasetHistoryTellsTheStory(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)

	members := []map[string]string{{"kind": "group", "ref": "acme/platform"}, {"kind": "user", "ref": "300"}}
	if code := owner.json("PATCH", "/api/datasets/"+d.ID, map[string]any{"name": "risk v2", "source_project_ids": []int64{42, 43}, "members": members}, nil); code != 200 {
		t.Fatalf("patch %d", code)
	}
	owner.json("POST", "/api/datasets/"+d.ID+"/keys", map[string]string{"key": "unsure"}, nil)
	owner.json("PATCH", "/api/datasets/"+d.ID+"/keys/unsure", map[string]bool{"retired": true}, nil)
	owner.json("PATCH", "/api/datasets/"+d.ID+"/keys/unsure", map[string]bool{"retired": false}, nil)
	owner.json("DELETE", "/api/datasets/"+d.ID+"/keys/unsure", nil, nil)
	search := map[string]any{
		"project_ids": []int64{42}, "merged_after": "2026-01-01", "merged_before": "2026-04-01",
		"target_branch": "main", "sampling": "random", "requested": 2, "found": 180, "without_sha": 1,
	}
	if code := owner.json("POST", "/api/datasets/"+d.ID+"/items", map[string]any{"items": []any{ref(1), ref(2)}, "search": search}, nil); code != 200 {
		t.Fatalf("add items %d", code)
	}

	h := history(t, owner, d.ID)
	var kinds []string
	for _, e := range h {
		kinds = append(kinds, e.Kind)
	}
	want := []string{"mrs_added", "label_deleted", "label_restored", "label_retired", "label_added", "raters_changed", "projects_changed", "renamed", "created"}
	if fmt.Sprint(kinds) != fmt.Sprint(want) {
		t.Fatalf("kinds = %v\nwant    %v", kinds, want)
	}
	if h[0].By["username"] != "olivia" || h[0].By["id"] != float64(100) || h[0].At == "" {
		t.Errorf("actor = %v at %q", h[0].By, h[0].At)
	}
	added := h[0].Detail
	if added["added"] != float64(2) || added["found"] != float64(180) || added["target_branch_filter"] != true || added["target_branch"] != nil || added["sampling"] != "random" {
		t.Errorf("mrs_added = %v", added)
	}
	if r := h[6].Detail; fmt.Sprint(r["added"]) != "[43]" || fmt.Sprint(r["removed"]) != "[]" {
		t.Errorf("projects_changed = %v", r)
	}
	if r := h[5].Detail; fmt.Sprint(r["added"]) != "[map[kind:user ref:300]]" || fmt.Sprint(r["removed"]) != "[map[kind:user ref:200]]" {
		t.Errorf("raters_changed = %v", r)
	}
	if r := h[7].Detail; r["from"] != "risk" || r["to"] != "risk v2" {
		t.Errorf("renamed = %v", r)
	}
	if c := h[8].Detail; fmt.Sprint(c["labels"]) != "[low medium high]" || fmt.Sprint(c["project_ids"]) != "[42]" {
		t.Errorf("created = %v", c)
	}
}

func TestDatasetHistoryOnlyForOwnersAndAdmins(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	if code := login(200, "uma", nil, false).json("GET", "/api/datasets/"+d.ID+"/history", nil, nil); code != 403 {
		t.Errorf("rater %d", code)
	}
	if code := login(500, "ada", nil, true).json("GET", "/api/datasets/"+d.ID+"/history", nil, nil); code != 200 {
		t.Errorf("admin %d", code)
	}
}

func TestAddItemsRecordsHandPickedMRs(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	item := map[string]any{"project_id": 42, "mr_iid": 1, "merge_sha": "abcdef1", "sampled_by": "manual"}
	search := map[string]any{"project_ids": []int64{42}, "sampling": "manual", "found": 4}
	if code := owner.json("POST", "/api/datasets/"+d.ID+"/items", map[string]any{"items": []any{item}, "search": search}, nil); code != 200 {
		t.Fatalf("add hand-picked: %d", code)
	}
	if got := history(t, owner, d.ID)[0].Detail; got["sampling"] != "manual" || got["found"] != float64(4) {
		t.Errorf("history = %v", got)
	}
}

func TestAddItemsRejectsABadSearch(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	for name, search := range map[string]map[string]any{
		"unknown field":  {"query": "x"},
		"bad sampling":   {"sampling": "some"},
		"negative count": {"found": -1},
	} {
		if code := owner.json("POST", "/api/datasets/"+d.ID+"/items", map[string]any{"items": []any{ref(1)}, "search": search}, nil); code != 400 {
			t.Errorf("%s: %d", name, code)
		}
	}
	if got := len(history(t, owner, d.ID)); got != 1 {
		t.Errorf("rejected imports left history entries: %d", got)
	}
}

// The history keeps no branch names (schema.sql: never store them) and no
// free text: only that a branch filter was used, and dates as dates.
func TestAddItemsHistoryHasNoBranchOrFreeText(t *testing.T) {
	_, st, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	add := func(iid int64, search map[string]any) int {
		return owner.json("POST", "/api/datasets/"+d.ID+"/items", map[string]any{"items": []any{ref(iid)}, "search": search}, nil)
	}
	if code := add(1, map[string]any{"target_branch": "Fix CVE in auth", "merged_after": "2026-01-01"}); code != 200 {
		t.Fatalf("add %d", code)
	}
	evs, err := st.ListEvents(context.Background(), d.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		if strings.Contains(fmt.Sprint(e.Detail), "CVE") {
			t.Errorf("event %s stores the branch name: %v", e.Kind, e.Detail)
		}
	}
	for _, bad := range []map[string]any{
		{"merged_after": "Fix CVE in auth"},
		{"merged_before": "2026-13-01"},
		{"merged_after": "2026-01-01T00:00:00Z"},
	} {
		if code := add(2, bad); code != 400 {
			t.Errorf("search %v: %d, want 400", bad, code)
		}
	}
}

// Changing what raters see is recorded; a PATCH that leaves it alone isn't.
func TestHistoryRecordsViewChanges(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	path := "/api/datasets/" + d.ID
	owner.json("PATCH", path, map[string]any{"hidden": []string{"discussions", "forge_links"}}, nil)
	owner.json("PATCH", path, map[string]any{"name": "risk v2", "hidden": []string{"discussions", "forge_links"}}, nil)
	h := history(t, owner, d.ID)
	if h[0].Kind != "renamed" || h[1].Kind != "view_changed" || fmt.Sprint(h[1].Detail["hidden"]) != "[discussions forge_links]" {
		t.Fatalf("history = %+v", h[:2])
	}
	for _, e := range h[2:] {
		if e.Kind == "view_changed" {
			t.Errorf("unexpected %+v", e)
		}
	}
}

// The filters that narrowed a search are recorded as what was filtered on,
// numbers and choices only.
func TestAddItemsHistoryKeepsFilters(t *testing.T) {
	_, st, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	add := func(iid int64, filters any) int {
		return owner.json("POST", "/api/datasets/"+d.ID+"/items", map[string]any{"items": []any{ref(iid)}, "search": map[string]any{"filters": filters}}, nil)
	}
	good := map[string]any{"title": "exclude", "authors_left_out": 2, "description": true, "min_comments": 1, "min_files": 1, "max_files": 30, "matched": 12}
	if code := add(1, good); code != 200 {
		t.Fatalf("add %d", code)
	}
	evs, err := st.ListEvents(context.Background(), d.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprint(evs[0].Detail["filters"])
	for _, want := range []string{"title:exclude", "authors_left_out:2", "description:true", "min_comments:1", "max_files:30", "matched:12"} {
		if !strings.Contains(got, want) {
			t.Errorf("filters = %s, want %s in it", got, want)
		}
	}
	for _, bad := range []map[string]any{
		{"title": "Bump"},
		{"min_comments": -1},
		{"words": "Bump"},
	} {
		if code := add(2, bad); code != 400 {
			t.Errorf("filters %v: %d, want 400", bad, code)
		}
	}
}
