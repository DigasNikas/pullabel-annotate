package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/DigasNikas/pullabel-annotate/internal/auth"
	"github.com/DigasNikas/pullabel-annotate/internal/httpx"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

func (s *server) datasetRoutes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	h := func(f http.HandlerFunc) http.Handler { return req(f) }
	mux.Handle("GET /api/datasets", h(s.listDatasets))
	mux.Handle("POST /api/datasets", h(s.createDataset))
	mux.Handle("GET /api/datasets/{id}", h(s.getDataset))
	mux.Handle("PATCH /api/datasets/{id}", h(s.patchDataset))
	mux.Handle("DELETE /api/datasets/{id}", h(s.deleteDataset))
	mux.Handle("POST /api/datasets/{id}/keys", h(s.addKey))
	mux.Handle("PATCH /api/datasets/{id}/keys/{key}", h(s.retireKey))
	mux.Handle("DELETE /api/datasets/{id}/keys/{key}", h(s.deleteKey))
}

// roleFor returns owner, rater, admin or "" (no access). Owner wins over rater, rater over admin.
func roleFor(u auth.User, d store.Dataset) string {
	switch {
	case d.OwnerID == u.ID:
		return "owner"
	case isMember(u, d):
		return "rater"
	case u.Admin:
		return "admin"
	}
	return ""
}

func isMember(u auth.User, d store.Dataset) bool {
	id := strconv.FormatInt(u.ID, 10)
	for _, m := range d.Members {
		if (m.Kind == "user" && m.Ref == id) || (m.Kind == "group" && auth.GroupMatches(u.Groups, m.Ref, u.InheritGroups)) {
			return true
		}
	}
	return false
}

// canRate: only listed raters (by group or by name) label. Owners and admins
// manage; they label only when they're listed too.
func canRate(u auth.User, d store.Dataset) bool { return isMember(u, d) }

// canManage: owners and instance admins, including admins who are also members.
func canManage(u auth.User, d store.Dataset) bool { return d.OwnerID == u.ID || u.Admin }

// canExport: managers, except that one who also rates waits until they've
// labeled or skipped every MR. The export shows everyone's labels, and seeing
// them first would end blind labeling for that manager.
func (s *server) canExport(ctx context.Context, u auth.User, d store.Dataset) (bool, error) {
	if !canManage(u, d) {
		return false, nil
	}
	if !canRate(u, d) {
		return true, nil
	}
	left, err := s.st.Queue(ctx, d.ID, u.ID, 1)
	return len(left) == 0, err
}

type datasetResponse struct {
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	SourceProjectIDs []int64        `json:"source_project_ids"`
	OwnerID          int64          `json:"owner_id"`
	Keys             []store.Key    `json:"keys"`
	Members          []store.Member `json:"members"`
	Role             string         `json:"role"`
	CanManage        bool           `json:"can_manage"`
	CanRate          bool           `json:"can_rate"`
	CanExport        bool           `json:"can_export"`
	Hidden           []string       `json:"hidden"`
	Progress         store.Progress `json:"progress"`
}

func (s *server) respondDataset(w http.ResponseWriter, r *http.Request, status int, u auth.User, d store.Dataset) {
	p, err := s.st.Progress(r.Context(), d.ID, u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	export, err := s.canExport(r.Context(), u, d)
	if err != nil {
		internalError(w, err)
		return
	}
	keys, members := d.Keys, d.Members
	if keys == nil {
		keys = []store.Key{}
	}
	if members == nil {
		members = []store.Member{}
	}
	httpx.WriteJSON(w, status, datasetResponse{
		ID: d.ID, Name: d.Name,
		SourceProjectIDs: d.SourceProjectIDs, OwnerID: d.OwnerID, Keys: keys, Members: members,
		Role: roleFor(u, d), CanManage: canManage(u, d), CanRate: canRate(u, d), CanExport: export, Hidden: d.HiddenParts, Progress: p,
	})
}

// loadDataset fetches {id} and the caller's role. It writes 404 when the dataset
// is missing or invisible to the caller, and returns ok=false.
func (s *server) loadDataset(w http.ResponseWriter, r *http.Request) (auth.User, store.Dataset, string, bool) {
	u, _ := auth.UserFrom(r.Context())
	d, err := s.st.GetDataset(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, "not_found")
		return u, d, "", false
	}
	if err != nil {
		internalError(w, err)
		return u, d, "", false
	}
	role := roleFor(u, d)
	if role == "" {
		httpx.WriteError(w, http.StatusNotFound, "not_found")
		return u, d, "", false
	}
	return u, d, role, true
}

