package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

type fakeIdP struct {
	id     forge.Identity
	err    error
	scopes []string // non-nil: "good" is a personal access token with these scopes
}

func (f *fakeIdP) PersonalToken(_ context.Context, token string) (bool, bool, error) {
	if token != "good" || f.scopes == nil {
		return false, false, nil
	}
	return true, forge.GitLabReadOnly(f.scopes), nil
}

func (f *fakeIdP) Identity(_ context.Context, token string) (forge.Identity, error) {
	if token != "good" {
		return forge.Identity{}, forge.ErrInvalidToken
	}
	return f.id, f.err
}

var now = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func setup(t *testing.T, allowed []string, admins ...string) (*Auth, *store.ForgeStore, *fakeIdP) {
	t.Helper()
	conn, st := addForge(t, forge.Conn{AllowedGroups: allowed, Admins: admins})
	idp := &fakeIdP{id: forge.Identity{ID: 1234, Username: "alice", Groups: []string{"acme/eng/sre"}}}
	return NewAuth(config.Config{PublicURL: "https://pullabel.example.com"}, conn, st, idp, func() time.Time { return now }), st, idp
}

// addForge puts a GitLab connection with c's sign-in settings in a new database.
func addForge(t *testing.T, c forge.Conn) (forge.Conn, *store.ForgeStore) {
	t.Helper()
	st, err := store.Open(context.Background(), "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	c.Slug, c.Name, c.Kind, c.URL, c.ClientID = "acme", "Acme", "gitlab", "https://gitlab.example.com", "client-1"
	if c, err = st.AddForge(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	return c, st.Forge(c.ID)
}

func login(a *Auth, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/session", strings.NewReader(`{"access_token":"`+token+`"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	a.Login(w, r)
	return w
}

func sessionCookie(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == CookieName {
			return c
		}
	}
	t.Fatal("no session cookie")
	return nil
}

func me(a *Auth, c *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/api/me", nil)
	if c != nil {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	a.Require(http.HandlerFunc(a.Me)).ServeHTTP(w, r)
	return w
}

func TestLoginSuccess(t *testing.T) {
	a, st, _ := setup(t, []string{"acme/eng"})
	w := login(a, "good")
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var body struct{ User User }
	json.Unmarshal(w.Body.Bytes(), &body)
	if body.User.ID != 1234 || body.User.Username != "alice" || body.User.Admin {
		t.Fatalf("body = %s", w.Body)
	}
	if strings.Contains(w.Body.String(), "acme") {
		t.Errorf("groups leaked in response: %s", w.Body)
	}
	c := sessionCookie(t, w)
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || !c.Secure {
		t.Errorf("cookie flags = %+v", c)
	}
	s, err := st.GetSession(context.Background(), c.Value, now)
	if err != nil || s.UserID != 1234 || !s.ExpiresAt.Equal(now.Add(12*time.Hour)) {
		t.Fatalf("stored session = %+v, %v", s, err)
	}
}

func tokenLogin(a *Auth, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/session", strings.NewReader(`{"access_token":"`+token+`","kind":"personal"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	a.Login(w, r)
	return w
}

func TestTokenLoginDisabledByDefault(t *testing.T) {
	a, _, idp := setup(t, []string{"acme/eng"})
	idp.scopes = []string{"read_api"}
	w := tokenLogin(a, "good")
	if w.Code != 403 || !strings.Contains(w.Body.String(), `"token_login_disabled"`) || len(w.Result().Cookies()) != 0 {
		t.Fatalf("status %d body %s", w.Code, w.Body)
	}
}

func TestTokenLoginScopes(t *testing.T) {
	for _, tc := range []struct {
		scopes []string
		code   int
	}{
		{[]string{"read_api"}, 200},
		{[]string{"read_api", "read_user"}, 200},
		{[]string{"api"}, 403},
		{[]string{"read_api", "write_repository"}, 403},
		{[]string{"read_user"}, 403},
	} {
		a, _, idp := setup(t, []string{"acme/eng"})
		a.conn.TokenLogin = true
		idp.scopes = tc.scopes
		w := tokenLogin(a, "good")
		if w.Code != tc.code {
			t.Errorf("scopes %v: status %d body %s", tc.scopes, w.Code, w.Body)
		}
		if tc.code == 403 && !strings.Contains(w.Body.String(), `"token_scope"`) {
			t.Errorf("scopes %v: body %s", tc.scopes, w.Body)
		}
	}
}

func TestTokenLoginInvalidToken(t *testing.T) {
	a, _, _ := setup(t, []string{"acme/eng"})
	a.conn.TokenLogin = true
	if w := tokenLogin(a, "bad"); w.Code != 401 {
		t.Fatalf("status %d", w.Code)
	}
}

// A personal token sent without kind (as an OAuth token would be) gets the
// same checks: the server asks GitLab what the token is instead of trusting
// the request.
func TestPersonalTokenOnOAuthPathIsChecked(t *testing.T) {
	a, _, idp := setup(t, []string{"acme/eng"})
	idp.scopes = []string{"read_api"}
	if w := login(a, "good"); w.Code != 403 || !strings.Contains(w.Body.String(), `"token_login_disabled"`) {
		t.Fatalf("token login off: status %d body %s", w.Code, w.Body)
	}
	a.conn.TokenLogin = true
	idp.scopes = []string{"api"}
	if w := login(a, "good"); w.Code != 403 || !strings.Contains(w.Body.String(), `"token_scope"`) {
		t.Fatalf("broad token: status %d body %s", w.Code, w.Body)
	}
	idp.scopes = []string{"read_api"}
	if w := login(a, "good"); w.Code != 200 {
		t.Fatalf("read-only token: status %d", w.Code)
	}
}

func TestLoginUnknownKind(t *testing.T) {
	a, _, _ := setup(t, []string{"acme/eng"})
	r := httptest.NewRequest("POST", "/api/session", strings.NewReader(`{"access_token":"good","kind":"magic"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	a.Login(w, r)
	if w.Code != 400 {
		t.Fatalf("status %d", w.Code)
	}
}

func TestLoginNotAllowed(t *testing.T) {
	a, _, _ := setup(t, []string{"other"})
	w := login(a, "good")
	if w.Code != 403 || !strings.Contains(w.Body.String(), `"not_allowed"`) || len(w.Result().Cookies()) != 0 {
		t.Fatalf("status %d body %s", w.Code, w.Body)
	}
}

func TestLoginAllowAll(t *testing.T) {
	a, _, _ := setup(t, []string{"*"})
	if w := login(a, "good"); w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
}

func TestLoginInvalidToken(t *testing.T) {
	a, _, _ := setup(t, []string{"acme"})
	w := login(a, "bad")
	if w.Code != 401 || !strings.Contains(w.Body.String(), `"unauthenticated"`) {
		t.Fatalf("status %d body %s", w.Code, w.Body)
	}
}

func TestLoginAdmin(t *testing.T) {
	a, _, _ := setup(t, []string{"acme"}, "bob", "alice")
	if w := login(a, "good"); !strings.Contains(w.Body.String(), `"admin":true`) {
		t.Fatalf("body %s", w.Body)
	}
}

// An admin listed as id:N is matched on the forge's numeric user ID, which a renamed or
// deleted account doesn't hand on to whoever takes its username next.
func TestLoginAdminMatchesByID(t *testing.T) {
	for _, c := range []struct {
		admins []string
		admin  bool
	}{
		{[]string{"id:1234"}, true},
		{[]string{"id:99"}, false},
		{[]string{"id:99", "alice"}, true}, // usernames still work
		{[]string{"bob"}, false},
	} {
		a, _, _ := setup(t, []string{"acme"}, c.admins...)
		body := login(a, "good").Body.String()
		if got := strings.Contains(body, `"admin":true`); got != c.admin {
			t.Errorf("admins %v: admin=%v, want %v", c.admins, got, c.admin)
		}
	}
	// The same username with another ID isn't the admin who was listed.
	a, _, idp := setup(t, []string{"acme"}, "id:1234")
	idp.id.ID = 5678
	if strings.Contains(login(a, "good").Body.String(), `"admin":true`) {
		t.Error("alice with a new ID must not be admin")
	}
}

func TestLoginRefreshesGroups(t *testing.T) {
	a, _, idp := setup(t, []string{"*"})
	idp.id.Groups = []string{"a"}
	login(a, "good")
	idp.id.Groups = []string{"b"}
	c := sessionCookie(t, login(a, "good"))
	var got User
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(c)
	a.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got, _ = UserFrom(r.Context()) })).ServeHTTP(httptest.NewRecorder(), r)
	if len(got.Groups) != 1 || got.Groups[0] != "b" {
		t.Fatalf("groups = %v", got.Groups)
	}
}

func TestMeRequiresSession(t *testing.T) {
	a, _, _ := setup(t, []string{"acme"})
	if w := me(a, nil); w.Code != 401 {
		t.Fatalf("no cookie: %d", w.Code)
	}
	if w := me(a, &http.Cookie{Name: CookieName, Value: "forged"}); w.Code != 401 {
		t.Fatalf("bad cookie: %d", w.Code)
	}
	c := sessionCookie(t, login(a, "good"))
	if w := me(a, c); w.Code != 200 || !strings.Contains(w.Body.String(), `"username":"alice"`) {
		t.Fatalf("me: %d %s", w.Code, w.Body)
	}
}

func TestLogoutDeletesSession(t *testing.T) {
	a, _, _ := setup(t, []string{"acme"})
	c := sessionCookie(t, login(a, "good"))
	r := httptest.NewRequest("DELETE", "/api/session", nil)
	r.AddCookie(c)
	w := httptest.NewRecorder()
	a.Require(http.HandlerFunc(a.Logout)).ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatalf("logout %d", w.Code)
	}
	if w := me(a, c); w.Code != 401 {
		t.Fatalf("me after logout %d", w.Code)
	}
}

func TestLoginUsesTheConfiguredSessionLifetime(t *testing.T) {
	conn, st := addForge(t, forge.Conn{AllowedGroups: []string{"*"}})
	idp := &fakeIdP{id: forge.Identity{ID: 1234, Username: "alice"}}
	cfg := config.Config{PublicURL: "https://pullabel.example.com", SessionTTL: 2 * time.Hour}
	a := NewAuth(cfg, conn, st, idp, func() time.Time { return now })
	c := sessionCookie(t, login(a, "good"))
	if !c.Expires.Equal(now.Add(2 * time.Hour)) {
		t.Errorf("cookie expires %v", c.Expires)
	}
	s, err := st.GetSession(context.Background(), c.Value, now)
	if err != nil || !s.ExpiresAt.Equal(now.Add(2*time.Hour)) {
		t.Fatalf("stored session = %+v, %v", s, err)
	}
}
