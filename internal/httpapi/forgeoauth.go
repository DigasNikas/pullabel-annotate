package httpapi

import (
	"errors"
	"log"
	"net/http"

	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/httpx"
)

// forgeOAuthRoutes finishes GitHub App sign-in for the browser: GitHub needs
// the client secret to hand out tokens, and only the server has it. The
// tokens go straight back to the browser and aren't stored or logged; the
// browser then opens a session with POST /api/session, as on GitLab.
func (s *server) forgeOAuthRoutes(mux *http.ServeMux) {
	if s.cfg.Forge != "github" || s.cfg.ForgeClientID == "" || s.cfg.ForgeClientSecret == "" {
		return
	}
	o := forge.NewGitHubOAuth(s.cfg.ForgeURL, s.cfg.ForgeClientID, s.cfg.ForgeClientSecret, nil)
	mux.HandleFunc("POST /api/forge/token", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Code         string `json:"code"`
			CodeVerifier string `json:"code_verifier"`
		}
		if err := httpx.ReadJSON(r, &in); err != nil || in.Code == "" || in.CodeVerifier == "" {
			httpx.WriteError(w, http.StatusBadRequest, "invalid")
			return
		}
		// The redirect address is the server's own, never one from the request.
		tok, err := o.Exchange(r.Context(), in.Code, in.CodeVerifier, s.cfg.PublicURL+"/callback")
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
		tok, err := o.Refresh(r.Context(), in.RefreshToken)
		writeToken(w, tok, err)
	})
}

func writeToken(w http.ResponseWriter, tok forge.OAuthToken, err error) {
	w.Header().Set("Cache-Control", "no-store")
	var refused forge.ErrOAuth
	switch {
	case errors.As(err, &refused):
		httpx.WriteError(w, http.StatusBadRequest, "sign_in_refused")
	case err != nil:
		log.Printf("forge sign-in: %v", err)
		httpx.WriteError(w, http.StatusBadGateway, "forge_unavailable")
	default:
		httpx.WriteJSON(w, http.StatusOK, tok)
	}
}
