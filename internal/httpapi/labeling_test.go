package httpapi

import (
	"fmt"
	"strings"
	"testing"
)

func ref(iid int64) map[string]any {
	return map[string]any{"project_id": 42, "mr_iid": iid, "merge_sha": "abcdef1", "sampled_by": "random"}
}

func addItems(t *testing.T, c *client, id string, refs ...map[string]any) {
	t.Helper()
	if code := c.json("POST", "/api/datasets/"+id+"/items", map[string]any{"items": refs}, nil); code != 200 {
		t.Fatalf("add items %d", code)
	}
}

type queueJSON struct {
	Items []map[string]any `json:"items"`
}

func queueIIDs(t *testing.T, c *client, id string) []int64 {
	t.Helper()
	var q queueJSON
	if code := c.json("GET", "/api/datasets/"+id+"/queue", nil, &q); code != 200 {
		t.Fatalf("queue %d", code)
	}
	var out []int64
	for _, it := range q.Items {
		out = append(out, int64(it["mr_iid"].(float64)))
	}
	return out
}

func labelPath(id string, iid int64) string {
	return fmt.Sprintf("/api/datasets/%s/items/42/%d/label", id, iid)
}

func TestAddItemsOwnerOnly(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	body := map[string]any{"items": []map[string]any{ref(1), ref(2)}}
	if code := login(200, "uma", nil, false).json("POST", "/api/datasets/"+d.ID+"/items", body, nil); code != 403 {
		t.Fatalf("rater add %d", code)
	}
	var res struct{ Added, Skipped int }
	if code := owner.json("POST", "/api/datasets/"+d.ID+"/items", body, &res); code != 200 || res.Added != 2 || res.Skipped != 0 {
		t.Fatalf("owner add %d %+v", code, res)
	}
}

func TestAddItemsValidation(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	with := func(k string, v any) map[string]any { r := ref(1); r[k] = v; return r }
	many := make([]map[string]any, 1001)
	for i := range many {
		many[i] = ref(int64(i + 1))
	}
	cases := map[string][]map[string]any{
		"project not in sources": {with("project_id", 7)},
		"bad sha":                {with("merge_sha", "XYZ")},
		"short sha":              {with("merge_sha", "abc12")},
		"sampled_by":             {with("sampled_by", "stratified")},
		"iid zero":               {with("mr_iid", 0)},
		"too many":               many,
		"empty":                  {},
	}
	for name, items := range cases {
		t.Run(name, func(t *testing.T) {
			if code := owner.json("POST", "/api/datasets/"+d.ID+"/items", map[string]any{"items": items}, nil); code != 400 {
				t.Fatalf("status %d", code)
			}
		})
	}
}

func TestQueueBlind(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	addItems(t, owner, d.ID, ref(1), ref(2))
	a := login(200, "uma", nil, false)
	if code := a.json("PUT", labelPath(d.ID, 1), map[string]string{"key": "high"}, nil); code != 204 {
		t.Fatalf("label %d", code)
	}
	b := login(300, "sam", []string{"acme/platform"}, false)
	res := b.do("GET", "/api/datasets/"+d.ID+"/queue", nil)
	body := readBody(t, res)
	for _, leak := range []string{"high", `"key"`, `"label"`, "rater"} {
		if strings.Contains(body, leak) {
			t.Fatalf("queue leaks %q: %s", leak, body)
		}
	}
	if got := queueIIDs(t, b, d.ID); len(got) != 2 {
		t.Fatalf("rater B queue = %v, want both items", got)
	}
}

