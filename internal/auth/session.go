// Package auth handles sign-in to one forge with that forge's token, and the
// server-side sessions that follow.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/httpx"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

const CookieName = "pullabel_session"

type User struct {
	ID       int64    `json:"id"`
	Username string   `json:"username"`
	Admin    bool     `json:"admin"`
	Groups   []string `json:"-"`
	// InheritGroups says whether membership of a group covers its subgroups
	// (GitLab) or not (GitHub teams). See GroupMatches.
	InheritGroups bool `json:"-"`
}

type ctxKey struct{}

func UserFrom(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(ctxKey{}).(User)
	return u, ok
}

type Auth struct {
	cfg  config.Config
	conn forge.Conn
	st   *store.ForgeStore
	idp  forge.IdentityProvider
	now  func() time.Time
}

// NewAuth signs people in to the forge conn connects to, whose sessions st
// keeps. idp asks that forge who a token belongs to.
func NewAuth(cfg config.Config, conn forge.Conn, st *store.ForgeStore, idp forge.IdentityProvider, now func() time.Time) *Auth {
	return &Auth{cfg: cfg, conn: conn, st: st, idp: idp, now: now}
}

// Login trades a forge access token for a session. The token is used for the
// identity calls and then dropped: it is never stored or logged.
//
// Personal access tokens work only if the connection allows them, and must be
// read-only. The server asks the forge whether a token is one rather than
// trusting the request's kind, which only picks the error a disabled setting
// reports.
func (a *Auth) Login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AccessToken string `json:"access_token"`
		Kind        string `json:"kind"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil || in.AccessToken == "" || (in.Kind != "" && in.Kind != "oauth" && in.Kind != "personal") {
		httpx.WriteError(w, http.StatusBadRequest, "invalid")
		return
	}
	personal, readOnly, err := a.idp.PersonalToken(r.Context(), in.AccessToken)
	if err != nil {
		slog.Error("login: forge token lookup failed", "err", err)
		httpx.WriteError(w, http.StatusBadGateway, "forge_unavailable")
		return
	}
	if (personal || in.Kind == "personal") && !a.conn.TokenLogin {
		httpx.WriteError(w, http.StatusForbidden, "token_login_disabled")
		return
	}
	if personal && !readOnly {
		httpx.WriteError(w, http.StatusForbidden, "token_scope")
		return
	}
	id, err := a.idp.Identity(r.Context(), in.AccessToken)
	if errors.Is(err, forge.ErrInvalidToken) {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	if err != nil {
		slog.Error("login: forge identity lookup failed", "err", err)
		httpx.WriteError(w, http.StatusBadGateway, "forge_unavailable")
		return
	}
	if !a.allowed(id.Groups) {
		httpx.WriteError(w, http.StatusForbidden, "not_allowed")
		return
	}
	sess := store.Session{
		ID:        randomID(32),
		UserID:    id.ID,
		Username:  id.Username,
		Groups:    id.Groups,
		Admin:     a.isAdmin(id),
		ExpiresAt: a.now().Add(a.sessionTTL()),
	}
	if err := a.st.CreateSession(r.Context(), sess); err != nil {
		slog.Error("login: creating the session failed", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal")
		return
	}
	// Secure is on whenever PUBLIC_URL is https://; plain http only serves
	// local use, where a Secure cookie would never be sent back.
	http.SetCookie(w, &http.Cookie{ // nosemgrep: cookie-missing-secure
		Name:     CookieName,
		Value:    sess.ID,
		Path:     a.cookiePath(),
		Expires:  sess.ExpiresAt,
		HttpOnly: true,
		Secure:   a.cfg.SecureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]User{"user": userOf(sess)})
}

// cookiePath is the forge's address, so that browsers send its session there
// and not to the other forges.
func (a *Auth) cookiePath() string { return "/" + a.conn.Slug }

// isAdmin matches the connection's admins: id:N against the forge user ID,
// anything else against the username. A username can be renamed or freed and
// taken by someone else, so a match by name is logged with the ID to use
// instead.
func (a *Auth) isAdmin(id forge.Identity) bool {
	if slices.Contains(a.conn.Admins, "id:"+strconv.FormatInt(id.ID, 10)) {
		return true
	}
	if slices.Contains(a.conn.Admins, id.Username) {
		slog.Warn("admin matched by username, which someone else could take after a rename; list them by ID instead",
			"forge", a.conn.Slug, "username", id.Username, "use", "id:"+strconv.FormatInt(id.ID, 10))
		return true
	}
	return false
}

func (a *Auth) allowed(groups []string) bool {
	if a.conn.AllowsEveryone() {
		return true
	}
	for _, g := range a.conn.AllowedGroups {
		if GroupMatches(groups, g, a.conn.GroupsInherit()) {
			return true
		}
	}
	return false
}

func (a *Auth) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil {
		a.st.DeleteSession(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{ // nosemgrep: cookie-missing-secure
		Name:     CookieName,
		Value:    "",
		Path:     a.cookiePath(),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   a.cfg.SecureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (a *Auth) Me(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	httpx.WriteJSON(w, http.StatusOK, map[string]User{"user": u})
}

// Require rejects requests without a valid session and puts the User in the context.
func (a *Auth) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil {
			httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated")
			return
		}
		sess, err := a.st.GetSession(r.Context(), c.Value, a.now())
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				slog.Error("session lookup failed", "err", err)
			}
			httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated")
			return
		}
		u := userOf(sess)
		u.InheritGroups = a.conn.GroupsInherit()
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	})
}

func userOf(s store.Session) User {
	return User{ID: s.UserID, Username: s.Username, Admin: s.Admin, Groups: s.Groups}
}

func randomID(bytes int) string {
	b := make([]byte, bytes)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// sessionTTL is how long a sign-in lasts: SESSION_TTL, or the default when
// the config wasn't loaded from the environment (tests).
func (a *Auth) sessionTTL() time.Duration {
	if a.cfg.SessionTTL > 0 {
		return a.cfg.SessionTTL
	}
	return config.DefaultSessionTTL
}
