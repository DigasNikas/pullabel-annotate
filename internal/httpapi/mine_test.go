package httpapi

import (
	"fmt"
	"testing"
)

type mineJSON []struct {
	ProjectID int64   `json:"project_id"`
	MRIID     int64   `json:"mr_iid"`
	MergeSHA  string  `json:"merge_sha"`
	Label     *string `json:"label"`
	Skipped   bool    `json:"skipped"`
	At        *string `json:"at"`
}

func skipPath(id string, iid int64) string {
	return fmt.Sprintf("/api/datasets/%s/items/42/%d/skip", id, iid)
}

// A rater can take back a label or a skip, and the MR returns to their queue.
func TestUndoLabelAndSkip(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	addItems(t, owner, d.ID, ref(1), ref(2))
	r := login(200, "uma", nil, false)
	r.json("PUT", labelPath(d.ID, 1), map[string]string{"key": "low"}, nil)
	r.json("POST", skipPath(d.ID, 2), nil, nil)
	if got := queueIIDs(t, r, d.ID); len(got) != 0 {
		t.Fatalf("queue after answering = %v", got)
	}
	if code := r.json("DELETE", labelPath(d.ID, 1), nil, nil); code != 204 {
		t.Fatalf("undo label %d", code)
	}
	if code := r.json("DELETE", skipPath(d.ID, 2), nil, nil); code != 204 {
		t.Fatalf("undo skip %d", code)
	}
	if got := queueIIDs(t, r, d.ID); len(got) != 2 {
		t.Fatalf("queue after undo = %v", got)
	}
	// Taking back something that isn't there is harmless.
	if code := r.json("DELETE", labelPath(d.ID, 1), nil, nil); code != 204 {
		t.Fatalf("second undo %d", code)
	}
	if code := login(300, "nina", nil, false).json("DELETE", labelPath(d.ID, 1), nil, nil); code != 404 {
		t.Fatalf("outsider undo %d", code)
	}
}

// Each rater has one answer per MR: labeling replaces a skip, skipping replaces a label.
func TestOneAnswerPerRater(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	addItems(t, owner, d.ID, ref(1))
	r := login(200, "uma", nil, false)
	r.json("POST", skipPath(d.ID, 1), nil, nil)
	r.json("PUT", labelPath(d.ID, 1), map[string]string{"key": "high"}, nil)
	var mine mineJSON
	r.json("GET", "/api/datasets/"+d.ID+"/mine", nil, &mine)
	if len(mine) != 1 || mine[0].Skipped || mine[0].Label == nil || *mine[0].Label != "high" {
		t.Fatalf("after skip then label: %+v", mine)
	}
	r.json("POST", skipPath(d.ID, 1), nil, nil)
	r.json("GET", "/api/datasets/"+d.ID+"/mine", nil, &mine)
	if len(mine) != 1 || !mine[0].Skipped || mine[0].Label != nil {
		t.Fatalf("after label then skip: %+v", mine)
	}
}

// "Your labels" lists only your own answers, newest first.
func TestMineIsOnlyYours(t *testing.T) {
	_, _, login := newTestServer(t)
	owner := login(100, "olivia", nil, false)
	d := createDataset(t, owner)
	addItems(t, owner, d.ID, ref(1), ref(2), ref(3))
	r := login(200, "uma", nil, false)
	other := login(300, "pat", []string{"acme/platform"}, false)
	other.json("PUT", labelPath(d.ID, 3), map[string]string{"key": "low"}, nil)
	r.json("PUT", labelPath(d.ID, 1), map[string]string{"key": "medium"}, nil)
	r.json("POST", skipPath(d.ID, 2), nil, nil)
	var mine mineJSON
	if code := r.json("GET", "/api/datasets/"+d.ID+"/mine", nil, &mine); code != 200 {
		t.Fatalf("mine %d", code)
	}
	if len(mine) != 2 || mine[0].MRIID != 2 || !mine[0].Skipped || mine[1].MRIID != 1 || *mine[1].Label != "medium" {
		t.Fatalf("mine = %+v", mine)
	}
	if mine[1].MergeSHA != "abcdef1" || mine[1].At == nil {
		t.Errorf("fields = %+v", mine[1])
	}
	if code := owner.json("GET", "/api/datasets/"+d.ID+"/mine", nil, nil); code != 403 {
		t.Errorf("non-rater owner %d", code)
	}
}