func TestLabelFlow(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	addItems(t, owner, d.ID, ref(1), ref(2))
	r := login(200, "uma", nil, false)
	if code := r.json("PUT", labelPath(d.ID, 1), map[string]string{"key": "low"}, nil); code != 204 {
		t.Fatalf("label %d", code)
	}
	if got := queueIIDs(t, r, d.ID); len(got) != 1 || got[0] != 2 {
		t.Fatalf("queue = %v", got)
	}
	var got datasetJSON
	r.json("GET", "/api/datasets/"+d.ID, nil, &got)
	if got.Progress.Mine != 1 || got.Progress.Items != 2 {
		t.Fatalf("progress = %+v", got.Progress)
	}
	// Owners rate too.
	if code := owner.json("PUT", labelPath(d.ID, 1), map[string]string{"key": "low"}, nil); code != 204 {
		t.Fatalf("owner label %d", code)
	}
}

func TestLabelErrors(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	addItems(t, owner, d.ID, ref(1))
	owner.json("PATCH", "/api/datasets/"+d.ID+"/keys/low", map[string]bool{"retired": true}, nil)
	r := login(200, "uma", nil, false)
	if code := r.json("PUT", labelPath(d.ID, 1), map[string]string{"key": "low"}, nil); code != 409 {
		t.Errorf("retired key %d", code)
	}
	if code := r.json("PUT", labelPath(d.ID, 99), map[string]string{"key": "high"}, nil); code != 404 {
		t.Errorf("unknown item %d", code)
	}
	if code := r.json("PUT", "/api/datasets/"+d.ID+"/items/42/abc/label", map[string]string{"key": "high"}, nil); code != 400 {
		t.Errorf("bad iid %d", code)
	}
	admin := login(500, "ada", nil, true)
	if code := admin.json("PUT", labelPath(d.ID, 1), map[string]string{"key": "high"}, nil); code != 403 {
		t.Errorf("non-member admin label %d", code)
	}
	if code := admin.json("GET", "/api/datasets/"+d.ID+"/queue", nil, nil); code != 403 {
		t.Errorf("non-member admin queue %d", code)
	}
	if code := login(400, "nina", nil, false).json("PUT", labelPath(d.ID, 1), map[string]string{"key": "high"}, nil); code != 404 {
		t.Errorf("outsider label %d", code)
	}
}

func TestSkip(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	addItems(t, owner, d.ID, ref(1), ref(2))
	r := login(200, "uma", nil, false)
	if code := r.json("POST", fmt.Sprintf("/api/datasets/%s/items/42/1/skip", d.ID), nil, nil); code != 204 {
		t.Fatalf("skip %d", code)
	}
	if got := queueIIDs(t, r, d.ID); len(got) != 1 || got[0] != 2 {
		t.Fatalf("skipper queue = %v", got)
	}
	if got := queueIIDs(t, owner, d.ID); len(got) != 2 {
		t.Fatalf("other rater queue = %v", got)
	}
}

func TestQueueLimit(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	addItems(t, owner, d.ID, ref(1), ref(2), ref(3))
	var q queueJSON
	owner.json("GET", "/api/datasets/"+d.ID+"/queue?limit=2", nil, &q)
	if len(q.Items) != 2 {
		t.Fatalf("limit ignored: %d", len(q.Items))
	}
	if code := owner.json("GET", "/api/datasets/"+d.ID+"/queue?limit=101", nil, nil); code != 400 {
		t.Fatalf("limit 101 %d", code)
	}
}

func TestQueueExclude(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	addItems(t, owner, d.ID, ref(1), ref(2), ref(3))
	var q queueJSON
	if code := owner.json("GET", "/api/datasets/"+d.ID+"/queue?exclude=42:1,42:3", nil, &q); code != 200 {
		t.Fatalf("exclude %d", code)
	}
	if len(q.Items) != 1 || q.Items[0]["mr_iid"] != float64(2) {
		t.Fatalf("queue = %+v", q.Items)
	}
	for _, bad := range []string{"42-1", "42:x", "42:1,", strings.Repeat("42:1,", 200) + "42:1"} {
		if code := owner.json("GET", "/api/datasets/"+d.ID+"/queue?exclude="+bad, nil, nil); code != 400 {
			t.Errorf("exclude %.20q: %d", bad, code)
		}
	}
}
