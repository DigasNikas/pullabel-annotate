package httpapi

import (
	"encoding/json"
	"fmt"
	"regexp"
	"testing"
)

type progressJSON struct {
	Items  int `json:"items"`
	Raters []struct {
		RaterID int64 `json:"rater_id"`
		Labeled int   `json:"labeled"`
		Skipped int   `json:"skipped"`
	} `json:"raters"`
	MRs []struct {
		ProjectID int64  `json:"project_id"`
		MRIID     int64  `json:"mr_iid"`
		MergeSHA  string `json:"merge_sha"`
		Labels    int    `json:"labels"`
		Skips     int    `json:"skips"`
		NoAccess  int    `json:"no_access"`
	} `json:"mrs"`
}

// The owner sees counts per MR and per rater, never what anyone answered.
func TestProgressReport(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	addItems(t, owner, d.ID, ref(1), ref(2), ref(3))
	a := login(200, "uma", nil, false)
	b := login(300, "pat", []string{"acme/platform"}, false)
	a.json("PUT", labelPath(d.ID, 1), map[string]string{"key": "low"}, nil)
	if code := a.json("POST", skipPath(d.ID, 2), map[string]string{"reason": "no_access"}, nil); code != 204 {
		t.Fatalf("skip with reason %d", code)
	}
	b.json("PUT", labelPath(d.ID, 1), map[string]string{"key": "high"}, nil)
	b.json("POST", skipPath(d.ID, 2), nil, nil)

	var p progressJSON
	res := owner.do("GET", "/api/datasets/"+d.ID+"/progress", nil)
	body := readBody(t, res)
	if res.StatusCode != 200 {
		t.Fatalf("progress %d", res.StatusCode)
	}
	if err := jsonUnmarshal(body, &p); err != nil {
		t.Fatal(err)
	}
	if p.Items != 3 || len(p.MRs) != 3 {
		t.Fatalf("progress = %+v", p)
	}
	got := fmt.Sprint(p.MRs[0].Labels, p.MRs[0].Skips, p.MRs[1].Labels, p.MRs[1].Skips, p.MRs[1].NoAccess, p.MRs[2].Labels, p.MRs[2].Skips)
	if got != "2 0 0 2 1 0 0" {
		t.Fatalf("per-MR counts = %s (%+v)", got, p.MRs)
	}
	if p.MRs[0].MRIID != 1 || p.MRs[0].MergeSHA != "abcdef1" {
		t.Errorf("mr fields = %+v", p.MRs[0])
	}
	if len(p.Raters) != 2 || p.Raters[0].RaterID != 200 || p.Raters[0].Labeled != 1 || p.Raters[0].Skipped != 1 {
		t.Fatalf("raters = %+v", p.Raters)
	}
	for _, leak := range []string{"low", "high", "uma", "pat"} {
		if containsWord(body, leak) {
			t.Errorf("progress leaks %q: %s", leak, body)
		}
	}
	if code := a.json("GET", "/api/datasets/"+d.ID+"/progress", nil, nil); code != 403 {
		t.Errorf("rater progress %d", code)
	}
}

func TestSkipReasons(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	addItems(t, owner, d.ID, ref(1))
	r := login(200, "uma", nil, false)
	if code := r.json("POST", skipPath(d.ID, 1), map[string]string{"reason": "bored"}, nil); code != 400 {
		t.Errorf("unknown reason %d", code)
	}
	if code := r.json("POST", skipPath(d.ID, 1), nil, nil); code != 204 {
		t.Errorf("skip without a body %d", code)
	}
}

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }

func containsWord(s, w string) bool { return regexp.MustCompile(`\b` + w + `\b`).MatchString(s) }
