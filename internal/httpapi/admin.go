package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/auth"
	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/httpx"
	"github.com/DigasNikas/pullabel-annotate/internal/manage"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// adminAPI manages the forges for the admin page. It isn't any forge's, so it's
// at the root, and no forge's sessions are worth anything here.
type adminAPI struct {
	auth      *auth.Admin
	m         *manage.Manager
	publicURL string
	changed   func() // called once a change to the forges is stored
}

func newAdminAPI(cfg config.Config, st *store.Store, now func() time.Time, changed func()) *adminAPI {
	return &adminAPI{auth: auth.NewAdmin(cfg, st, now), m: manage.New(st, cfg.PublicURL), publicURL: cfg.PublicURL, changed: changed}
}

// handler serves everything under /api/admin.
func (a *adminAPI) handler(cfg config.Config) http.Handler {
	mux := &routeMux{ServeMux: http.NewServeMux()}
	mux.HandleFunc("POST /api/admin/session", a.auth.Login)
	a.routes(mux, a.auth.Require)
	mux.HandleFunc("/api/admin/", noSuchAPI)
	mux.HandleFunc("/api/admin", noSuchAPI)
	return originGuard(cfg, mux)
}

// routes registers what only a server admin may do. req is what asks for their
// session.
func (a *adminAPI) routes(mux *routeMux, req func(http.Handler) http.Handler) {
	handle := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, req(h)) }
	handle("DELETE /api/admin/session", a.auth.Logout)
	handle("GET /api/admin/forges", a.list)
	handle("POST /api/admin/forges", a.add)
	handle("GET /api/admin/forges/{slug}", a.get)
	handle("PATCH /api/admin/forges/{slug}", a.edit)
	handle("DELETE /api/admin/forges/{slug}", a.remove)
	handle("DELETE /api/admin/forges/{slug}/sessions", a.signOut)
	handle("POST /api/admin/test", a.test)
	// A POST, so that an address with a password in it, pasted by mistake, is in
	// no log.
	handle("POST /api/admin/app", a.app)
}

func (a *adminAPI) list(w http.ResponseWriter, r *http.Request) {
	conns, err := a.m.List(r.Context())
	if err != nil {
		manageError(w, err)
		return
	}
	forges := make([]manage.Forge, 0, len(conns))
	for _, c := range conns {
		forges = append(forges, a.m.Describe(c))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"forges": forges})
}

func (a *adminAPI) add(w http.ResponseWriter, r *http.Request) {
	var c forge.Conn
	if !readInto(w, r, &c) {
		return
	}
	c, err := a.m.Add(r.Context(), c)
	if err != nil {
		manageError(w, err)
		return
	}
	a.changed()
	slog.Info("forge added", "slug", c.Slug)
	httpx.WriteJSON(w, http.StatusCreated, a.m.Describe(c))
}

// get is a forge with what removing it would delete.
func (a *adminAPI) get(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	c, err := a.m.Find(r.Context(), slug)
	if err != nil {
		manageError(w, err)
		return
	}
	n, err := a.m.Counts(r.Context(), slug)
	if err != nil {
		manageError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		manage.Forge
		store.ForgeCounts
	}{a.m.Describe(c), n})
}

func (a *adminAPI) edit(w http.ResponseWriter, r *http.Request) {
	var ch manage.Changes
	if !readInto(w, r, &ch) {
		return
	}
	slug := r.PathValue("slug")
	c, err := a.m.Edit(r.Context(), slug, ch)
	if err != nil {
		manageError(w, err)
		return
	}
	a.changed()
	if c.Slug == slug {
		slog.Info("forge changed", "slug", slug)
	} else {
		slog.Info("forge changed", "slug", slug, "new_slug", c.Slug)
	}
	httpx.WriteJSON(w, http.StatusOK, a.m.Describe(c))
}

func (a *adminAPI) remove(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	n, err := a.m.Counts(r.Context(), slug)
	if err == nil {
		err = a.m.Remove(r.Context(), slug)
	}
	if err != nil {
		manageError(w, err)
		return
	}
	a.changed()
	slog.Info("forge removed", "slug", slug, "datasets", n.Datasets, "answers", n.Answers, "sessions", n.Sessions)
	w.WriteHeader(http.StatusNoContent)
}

// signOut ends everyone's sessions on a forge.
func (a *adminAPI) signOut(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	n, err := a.m.SignOut(r.Context(), slug, "")
	if err != nil {
		manageError(w, err)
		return
	}
	slog.Info("forge signed out", "slug", slug, "sessions", n)
	httpx.WriteJSON(w, http.StatusOK, map[string]int64{"sessions": n})
}

// test tries the forge in the form, stored or not.
func (a *adminAPI) test(w http.ResponseWriter, r *http.Request) {
	var c forge.Conn
	if !readInto(w, r, &c) {
		return
	}
	results, err := a.m.TestConn(r.Context(), c)
	if err != nil {
		manageError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"checks": results})
}

// app is how to create the app people sign in with on that forge.
func (a *adminAPI) app(w http.ResponseWriter, r *http.Request) {
	var c forge.Conn
	if !readInto(w, r, &c) {
		return
	}
	app, err := manage.AppFor(c.Kind, c.URL, a.publicURL)
	if err != nil {
		manageError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, app)
}

// readInto decodes what the page sent. If it makes no sense, the request is
// answered already.
func readInto(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := httpx.ReadJSON(r, v); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return false
	}
	return true
}

// manageError answers with what was wrong with the request, in words. Anything
// else is for the log.
func manageError(w http.ResponseWriter, err error) {
	var refused manage.Refused
	switch {
	case !errors.As(err, &refused):
		internalError(w, err)
	case errors.Is(err, store.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, refused.Why)
	default:
		httpx.WriteError(w, http.StatusBadRequest, refused.Why)
	}
}