func (s *server) listDatasets(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	all, err := s.st.ListDatasets(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	type entry struct {
		ID        string         `json:"id"`
		Name      string         `json:"name"`
		Role      string         `json:"role"`
		CanManage bool           `json:"can_manage"`
		CanRate   bool           `json:"can_rate"`
		CanExport bool           `json:"can_export"`
		Progress  store.Progress `json:"progress"`
	}
	progress, err := s.st.ProgressAll(r.Context(), u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	out := []entry{}
	for _, d := range all {
		role := roleFor(u, d)
		if role == "" {
			continue
		}
		export, err := s.canExport(r.Context(), u, d)
		if err != nil {
			internalError(w, err)
			return
		}
		out = append(out, entry{d.ID, d.Name, role, canManage(u, d), canRate(u, d), export, progress[d.ID]})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

type datasetInput struct {
	Name             *string         `json:"name"`
	SourceProjectIDs *[]int64        `json:"source_project_ids"`
	Members          *[]store.Member `json:"members"`
	Hidden           *[]string       `json:"hidden"`
}

// mrParts are the parts of an MR a dataset can hide from its raters, in the
// order they're stored.
var mrParts = []string{"title", "author", "description", "changes", "commits", "discussions", "forge_links"}

// hiddenParts checks a list of parts to hide and returns it in mrParts
// order: known parts, each once, and at least one part left to see.
func hiddenParts(in []string) ([]string, bool) {
	seen := map[string]bool{}
	for _, p := range in {
		if !slices.Contains(mrParts, p) || seen[p] {
			return nil, false
		}
		seen[p] = true
	}
	if len(seen) == len(mrParts) {
		return nil, false
	}
	out := []string{}
	for _, p := range mrParts {
		if seen[p] {
			out = append(out, p)
		}
	}
	return out, true
}

type createInput struct {
	datasetInput
	Keys *[]string `json:"keys"`
}

func (s *server) createDataset(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	var in createInput
	if err := httpx.ReadJSON(r, &in); err != nil || in.Name == nil ||
		in.SourceProjectIDs == nil || in.Keys == nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	d := store.Dataset{OwnerID: u.ID}
	if !applyInput(&d, in.datasetInput) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	seen := map[string]bool{}
	if len(*in.Keys) < 1 || len(*in.Keys) > 100 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	for _, k := range *in.Keys {
		k, ok := cleanKey(k)
		if !ok || seen[k] {
			httpx.WriteError(w, http.StatusBadRequest, "invalid")
			return
		}
		seen[k] = true
		d.Keys = append(d.Keys, store.Key{Key: k})
	}
	labels := make([]string, 0, len(d.Keys))
	for _, k := range d.Keys {
		labels = append(labels, k.Key)
	}
	members := d.Members
	if members == nil {
		members = []store.Member{}
	}
	created := map[string]any{"name": d.Name, "labels": labels, "project_ids": d.SourceProjectIDs, "raters": members}
	if len(d.HiddenParts) > 0 {
		created["hidden"] = d.HiddenParts
	}
	d, err := s.st.CreateDataset(r.Context(), d, s.event(u, "created", created))
	if err != nil {
		internalError(w, err)
		return
	}
	s.respondDataset(w, r, http.StatusCreated, u, d)
}

func (s *server) getDataset(w http.ResponseWriter, r *http.Request) {
	u, d, _, ok := s.loadDataset(w, r)
	if ok {
		s.respondDataset(w, r, http.StatusOK, u, d)
	}
}

func (s *server) patchDataset(w http.ResponseWriter, r *http.Request) {
	u, d, _, ok := s.loadDataset(w, r)
	if !ok {
		return
	}
	if !canManage(u, d) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}
	before := d
	var in datasetInput
	if err := httpx.ReadJSON(r, &in); err != nil || !applyInput(&d, in) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	if err := s.st.UpdateDataset(r.Context(), d, s.changeEvents(u, before, d)...); err != nil {
		internalError(w, err)
		return
	}
	s.respondDataset(w, r, http.StatusOK, u, d)
}

// applyInput validates the fields present in in and copies them onto d.
func applyInput(d *store.Dataset, in datasetInput) bool {
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || utf8.RuneCountInString(name) > 200 {
			return false
		}
		d.Name = name
	}
	if in.SourceProjectIDs != nil {
		ids := *in.SourceProjectIDs
		if len(ids) < 1 || len(ids) > 100 {
			return false
		}
		seen := map[int64]bool{}
		for _, id := range ids {
			if id <= 0 || seen[id] {
				return false
			}
			seen[id] = true
		}
		d.SourceProjectIDs = ids
	}
	if in.Members != nil {
		seen := map[store.Member]bool{}
		for _, m := range *in.Members {
			m.Ref = strings.TrimSpace(m.Ref)
			switch {
			case seen[m], m.Ref == "", len(m.Ref) > 200:
				return false
			case m.Kind == "user":
				if id, err := strconv.ParseInt(m.Ref, 10, 64); err != nil || id <= 0 {
					return false
				}
			case m.Kind != "group":
				return false
			}
			seen[m] = true
		}
		d.Members = *in.Members
		for i := range d.Members {
			d.Members[i].Ref = strings.TrimSpace(d.Members[i].Ref)
		}
	}
	if in.Hidden != nil {
		hidden, ok := hiddenParts(*in.Hidden)
		if !ok {
			return false
		}
		d.HiddenParts = hidden
	}
	return true
}

// cleanKey trims a label key and checks it is 1–64 characters with no control characters.
func cleanKey(k string) (string, bool) {
	k = strings.TrimSpace(k)
	n := utf8.RuneCountInString(k)
	if n < 1 || n > 64 || !utf8.ValidString(k) || k == "." || k == ".." {
		return "", false
	}
	for _, r := range k {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return k, true
}

func (s *server) addKey(w http.ResponseWriter, r *http.Request) {
	u, d, _, ok := s.loadDataset(w, r)
	if !ok {
		return
	}
	if !canManage(u, d) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}
	var in struct {
		Key string `json:"key"`
	}
	key, valid := "", false
	if err := httpx.ReadJSON(r, &in); err == nil {
		key, valid = cleanKey(in.Key)
	}
	if !valid {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	writeStoreResult(w, s.st.AddKey(r.Context(), d.ID, key, s.event(u, "label_added", map[string]any{"key": key})), http.StatusCreated)
}

func (s *server) retireKey(w http.ResponseWriter, r *http.Request) {
	u, d, _, ok := s.loadDataset(w, r)
	if !ok {
		return
	}
	if !canManage(u, d) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}
	var in struct {
		Retired *bool `json:"retired"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil || in.Retired == nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	kind := "label_restored"
	if *in.Retired {
		kind = "label_retired"
	}
	key := r.PathValue("key")
	writeStoreResult(w, s.st.SetKeyRetired(r.Context(), d.ID, key, *in.Retired, s.event(u, kind, map[string]any{"key": key})), http.StatusNoContent)
}

// deleteDataset removes a dataset and all its data. The caller types the
// dataset's name back as {"name": ...}, so a stray request can't delete it.
// Its history goes with it, so the deletion is written to the server log.
func (s *server) deleteDataset(w http.ResponseWriter, r *http.Request) {
	u, d, _, ok := s.loadDataset(w, r)
	if !ok {
		return
	}
	if !canManage(u, d) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil || in.Name != d.Name {
		httpx.WriteError(w, http.StatusBadRequest, "name_mismatch")
		return
	}
	if err := s.st.DeleteDataset(r.Context(), d.ID); err != nil {
		writeStoreResult(w, err, http.StatusNoContent)
		return
	}
	slog.Info("dataset deleted", "dataset", d.ID, "name", d.Name, "by", u.Username, "user_id", u.ID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) deleteKey(w http.ResponseWriter, r *http.Request) {
	u, d, _, ok := s.loadDataset(w, r)
	if !ok {
		return
	}
	if !canManage(u, d) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}
	key := r.PathValue("key")
	writeStoreResult(w, s.st.DeleteKey(r.Context(), d.ID, key, s.event(u, "label_deleted", map[string]any{"key": key})), http.StatusNoContent)
}
