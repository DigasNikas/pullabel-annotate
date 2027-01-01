package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/auth"
	"github.com/DigasNikas/pullabel-annotate/internal/httpx"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

var shaPattern = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// Up to 10,000 MRs per request (about 1.2 MB of JSON), so one import is
// usually one request and one history entry.
const (
	maxItemsPerRequest = 10000
	maxItemsBody       = 4 << 20
)

func (s *server) labelingRoutes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	h := func(f http.HandlerFunc) http.Handler { return req(f) }
	mux.Handle("GET /api/datasets/{id}/items", h(s.listItems))
	mux.Handle("POST /api/datasets/{id}/items", h(s.addItems))
	mux.Handle("GET /api/datasets/{id}/queue", h(s.queue))
	mux.Handle("PUT /api/datasets/{id}/items/{project_id}/{mr_iid}/label", h(s.label))
	mux.Handle("POST /api/datasets/{id}/items/{project_id}/{mr_iid}/skip", h(s.skip))
	// Taking an answer back, and seeing your own answers again.
	mux.Handle("DELETE /api/datasets/{id}/items/{project_id}/{mr_iid}/label", h(s.unlabel))
	mux.Handle("DELETE /api/datasets/{id}/items/{project_id}/{mr_iid}/skip", h(s.unskip))
	mux.Handle("GET /api/datasets/{id}/mine", h(s.mine))
}

// itemRef names an MR and the commits it had when it was added. Not every
// forge's search gives the base commit, so it's the only one that may be
// missing.
type itemRef struct {
	ProjectID int64  `json:"project_id"`
	MRIID     int64  `json:"mr_iid"`
	MergeSHA  string `json:"merge_sha"`
	HeadSHA   string `json:"head_sha"`
	BaseSHA   string `json:"base_sha,omitempty"`
	SampledBy string `json:"sampled_by,omitempty"`
}

func (s *server) addItems(w http.ResponseWriter, r *http.Request) {
	u, d, _, ok := s.loadDataset(w, r)
	if !ok {
		return
	}
	if !canManage(u, d) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}
	var in struct {
		Items  []itemRef    `json:"items"`
		Search *searchInput `json:"search"`
	}
	if err := httpx.ReadJSONLimit(r, &in, maxItemsBody); err != nil || len(in.Items) < 1 || len(in.Items) > maxItemsPerRequest {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	detail, ok := in.Search.detail()
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	items := make([]store.Item, 0, len(in.Items))
	for _, it := range in.Items {
		if !slices.Contains(d.SourceProjectIDs, it.ProjectID) || it.MRIID <= 0 ||
			!shaPattern.MatchString(it.MergeSHA) || !shaPattern.MatchString(it.HeadSHA) ||
			(it.BaseSHA != "" && !shaPattern.MatchString(it.BaseSHA)) ||
			(it.SampledBy != "all" && it.SampledBy != "random" && it.SampledBy != "manual") {
			httpx.WriteError(w, http.StatusBadRequest, "invalid")
			return
		}
		items = append(items, store.Item{ProjectID: it.ProjectID, MRIID: it.MRIID, MergeSHA: it.MergeSHA, HeadSHA: it.HeadSHA, BaseSHA: it.BaseSHA, SampledBy: it.SampledBy})
	}
	added, skipped, err := s.st.AddItems(r.Context(), d.ID, items, s.event(u, "mrs_added", detail))
	if err != nil {
		internalError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]int{"added": added, "skipped": skipped})
}

// listItems names the MRs already in a dataset, so the edit page can tell
// which of the ones it finds are new.
func (s *server) listItems(w http.ResponseWriter, r *http.Request) {
	u, d, _, ok := s.loadDataset(w, r)
	if !ok {
		return
	}
	if !canManage(u, d) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}
	keys, err := s.st.ItemKeys(r.Context(), d.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string][]store.ItemKey{"items": keys})
}

// rater loads the dataset and checks the caller may label in it.
func (s *server) rater(w http.ResponseWriter, r *http.Request) (auth.User, store.Dataset, bool) {
	u, d, _, ok := s.loadDataset(w, r)
	if !ok {
		return u, d, false
	}
	if !canRate(u, d) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return u, d, false
	}
	return u, d, true
}

func (s *server) queue(w http.ResponseWriter, r *http.Request) {
	u, d, ok := s.rater(w, r)
	if !ok {
		return
	}
	limit := 20
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid")
			return
		}
		limit = n
	}
	items, err := s.st.Queue(r.Context(), d.ID, u.ID, limit)
	if err != nil {
		internalError(w, err)
		return
	}
	out := make([]itemRef, 0, len(items))
	for _, it := range items {
		out = append(out, itemRef{ProjectID: it.ProjectID, MRIID: it.MRIID, MergeSHA: it.MergeSHA, HeadSHA: it.HeadSHA, BaseSHA: it.BaseSHA})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string][]itemRef{"items": out})
}

