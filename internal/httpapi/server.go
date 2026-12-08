// Package httpapi wires the Pullabel Annotate HTTP API and web UI.
package httpapi

import (
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/auth"
	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/httpx"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

type server struct {
	cfg  config.Config
	st   *store.Store
	auth *auth.Auth
	now  func() time.Time
}

// NewServer returns the full HTTP handler. ui is the built web app (may be nil in tests).
func NewServer(cfg config.Config, st *store.Store, idp forge.IdentityProvider, ui fs.FS) http.Handler {
	s := &server{cfg: cfg, st: st, now: time.Now}
	s.auth = auth.NewAuth(cfg, st, idp, s.now)
	req := s.auth.Require

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /readyz", s.readyz)
	mux.HandleFunc("GET /api/config", s.config)
	mux.HandleFunc("POST /api/session", s.auth.Login)
	s.forgeSignInRoutes(mux)
	mux.Handle("DELETE /api/session", req(http.HandlerFunc(s.auth.Logout)))
	mux.Handle("GET /api/me", req(http.HandlerFunc(s.auth.Me)))
	s.routes(mux, req)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { httpx.WriteError(w, http.StatusNotFound, "not_found") })
	if ui != nil {
		mux.Handle("/", spa(ui))
	}
	return securityHeaders(cfg, originGuard(cfg, mux))
}

// routes registers the dataset and labeling endpoints (datasets.go, labeling.go, export.go).
func (s *server) routes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	s.datasetRoutes(mux, req)
	s.labelingRoutes(mux, req)
	s.exportRoutes(mux, req)
	s.historyRoutes(mux, req)
	s.progressRoutes(mux, req)
}

func (s *server) readyz(w http.ResponseWriter, r *http.Request) {
	if err := s.st.Ping(r.Context()); err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Write([]byte("ok"))
}

func (s *server) config(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, struct {
		Forge      string `json:"forge"`
		ForgeURL   string `json:"forge_url"`
		APIURL     string `json:"api_url"`
		ClientID   string `json:"client_id"`
		TokenLogin bool   `json:"token_login"`
	}{s.cfg.Forge, s.cfg.ForgeURL, s.cfg.ForgeAPIURL, s.cfg.ForgeClientID, s.cfg.AllowTokenLogin})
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

func securityHeaders(cfg config.Config, next http.Handler) http.Handler {
	origin := func(raw string) string {
		if u, err := url.Parse(raw); err == nil {
			return u.Scheme + "://" + u.Host
		}
		return raw
	}
	forgeOrigin := origin(cfg.ForgeURL)
	connect := forgeOrigin
	if api := origin(cfg.ForgeAPIURL); api != forgeOrigin && api != "://" {
		connect += " " + api // api.github.com
	}
	csp := "default-src 'self'; connect-src 'self' " + connect +
		"; img-src 'self' data: " + forgeOrigin +
		"; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// spa serves the built web app, falling back to index.html for client routes.
func spa(ui fs.FS) http.Handler {
	files := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := r.URL.Path[1:]; p != "" {
			if f, err := ui.Open(p); err == nil {
				f.Close()
				files.ServeHTTP(w, r)
				return
			}
			// A missing file (it has an extension) is a 404, not a client route.
			if path.Ext(p) != "" {
				http.NotFound(w, r)
				return
			}
		}
		http.ServeFileFS(w, r, ui, "index.html")
	})
}
