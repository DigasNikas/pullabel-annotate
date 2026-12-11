package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/httpx"
)

// forgeSignInRoutes relays GitHub's device flow for the browser: GitHub's
// sign-in endpoints can't be called from a web page. Only the app's client
// ID is involved, no secret. Codes and tokens go straight back to the
// browser and aren't stored or logged; the browser then opens a session with
// POST /api/session, as on GitLab.
func (s *server) forgeSignInRoutes(mux *http.ServeMux) {
	if s.cfg.Forge != "github" || s.cfg.ForgeClientID == "" {
		return
	}
	d := forge.NewGitHubDevice(s.cfg.ForgeURL, s.cfg.ForgeClientID, nil)
	mux.HandleFunc("POST /api/forge/device", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		code, err := d.Start(r.Context())
		var refused forge.ErrOAuth
		if errors.As(err, &refused) {
			// GitHub refused, e.g. device_flow_disabled: the page says what to fix.
			slog.Error("forge sign-in: GitHub refused a device code", "err", err)
			httpx.WriteError(w, http.StatusBadRequest, refused.Code)
			return
		}
		if err != nil {
			slog.Error("forge sign-in: device code failed", "err", err)
			httpx.WriteError(w, http.StatusBadGateway, "forge_unavailable")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, code)
	})
	mux.HandleFunc("POST /api/forge/device/token", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			DeviceCode string `json:"device_code"`
		}
		if err := httpx.ReadJSON(r, &in); err != nil || in.DeviceCode == "" {
			httpx.WriteError(w, http.StatusBadRequest, "invalid")
			return
		}
		tok, err := d.Poll(r.Context(), in.DeviceCode)
		var pending forge.ErrPending
		if errors.As(err, &pending) {
			w.Header().Set("Cache-Control", "no-store")
			httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"status": "pending", "interval": pending.Interval})
			return
		}
		writeToken(w, tok, err)
	})
	mux.HandleFunc("POST /api/forge/refresh", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			RefreshToken string `json:"refresh_token"`
		}
		if err := httpx.ReadJSON(r, &in); err != nil || in.RefreshToken == "" {
			httpx.WriteError(w, http.StatusBadRequest, "invalid")
			return
		}
		tok, err := d.Refresh(r.Context(), in.RefreshToken)
		writeToken(w, tok, err)
	})
}

// writeToken answers with a token, GitHub's refusal code (expired_token,
// access_denied, …) as a 400, or forge_unavailable.
func writeToken(w http.ResponseWriter, tok forge.OAuthToken, err error) {
	w.Header().Set("Cache-Control", "no-store")
	var refused forge.ErrOAuth
	switch {
	case errors.As(err, &refused):
		httpx.WriteError(w, http.StatusBadRequest, refused.Code)
	case err != nil:
		slog.Error("forge sign-in failed", "err", err)
		httpx.WriteError(w, http.StatusBadGateway, "forge_unavailable")
	default:
		httpx.WriteJSON(w, http.StatusOK, tok)
	}
}
