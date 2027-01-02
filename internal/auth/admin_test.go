package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

func adminSetup(t *testing.T, publicURL string) (*Admin, *store.Store) {
	t.Helper()
	st, err := store.Open(context.Background(), "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return NewAdmin(config.Config{PublicURL: publicURL}, st, func() time.Time { return now }), st
}

// adminToken makes a link and returns the part of it that the page sends.
func adminToken(t *testing.T, a *Admin) string {
	t.Helper()
	link, expires, err := AdminLink(context.Background(), a.st, a.cfg.PublicURL, now)
	if err != nil {
		t.Fatal(err)
	}
	if !expires.Equal(now.Add(10 * time.Minute)) {
		t.Errorf("the link works until %v, want 10 minutes", expires)
	}
	parts := regexp.MustCompile(`^(.*)/admin#([0-9a-f]{32})$`).FindStringSubmatch(link)
	if parts == nil || parts[1] != a.cfg.PublicURL {
		t.Fatalf("link = %q", link)
	}
	return parts[2]
}

func openLink(a *Admin, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/admin/session", strings.NewReader(body))
	w := httptest.NewRecorder()
	a.Login(w, r)
	return w
}

// behind asks for something only a server admin gets.
func behind(a *Admin, h http.HandlerFunc, c *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/api/admin/forges", nil)
	if c != nil {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	a.Require(h).ServeHTTP(w, r)
	return w
}

func welcome(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("welcome")) }

func adminCookie(t *testing.T, a *Admin) *http.Cookie {
	t.Helper()
	w := openLink(a, `{"token":"`+adminToken(t, a)+`"}`)
	cookies := w.Result().Cookies()
	if w.Code != 204 || len(cookies) != 1 {
		t.Fatalf("opening a link: %d %s, %d cookies", w.Code, w.Body, len(cookies))
	}
	return cookies[0]
}

func TestAdminSignIn(t *testing.T) {
	a, _ := adminSetup(t, "https://pullabel.example.com")
	token := adminToken(t, a)
	w := openLink(a, `{"token":"`+token+`"}`)
	cookies := w.Result().Cookies()
	if w.Code != 204 || len(cookies) != 1 {
		t.Fatalf("status %d: %s, %d cookies", w.Code, w.Body, len(cookies))
	}
	c := cookies[0]
	if c.Name != "pullabel_admin" || c.Path != "/api/admin" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || !c.Expires.Equal(now.Add(8*time.Hour)) {
		t.Errorf("cookie = %+v", c)
	}
	if c.Value == token {
		t.Error("the link's token is the session's too")
	}
	if got := behind(a, welcome, c); got.Body.String() != "welcome" {
		t.Errorf("signed in: %d %s", got.Code, got.Body)
	}

	if w := openLink(a, `{"token":"`+token+`"}`); w.Code != 401 || !strings.Contains(w.Body.String(), `"unauthenticated"`) || len(w.Result().Cookies()) != 0 {
		t.Errorf("the link again: %d %s, %d cookies", w.Code, w.Body, len(w.Result().Cookies()))
	}
	for _, body := range []string{"", "{}", `{"token":""}`, `{"token":"x","more":1}`} {
		if w := openLink(a, body); w.Code != 400 || len(w.Result().Cookies()) != 0 {
			t.Errorf("%q: %d %s, want 400", body, w.Code, w.Body)
		}
	}
	for what, c := range map[string]*http.Cookie{"no cookie": nil, "a made-up one": {Name: AdminCookieName, Value: "x"}} {
		if w := behind(a, welcome, c); w.Code != 401 || !strings.Contains(w.Body.String(), `"unauthenticated"`) {
			t.Errorf("%s: %d %s, want 401", what, w.Code, w.Body)
		}
	}
}

// On this machine alone, Pullabel is at http://localhost, where a browser
// wouldn't send a Secure cookie back.
func TestAdminSignInWithoutHTTPS(t *testing.T) {
	a, _ := adminSetup(t, "http://localhost:8080")
	if c := adminCookie(t, a); c.Secure {
		t.Errorf("cookie = %+v", c)
	}
}

// The link is good for 10 minutes and the session for 8 hours, by the server's
// clock: a browser can send a cookie for as long as it likes.
func TestAdminTimesOut(t *testing.T) {
	a, _ := adminSetup(t, "https://pullabel.example.com")
	at := func(d time.Duration) { a.now = func() time.Time { return now.Add(d) } }
	late, inTime := adminToken(t, a), adminToken(t, a)

	at(10 * time.Minute)
	if w := openLink(a, `{"token":"`+late+`"}`); w.Code != 401 || len(w.Result().Cookies()) != 0 {
		t.Errorf("a link after 10 minutes: %d %s, want 401", w.Code, w.Body)
	}
	at(10*time.Minute - time.Second)
	w := openLink(a, `{"token":"`+inTime+`"}`)
	if w.Code != 204 {
		t.Fatalf("a link just before: %d %s", w.Code, w.Body)
	}
	c, opened := w.Result().Cookies()[0], 10*time.Minute-time.Second
	at(opened + 8*time.Hour - time.Second)
	if w := behind(a, welcome, c); w.Code != 200 {
		t.Errorf("a session just before 8 hours: %d %s", w.Code, w.Body)
	}
	at(opened + 8*time.Hour)
	if w := behind(a, welcome, c); w.Code != 401 {
		t.Errorf("a session after 8 hours: %d %s, want 401", w.Code, w.Body)
	}
}

func TestAdminSignOut(t *testing.T) {
	a, _ := adminSetup(t, "https://pullabel.example.com")
	c := adminCookie(t, a)
	w := behind(a, a.Logout, c)
	gone := w.Result().Cookies()
	if w.Code != 204 || len(gone) != 1 || gone[0].Name != AdminCookieName || gone[0].Path != "/api/admin" || gone[0].MaxAge >= 0 {
		t.Errorf("sign out: %d, cookies %+v", w.Code, gone)
	}
	if w := behind(a, welcome, c); w.Code != 401 {
		t.Errorf("after signing out: %d, want 401", w.Code)
	}
}

// A 401 would send people off to make a link, which wouldn't help.
func TestAdminWithoutADatabase(t *testing.T) {
	a, st := adminSetup(t, "https://pullabel.example.com")
	token, c := adminToken(t, a), adminCookie(t, a)
	st.Close()
	for what, w := range map[string]*httptest.ResponseRecorder{
		"signing in": openLink(a, `{"token":"`+token+`"}`), "signed in": behind(a, welcome, c),
	} {
		if w.Code != 500 || strings.TrimSpace(w.Body.String()) != `{"error":"internal"}` || len(w.Result().Cookies()) != 0 {
			t.Errorf("%s: %d %s, want 500 internal", what, w.Code, w.Body)
		}
	}
}

// Being the admin of a forge doesn't make someone the server's.
func TestForgeSessionIsNoAdmin(t *testing.T) {
	a, st := adminSetup(t, "https://pullabel.example.com")
	conn, err := st.AddForge(context.Background(), forge.Conn{Slug: "acme", Name: "Acme", Kind: "gitlab", URL: "https://gitlab.example.com", AllowedGroups: []string{"*"}, Admins: []string{"alice"}})
	if err != nil {
		t.Fatal(err)
	}
	idp := &fakeIdP{id: forge.Identity{ID: 1234, Username: "alice"}}
	w := login(NewAuth(a.cfg, conn, st.Forge(conn.ID), idp, a.now), "good")
	if !strings.Contains(w.Body.String(), `"admin":true`) {
		t.Fatalf("alice isn't the forge's admin: %s", w.Body)
	}
	c := &http.Cookie{Name: AdminCookieName, Value: sessionCookie(t, w).Value}
	if w := behind(a, welcome, c); w.Code != 401 {
		t.Errorf("with a forge admin's session: %d, want 401", w.Code)
	}
}
