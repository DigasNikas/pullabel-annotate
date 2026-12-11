package httpapi

import (
	"net/http"
	"slices"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/auth"
	"github.com/DigasNikas/pullabel-annotate/internal/httpx"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// A dataset's history: who changed what, written with each change. Owners and
// admins read it; it never appears in the export.

func (s *server) historyRoutes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	mux.Handle("GET /api/datasets/{id}/history", req(http.HandlerFunc(s.history)))
}

type historyEntry struct {
	At     time.Time      `json:"at"`
	By     store.Actor    `json:"by"`
	Kind   string         `json:"kind"`
	Detail map[string]any `json:"detail"`
}

func (s *server) history(w http.ResponseWriter, r *http.Request) {
	u, d, _, ok := s.loadDataset(w, r)
	if !ok {
		return
	}
	if !canManage(u, d) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}
	evs, err := s.st.ListEvents(r.Context(), d.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	out := make([]historyEntry, 0, len(evs))
	for _, e := range evs {
		out = append(out, historyEntry{At: e.At, By: e.By, Kind: e.Kind, Detail: e.Detail})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// event makes a history entry for a change u is making now.
func (s *server) event(u auth.User, kind string, detail map[string]any) store.Event {
	return store.Event{At: s.now(), By: store.Actor{ID: u.ID, Username: u.Username}, Kind: kind, Detail: detail}
}

// changeEvents describes how a PATCH changed a dataset.
func (s *server) changeEvents(u auth.User, before, after store.Dataset) []store.Event {
	var evs []store.Event
	if before.Name != after.Name {
		evs = append(evs, s.event(u, "renamed", map[string]any{"from": before.Name, "to": after.Name}))
	}
	if added, removed := diff(before.SourceProjectIDs, after.SourceProjectIDs); len(added)+len(removed) > 0 {
		evs = append(evs, s.event(u, "projects_changed", map[string]any{"added": added, "removed": removed}))
	}
	if added, removed := diff(before.Members, after.Members); len(added)+len(removed) > 0 {
		evs = append(evs, s.event(u, "raters_changed", map[string]any{"added": added, "removed": removed}))
	}
	if !slices.Equal(before.HiddenParts, after.HiddenParts) {
		evs = append(evs, s.event(u, "view_changed", map[string]any{"hidden": after.HiddenParts}))
	}
	return evs
}

// diff returns what's in after but not before, and the reverse.
func diff[T comparable](before, after []T) (added, removed []T) {
	added, removed = []T{}, []T{}
	for _, x := range after {
		if !slices.Contains(before, x) {
			added = append(added, x)
		}
	}
	for _, x := range before {
		if !slices.Contains(after, x) {
			removed = append(removed, x)
		}
	}
	return added, removed
}

// searchInput is how the browser found the MRs it's adding: recorded in the
// history so the dataset can tell how it was built. It's never replayed.
type searchInput struct {
	ProjectIDs   []int64 `json:"project_ids"`
	MergedAfter  string  `json:"merged_after"`
	MergedBefore string  `json:"merged_before"`
	TargetBranch string  `json:"target_branch"`
	Sampling     string  `json:"sampling"`
	Requested    *int    `json:"requested"`
	Found        *int    `json:"found"`
	WithoutSHA   *int    `json:"without_sha"`
	Part         *int    `json:"part"`
	Parts        *int    `json:"parts"`
	Filters      *struct {
		Title          string `json:"title"`
		AuthorsLeftOut *int   `json:"authors_left_out"`
		Description    bool   `json:"description"`
		MinComments    *int   `json:"min_comments"`
		MinFiles       *int   `json:"min_files"`
		MaxFiles       *int   `json:"max_files"`
		Matched        *int   `json:"matched"`
	} `json:"filters"`
}

// detail validates the search and returns it as history detail.
func (in *searchInput) detail() (map[string]any, bool) {
	d := map[string]any{}
	if in == nil {
		return d, true
	}
	if len(in.ProjectIDs) > 100 || len(in.MergedAfter) > 40 || len(in.MergedBefore) > 40 || len(in.TargetBranch) > 255 {
		return nil, false
	}
	switch in.Sampling {
	case "", "all", "random", "manual":
	default:
		return nil, false
	}
	if len(in.ProjectIDs) > 0 {
		d["project_ids"] = in.ProjectIDs
	}
	// Dates are kept as dates. The branch isn't kept, only that there was
	// one: branch names are never stored (schema.sql).
	for k, v := range map[string]string{"merged_after": in.MergedAfter, "merged_before": in.MergedBefore} {
		if v == "" {
			continue
		}
		if _, err := time.Parse(time.DateOnly, v); err != nil {
			return nil, false
		}
		d[k] = v
	}
	if in.TargetBranch != "" {
		d["target_branch_filter"] = true
	}
	if in.Sampling != "" {
		d["sampling"] = in.Sampling
	}
	// What narrowed the found MRs: choices and numbers, never the title
	// words or the authors' names.
	if f := in.Filters; f != nil {
		fd := map[string]any{}
		switch f.Title {
		case "":
		case "include", "exclude":
			fd["title"] = f.Title
		default:
			return nil, false
		}
		if f.Description {
			fd["description"] = true
		}
		for k, v := range map[string]*int{"authors_left_out": f.AuthorsLeftOut, "min_comments": f.MinComments, "min_files": f.MinFiles, "max_files": f.MaxFiles, "matched": f.Matched} {
			if v == nil {
				continue
			}
			if *v < 0 {
				return nil, false
			}
			fd[k] = *v
		}
		d["filters"] = fd
	}
	for k, v := range map[string]*int{"requested": in.Requested, "found": in.Found, "without_sha": in.WithoutSHA, "part": in.Part, "parts": in.Parts} {
		if v == nil {
			continue
		}
		if *v < 0 {
			return nil, false
		}
		d[k] = *v
	}
	return d, true
}