func itemPath(r *http.Request) (projectID, mrIID int64, ok bool) {
	p, err1 := strconv.ParseInt(r.PathValue("project_id"), 10, 64)
	m, err2 := strconv.ParseInt(r.PathValue("mr_iid"), 10, 64)
	return p, m, err1 == nil && err2 == nil && p > 0 && m > 0
}

func (s *server) label(w http.ResponseWriter, r *http.Request) {
	u, d, ok := s.rater(w, r)
	if !ok {
		return
	}
	projectID, mrIID, ok := itemPath(r)
	var in struct {
		Key string `json:"key"`
	}
	if !ok || httpx.ReadJSON(r, &in) != nil || in.Key == "" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	writeStoreResult(w, s.st.SetLabel(r.Context(), d.ID, projectID, mrIID, u.ID, in.Key, s.now()), http.StatusNoContent)
}

func (s *server) skip(w http.ResponseWriter, r *http.Request) {
	u, d, ok := s.rater(w, r)
	if !ok {
		return
	}
	projectID, mrIID, ok := itemPath(r)
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	// The body is optional: {"reason": "no_access"} when the rater couldn't open the MR.
	var in struct {
		Reason string `json:"reason"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil && !errors.Is(err, io.EOF) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	if in.Reason != "" && in.Reason != store.SkipNoAccess {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	writeStoreResult(w, s.st.Skip(r.Context(), d.ID, projectID, mrIID, u.ID, s.now(), in.Reason), http.StatusNoContent)
}

func (s *server) unlabel(w http.ResponseWriter, r *http.Request) {
	s.takeBack(w, r, s.st.DeleteLabel)
}

func (s *server) unskip(w http.ResponseWriter, r *http.Request) {
	s.takeBack(w, r, s.st.DeleteSkip)
}

// takeBack removes the caller's own label or skip on an MR, so it returns to
// their queue. Removing one that isn't there is fine.
func (s *server) takeBack(w http.ResponseWriter, r *http.Request, del func(ctx context.Context, datasetID string, projectID, mrIID, raterID int64) error) {
	u, d, ok := s.rater(w, r)
	if !ok {
		return
	}
	projectID, mrIID, ok := itemPath(r)
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	writeStoreResult(w, del(r.Context(), d.ID, projectID, mrIID, u.ID), http.StatusNoContent)
}

type answerJSON struct {
	ProjectID int64     `json:"project_id"`
	MRIID     int64     `json:"mr_iid"`
	MergeSHA  string    `json:"merge_sha"`
	Label     *string   `json:"label"`
	Skipped   bool      `json:"skipped"`
	At        time.Time `json:"at"`
}

// mine lists the caller's own labels and skips, newest first. Never anyone
// else's: that would break blind labeling.
func (s *server) mine(w http.ResponseWriter, r *http.Request) {
	u, d, ok := s.rater(w, r)
	if !ok {
		return
	}
	answers, err := s.st.Answers(r.Context(), d.ID, u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	out := make([]answerJSON, 0, len(answers))
	for _, a := range answers {
		j := answerJSON{ProjectID: a.ProjectID, MRIID: a.MRIID, MergeSHA: a.MergeSHA, Skipped: a.Skipped, At: a.At}
		if !a.Skipped {
			key := a.Key
			j.Label = &key
		}
		out = append(out, j)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *server) progressRoutes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	mux.Handle("GET /api/datasets/{id}/progress", req(http.HandlerFunc(s.progress)))
}

type raterProgressJSON struct {
	RaterID int64 `json:"rater_id"`
	Labeled int   `json:"labeled"`
	Skipped int   `json:"skipped"`
}

type mrProgressJSON struct {
	ProjectID int64  `json:"project_id"`
	MRIID     int64  `json:"mr_iid"`
	MergeSHA  string `json:"merge_sha"`
	Labels    int    `json:"labels"`
	Skips     int    `json:"skips"`
	NoAccess  int    `json:"no_access"`
}

// progress shows owners and admins how far labeling has got: counts per MR and
// per rater, never the labels themselves.
func (s *server) progress(w http.ResponseWriter, r *http.Request) {
	u, d, _, ok := s.loadDataset(w, r)
	if !ok {
		return
	}
	if !canManage(u, d) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}
	rep, err := s.st.Report(r.Context(), d.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	out := struct {
		Items  int                 `json:"items"`
		Raters []raterProgressJSON `json:"raters"`
		MRs    []mrProgressJSON    `json:"mrs"`
	}{Items: rep.Items, Raters: []raterProgressJSON{}, MRs: []mrProgressJSON{}}
	for _, p := range rep.Raters {
		out.Raters = append(out.Raters, raterProgressJSON(p))
	}
	for _, m := range rep.MRs {
		out.MRs = append(out.MRs, mrProgressJSON(m))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
