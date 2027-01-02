// Package httpapi wires the Pullabel Annotate HTTP API and web UI.
package httpapi

import (
	"mime"
	"net/http"
	"net/url"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/auth"
	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/httpx"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// server serves one forge. Its paths are the ones after the forge's slug.
type server struct {
	conn forge.Conn
	st   *store.ForgeStore
	auth *auth.Auth
	now  func() time.Time
}

// newServer returns the handler for one forge: conn, whose data st keeps. idp
// asks that forge who a token belongs to. page answers what isn't the API.
func newServer(cfg config.Config, conn forge.Conn, st *store.ForgeStore, idp forge.IdentityProvider, page http.Handler, now func() time.Time) http.Handler {
	s := &server{conn: conn, st: st, auth: auth.NewAuth(cfg, conn, st, idp, now), now: now}
	req := s.auth.Require

	mux := &routeMux{ServeMux: http.NewServeMux()}
	mux.HandleFunc("GET /api/config", s.config)
	mux.HandleFunc("POST /api/session", s.auth.Login)
	s.forgeSignInRoutes(mux)
	mux.Handle("DELETE /api/session", req(http.HandlerFunc(s.auth.Logout)))
	mux.Handle("GET /api/me", req(http.HandlerFunc(s.auth.Me)))
	s.routes(mux, req)
	mux.HandleFunc("/api/", noSuchAPI)
	mux.HandleFunc("/api", noSuchAPI) // or the mux redirects to /api/, without the slug
	mux.Handle("/", page)
	return securityHeaders(conn, originGuard(cfg, sameForge(conn.ID, mux)))
}

func noSuchAPI(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteError(w, http.StatusNotFound, "not_found")
}

// routes registers the dataset and labeling endpoints (datasets.go, labeling.go, export.go).
func (s *server) routes(mux *routeMux, req func(http.Handler) http.Handler) {
	s.datasetRoutes(mux, req)
	s.labelingRoutes(mux, req)
	s.exportRoutes(mux, req)
	s.historyRoutes(mux, req)
	s.progressRoutes(mux, req)
}

// routeMux is a ServeMux that remembers its patterns, so that a test can try
// each one on another forge's dataset.
type routeMux struct {
	*http.ServeMux
	patterns []string
}

func (m *routeMux) Handle(pattern string, h http.Handler) {
	m.patterns = append(m.patterns, pattern)
	m.ServeMux.Handle(pattern, h)
}

func (m *routeMux) HandleFunc(pattern string, h http.HandlerFunc) { m.Handle(pattern, h) }

func (s *server) config(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, struct {
		ID         string `json:"id"`
		Slug       string `json:"slug"`
		Name       string `json:"name"`
		Forge      string `json:"forge"`
		ForgeURL   string `json:"forge_url"`
		APIURL     string `json:"api_url"`
		ClientID   string `json:"client_id"`
		TokenLogin bool   `json:"token_login"`
	}{s.conn.ID, s.conn.Slug, s.conn.Name, s.conn.Kind, s.conn.URL, s.conn.APIURL(), s.conn.ClientID, s.conn.TokenLogin})
}

// originGuard blocks cross-site writes: mutating requests need a JSON body
// type and an Origin matching PUBLIC_URL.
func originGuard(cfg config.Config, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if mt != "application/json" {
				httpx.WriteError(w, http.StatusForbidden, "forbidden")
				return
			}
			if origin := r.Header.Get("Origin"); origin != cfg.PublicURL {
				// Usually the app opened at another address than PUBLIC_URL.
				httpx.WriteError(w, http.StatusForbidden, "this server only accepts requests from "+cfg.PublicURL+"; open the app there")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// sameForge refuses requests that say they're for another forge: one that had
// this address, and was removed while the page making them stayed open. That
// page still has its tokens, and this server would pass them on to its own.
func sameForge(id string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if page := r.Header.Get("Pullabel-Forge"); page != "" && page != id {
			httpx.WriteError(w, http.StatusPreconditionFailed, "forge_changed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// securityHeaders sets a policy under which pages connect to this server and to
// conn's forge, and nowhere else. The pages at the root are for no forge, the
// zero Conn, and connect to this server only.
func securityHeaders(conn forge.Conn, next http.Handler) http.Handler {
	origin := func(raw string) string {
		if u, err := url.Parse(raw); err == nil {
			return u.Scheme + "://" + u.Host
		}
		return raw
	}
	connect, img := "'self'", "'self' data:"
	if conn.URL != "" {
		forgeOrigin := origin(conn.URL)
		connect += " " + forgeOrigin
		img += " " + forgeOrigin
		if api := origin(conn.APIURL()); api != forgeOrigin {
			connect += " " + api // api.github.com
		}
	}
	csp := "default-src 'self'; connect-src " + connect + "; img-src " + img +
		"; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
