package httpapi

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

func TestExportOwnerOnly(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	path := "/api/datasets/" + d.ID + "/export"
	if code := login(200, "uma", nil, false).json("GET", path, nil, nil); code != 403 {
		t.Fatalf("rater export %d", code)
	}
	if code := login(500, "ada", nil, true).json("GET", path, nil, nil); code != 200 {
		t.Fatalf("admin export %d", code)
	}
}

func TestExportRows(t *testing.T) {
	_, st, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	ctx := context.Background()
	st.AddItems(ctx, d.ID, []store.Item{
		{ProjectID: 42, MRIID: 7, MergeSHA: "abcdef1", HeadSHA: "1111111", BaseSHA: "2222222", SampledBy: "random"},
		{ProjectID: 42, MRIID: 8, MergeSHA: "abcdef2", HeadSHA: "3333333", SampledBy: "manual"},
	})
	at := time.Date(2026, 11, 30, 14, 2, 11, 500, time.UTC)
	for _, l := range []struct {
		iid, rater int64
		key        string
	}{{7, 1, "low"}, {7, 2, "high"}, {8, 1, "medium"}, {8, 2, "low"}} {
		if err := st.SetLabel(ctx, d.ID, 42, l.iid, l.rater, l.key, at); err != nil {
			t.Fatal(err)
		}
	}
	res := owner.do("GET", "/api/datasets/"+d.ID+"/export", nil)
	if ct := res.Header.Get("Content-Type"); ct != "application/x-ndjson" {
		t.Errorf("content-type %q", ct)
	}
	if cd := res.Header.Get("Content-Disposition"); cd != `attachment; filename="`+d.ID+`.jsonl"` {
		t.Errorf("content-disposition %q", cd)
	}
	lines := strings.Split(strings.TrimRight(readBody(t, res), "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("lines = %d: %q", len(lines), lines)
	}
	want := `{"format":4,"dataset":"risk","forge":"gitlab","forge_url":"https://gitlab.example.com","project_id":42,"mr_iid":7,"merge_sha":"abcdef1","head_sha":"1111111","base_sha":"2222222","rater":"gitlab:1","label":"low","labeled_at":"2026-11-30T14:02:11Z","skipped":false,"skipped_at":null,"sampled_by":"random"}`
	if lines[0] != want {
		t.Fatalf("line 0 =\n%s\nwant\n%s", lines[0], want)
	}
	// The forge's search didn't give this one's base commit.
	if !strings.Contains(lines[3], `"head_sha":"3333333","base_sha":null`) {
		t.Fatalf("line 3 = %s", lines[3])
	}
	if !strings.Contains(lines[3], `"mr_iid":8`) || !strings.Contains(lines[3], `"rater":"gitlab:2"`) || !strings.Contains(lines[3], `"sampled_by":"manual"`) {
		t.Fatalf("line 3 = %s", lines[3])
	}
}

func TestExportEmpty(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	res := owner.do("GET", "/api/datasets/"+d.ID+"/export", nil)
	if body := readBody(t, res); res.StatusCode != 200 || body != "" {
		t.Fatalf("status %d body %q", res.StatusCode, body)
	}
}

func TestExportSkipRows(t *testing.T) {
	_, st, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	ctx := context.Background()
	st.AddItems(ctx, d.ID, []store.Item{{ProjectID: 42, MRIID: 7, MergeSHA: "abcdef1", HeadSHA: "1111111", SampledBy: "all"}})
	r := login(200, "uma", nil, false)
	if code := r.json("POST", "/api/datasets/"+d.ID+"/items/42/7/skip", nil, nil); code != 204 {
		t.Fatalf("skip %d", code)
	}
	lines := strings.Split(strings.TrimRight(readBody(t, owner.do("GET", "/api/datasets/"+d.ID+"/export", nil)), "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("lines = %q", lines)
	}
	want := `{"format":4,"dataset":"risk","forge":"gitlab","forge_url":"https://gitlab.example.com","project_id":42,"mr_iid":7,"merge_sha":"abcdef1","head_sha":"1111111","base_sha":null,"rater":"gitlab:200","label":null,"labeled_at":null,"skipped":true,"skipped_at":"`
	if !strings.HasPrefix(lines[0], want) || !strings.HasSuffix(lines[0], `Z","sampled_by":"all"}`) {
		t.Fatalf("skip row =\n%s\nwant prefix\n%s", lines[0], want)
	}
}

// A manager who also rates can't export, and so see the other raters'
// labels, until they've labeled or skipped every MR themselves.
func TestExportWaitsForManagerWhoRates(t *testing.T) {
	_, st, login := newTestServer(t)
	ctx := context.Background()
	owner := login(100, "olivia", nil, false)
	in := validInput()
	in["members"] = []map[string]string{{"kind": "user", "ref": "100"}, {"kind": "group", "ref": "acme/platform"}}
	var d datasetJSON
	if code := owner.json("POST", "/api/datasets", in, &d); code != 201 {
		t.Fatalf("create: %d", code)
	}
	admin := login(500, "ada", []string{"acme/platform"}, true)
	outsider := login(600, "otto", nil, true) // an admin who doesn't rate
	st.AddItems(ctx, d.ID, itemsFor(42, 7, 8))
	st.SetLabel(ctx, d.ID, 42, 7, 200, "high", time.Now())

	path := "/api/datasets/" + d.ID + "/export"
	canExport := func(c *client) bool {
		var got struct {
			CanExport bool `json:"can_export"`
		}
		c.json("GET", "/api/datasets/"+d.ID, nil, &got)
		var list []struct {
			ID        string `json:"id"`
			CanExport bool   `json:"can_export"`
		}
		c.json("GET", "/api/datasets", nil, &list)
		if len(list) != 1 || list[0].CanExport != got.CanExport {
			t.Errorf("list and dataset disagree on can_export: %+v vs %v", list, got.CanExport)
		}
		return got.CanExport
	}
	for name, c := range map[string]*client{"owner": owner, "admin": admin} {
		if code := c.json("GET", path, nil, nil); code != 403 {
			t.Errorf("%s who rates, before finishing: export %d, want 403", name, code)
		}
		if canExport(c) {
			t.Errorf("%s: can_export before finishing", name)
		}
	}
	if code := outsider.json("GET", path, nil, nil); code != 200 || !canExport(outsider) {
		t.Errorf("admin who doesn't rate: export %d", code)
	}

	// The owner labels one and skips the other; the admin labels both.
	st.SetLabel(ctx, d.ID, 42, 7, 100, "low", time.Now())
	st.Skip(ctx, d.ID, 42, 8, 100, time.Now(), "")
	st.SetLabel(ctx, d.ID, 42, 7, 500, "low", time.Now())
	st.SetLabel(ctx, d.ID, 42, 8, 500, "low", time.Now())
	for name, c := range map[string]*client{"owner": owner, "admin": admin} {
		if code := c.json("GET", path, nil, nil); code != 200 {
			t.Errorf("%s who rates, after finishing: export %d, want 200", name, code)
		}
		if !canExport(c) {
			t.Errorf("%s: no can_export after finishing", name)
		}
	}
}

// What raters saw isn't part of the export.
func TestExportLeavesOutWhatRatersSaw(t *testing.T) {
	_, st, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	owner.json("PATCH", "/api/datasets/"+d.ID, map[string]any{"hidden": []string{"title"}}, nil)
	ctx := context.Background()
	st.AddItems(ctx, d.ID, itemsFor(42, 7))
	st.SetLabel(ctx, d.ID, 42, 7, 1, "low", time.Now())
	body := readBody(t, owner.do("GET", "/api/datasets/"+d.ID+"/export", nil))
	if body == "" || strings.Contains(body, "hidden") || strings.Contains(body, "title") {
		t.Fatalf("export = %s", body)
	}
}
