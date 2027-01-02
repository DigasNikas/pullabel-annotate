package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/httpx"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

const AdminCookieName = "pullabel_admin"

const (
	adminLinkTTL    = 10 * time.Minute
	adminSessionTTL = 8 * time.Hour
)

// AdminLink makes a link to the admin page of the Pullabel at publicURL. It
// signs in the first browser to open it, until expires. Browsers don't send
// what's after the #, so the token is in no log on the way.
func AdminLink(ctx context.Context, st *store.Store, publicURL string, now time.Time) (link string, expires time.Time, err error) {
	token, expires := randomID(16), now.Add(adminLinkTTL)
	if err := st.AddAdminLink(ctx, token, expires); err != nil {
		return "", time.Time{}, err
	}
	return publicURL + "/admin#" + token, expires, nil
}

// Admin signs in whoever runs the server, to manage its forges. It has nothing
// to do with Auth: a server admin is nobody on a forge, and a forge's admins are
// nobody here.
type Admin struct {
	cfg config.Config
	st  *store.Store
	now func() time.Time
}

func NewAdmin(cfg config.Config, st *store.Store, now func() time.Time) *Admin {
	return &Admin{cfg: cfg, st: st, now: now}
}

// Login opens the link with this token, and answers with the session's cookie.
func (a *Admin) Login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil || in.Token == "" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	now := a.now()
	session, expires := randomID(32), now.Add(adminSessionTTL)
	if !signedIn(w, a.st.OpenAdminLink(r.Context(), in.Token, session, now, expires)) {
		return
	}
	slog.Info("admin signed in")
	http.SetCookie(w, a.cookie(session, expires))
	w.WriteHeader(http.StatusNoContent)
}

func (a *Admin) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(AdminCookieName); err == nil && !signedIn(w, a.st.DeleteAdminSession(r.Context(), c.Value)) {
		return
	}
	gone := a.cookie("", time.Time{})
	gone.MaxAge = -1
	http.SetCookie(w, gone)
	w.WriteHeader(http.StatusNoContent)
}

// Require rejects requests without a server admin's session.
func (a *Admin) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := error(store.ErrNotFound)
		if c, noCookie := r.Cookie(AdminCookieName); noCookie == nil {
			err = a.st.AdminSession(r.Context(), c.Value, a.now())
		}
		if signedIn(w, err) {
			next.ServeHTTP(w, r)
		}
	})
}

// signedIn says whether the store found the link or session. If not, it has
// answered the request. When the database fails that's no 401, which would have
// people make links for nothing.
func signedIn(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, store.ErrNotFound):
		httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated")
	default:
		slog.Error("looking up an admin session failed", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal")
	}
	return false
}

// cookie holds a session. Browsers send it to the admin API only, and only from
// Pullabel's own pages. About Secure, see Auth.Login.
func (a *Admin) cookie(session string, expires time.Time) *http.Cookie {
	return &http.Cookie{ // nosemgrep: cookie-missing-secure
		Name:     AdminCookieName,
		Value:    session,
		Path:     "/api/admin",
		Expires:  expires,
		HttpOnly: true,
		Secure:   a.cfg.SecureCookies(),
		SameSite: http.SameSiteStrictMode,
	}
}
