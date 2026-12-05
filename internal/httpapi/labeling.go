package httpapi

import (
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/DigasNikas/pullabel-annotate/internal/auth"
	"github.com/DigasNikas/pullabel-annotate/internal/httpx"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

var shaPattern = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

const (
	maxItemsPerRequest = 1000
	maxQueueExclude    = 200
)

func (s *server) labelingRoutes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	h := func(f http.HandlerFunc) http.Handler { return req(f) }
	mux.Handle("POST /api/datasets/{id}/items", h(s.addItems))
	mux.Handle("GET /api/datasets/{id}/queue", h(s.queue))
	mux.Handle("PUT /api/datasets/{id}/items/{project_id}/{mr_iid}/label", h(s.label))
	mux.Handle("POST /api/datasets/{id}/items/{project_id}/{mr_iid}/skip", h(s.skip))
}

type itemRef struct {
	ProjectID int64  `json:"project_id"`
	MRIID     int64  `json:"mr_iid"`
	MergeSHA  string `json:"merge_sha"`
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
		Items []itemRef `json:"items"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil || len(in.Items) < 1 || len(in.Items) > maxItemsPerRequest {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	items := make([]store.Item, 0, len(in.Items))
	for _, it := range in.Items {
		if !slices.Contains(d.SourceProjectIDs, it.ProjectID) || it.MRIID <= 0 || !shaPattern.MatchString(it.MergeSHA) ||
			(it.SampledBy != "all" && it.SampledBy != "random" && it.SampledBy != "manual") {
			httpx.WriteError(w, http.StatusBadRequest, "invalid")
			return
		}
		items = append(items, store.Item{ProjectID: it.ProjectID, MRIID: it.MRIID, MergeSHA: it.MergeSHA, SampledBy: it.SampledBy})
	}
	added, skipped, err := s.st.AddItems(r.Context(), d.ID, items)
	if err != nil {
		internalError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]int{"added": added, "skipped": skipped})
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
	exclude, ok := parseExclude(r.URL.Query().Get("exclude"))
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	items, err := s.st.Queue(r.Context(), d.ID, u.ID, limit, exclude...)
	if err != nil {
		internalError(w, err)
		return
	}
	out := make([]itemRef, 0, len(items))
	for _, it := range items {
		out = append(out, itemRef{ProjectID: it.ProjectID, MRIID: it.MRIID, MergeSHA: it.MergeSHA})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string][]itemRef{"items": out})
}

// parseExclude reads "project_id:mr_iid,..." — items the browser is hiding
// from this rater (their own MRs), so the server leaves them out.
func parseExclude(v string) ([]store.ItemKey, bool) {
	if v == "" {
		return nil, true
	}
	parts := strings.Split(v, ",")
	if len(parts) > maxQueueExclude {
		return nil, false
	}
	out := make([]store.ItemKey, 0, len(parts))
	for _, p := range parts {
		a, b, found := strings.Cut(p, ":")
		pid, err1 := strconv.ParseInt(a, 10, 64)
		iid, err2 := strconv.ParseInt(b, 10, 64)
		if !found || err1 != nil || err2 != nil || pid <= 0 || iid <= 0 {
			return nil, false
		}
		out = append(out, store.ItemKey{ProjectID: pid, MRIID: iid})
	}
	return out, true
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
	writeStoreResult(w, s.st.Skip(r.Context(), d.ID, projectID, mrIID, u.ID), http.StatusNoContent)
}
