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
		{ProjectID: 42, MRIID: 8, MergeSHA: "abcdef2", SampledBy: "manual"},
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
	want := `{"format":3,"dataset":"risk","forge":"gitlab","project_id":42,"mr_iid":7,"merge_sha":"abcdef1","head_sha":"1111111","base_sha":"2222222","rater":"gitlab:1","label":"low","labeled_at":"2026-11-30T14:02:11Z","skipped":false,"skipped_at":null,"sampled_by":"random"}`
	if lines[0] != want {
		t.Fatalf("line 0 =\n%s\nwant\n%s", lines[0], want)
	}
	// MRs added before revisions were kept have none.
	if !strings.Contains(lines[3], `"head_sha":null,"base_sha":null`) {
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
	st.AddItems(ctx, d.ID, []store.Item{{ProjectID: 42, MRIID: 7, MergeSHA: "abcdef1", SampledBy: "all"}})
	r := login(200, "uma", nil, false)
	if code := r.json("POST", "/api/datasets/"+d.ID+"/items/42/7/skip", nil, nil); code != 204 {
		t.Fatalf("skip %d", code)
	}
	lines := strings.Split(strings.TrimRight(readBody(t, owner.do("GET", "/api/datasets/"+d.ID+"/export", nil)), "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("lines = %q", lines)
	}
	want := `{"format":3,"dataset":"risk","forge":"gitlab","project_id":42,"mr_iid":7,"merge_sha":"abcdef1","head_sha":null,"base_sha":null,"rater":"gitlab:200","label":null,"labeled_at":null,"skipped":true,"skipped_at":"`
	if !strings.HasPrefix(lines[0], want) || !strings.HasSuffix(lines[0], `Z","sampled_by":"all"}`) {
		t.Fatalf("skip row =\n%s\nwant prefix\n%s", lines[0], want)
	}
}

func TestExportHistory(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	addItems(t, owner, d.ID, ref(7))
	rater := login(200, "uma", nil, false)
	rater.json("PUT", labelPath(d.ID, 7), map[string]string{"key": "low"}, nil)
	rater.json("PUT", labelPath(d.ID, 7), map[string]string{"key": "high"}, nil)

	plain := readBody(t, owner.do("GET", "/api/datasets/"+d.ID+"/export", nil))
	if strings.Contains(plain, "replaced") || strings.Count(plain, "\n") != 1 {
		t.Fatalf("plain export = %s", plain)
	}
	if code := rater.json("GET", "/api/datasets/"+d.ID+"/export?history=1", nil, nil); code != 403 {
		t.Fatalf("rater history export %d", code)
	}
	res := owner.do("GET", "/api/datasets/"+d.ID+"/export?history=1", nil)
	if cd := res.Header.Get("Content-Disposition"); cd != `attachment; filename="`+d.ID+`-history.jsonl"` {
		t.Errorf("content-disposition %q", cd)
	}
	lines := strings.Split(strings.TrimRight(readBody(t, res), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %q", lines)
	}
	if !strings.Contains(lines[0], `"label":"low"`) || !strings.Contains(lines[0], `"replaced_by":"label"`) || strings.Contains(lines[0], `"replaced_at":null`) {
		t.Errorf("replaced row = %s", lines[0])
	}
	if !strings.HasSuffix(lines[1], `"sampled_by":"random","replaced_at":null,"replaced_by":null}`) || !strings.Contains(lines[1], `"label":"high"`) {
		t.Errorf("current row = %s", lines[1])
	}
}
