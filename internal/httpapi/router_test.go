package httpapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/auth"
	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
)

// builtUI is a small web app, with a folder that a forge can have the name of.
var builtUI = fstest.MapFS{
	"index.html": {Data: []byte(`<!doctype html><meta name="pullabel-base" content="" />` +
		`<meta name="pullabel-command" content="pullabel-annotate" /><title>Pullabel</title>`)},
	"assets/app.js":   {Data: []byte("console.log(1)")},
	"favicon.svg":     {Data: []byte("<svg/>")},
	"images/dark.png": {Data: []byte("png")},
}

// get asks h for a path as it's written, which a client would clean up first.
func get(h http.Handler, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// isPage says whether res is the web app's page for a base path.
func isPage(res *httptest.ResponseRecorder, base string) bool {
	return res.Code == 200 && strings.HasPrefix(res.Header().Get("Content-Type"), "text/html") &&
		strings.Contains(res.Body.String(), `<meta name="pullabel-base" content="`+base+`" />`)
}

// notFound says whether res is a 404 that sends people nowhere else.
func notFound(res *httptest.ResponseRecorder) bool {
	return res.Code == 404 && res.Header().Get("Location") == ""
}

const rootPolicy = "default-src 'self'; connect-src 'self'; img-src 'self' data:; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

func TestRoot(t *testing.T) {
	st := openStore(t)
	chooser := func(h http.Handler) {
		t.Helper()
		res := get(h, "/")
		if !isPage(res, "") {
			t.Errorf("/: %d %s, want the page with no base", res.Code, res.Body)
		}
		if got := res.Header().Get("Content-Security-Policy"); got != rootPolicy {
			t.Errorf("/: policy = %q", got)
		}
	}
	// Without a forge there's one thing to do.
	for _, path := range []string{"/", "/?choose"} {
		if res := get(newRouter(st, tokenIdP{}, builtUI), path); res.Code != 302 || res.Header().Get("Location") != "/admin" {
			t.Errorf("%s with no forge: %d to %q, want /admin", path, res.Code, res.Header().Get("Location"))
		}
	}

	addForge(t, st, forge.Conn{Slug: "acme"})
	if res := get(newRouter(st, tokenIdP{}, builtUI), "/?next=https://evil.example"); res.Code != 302 || res.Header().Get("Location") != "/acme/" {
		t.Errorf("/ with one forge: %d to %q, want /acme/", res.Code, res.Header().Get("Location"))
	}
	// The list, when it's asked for.
	if res := get(newRouter(st, tokenIdP{}, builtUI), "/?choose"); !isPage(res, "") {
		t.Errorf("/?choose with one forge: %d %s, want the page", res.Code, res.Body)
	}

	addForge(t, st, forge.Conn{Slug: "globex"})
	h := newRouter(st, tokenIdP{}, builtUI)
	chooser(h)

	// Every forge's sign-in comes back to /callback. Only the browser knows which
	// one's it was, so the page names none. The admin page is about all of them.
	for _, path := range []string{"/callback?code=1&state=2", "/admin", "/admin/", "/admin/new", "/admin/forges/acme"} {
		if res := get(h, path); !isPage(res, "") || res.Header().Get("Content-Security-Policy") != rootPolicy {
			t.Errorf("%s: %d %q %s", path, res.Code, res.Header().Get("Content-Security-Policy"), res.Body)
		}
	}
}

func TestForgeList(t *testing.T) {
	st := openStore(t)
	if res := get(newRouter(st, tokenIdP{}, nil), "/api/forges"); res.Code != 200 || strings.TrimSpace(res.Body.String()) != "[]" {
		t.Errorf("no forges: %d %s", res.Code, res.Body)
	}
	addForge(t, st, forge.Conn{Slug: "partners", Name: "Partners", AllowedGroups: []string{"secret/group"}, Admins: []string{"id:7"}})
	addForge(t, st, forge.Conn{Slug: "internal", Name: "Internal", Kind: "gitea", URL: "https://acme.example:3000/git", ClientID: "c"})
	res := get(newRouter(st, tokenIdP{}, nil), "/api/forges")
	// By name, and nothing else about them: anyone can ask.
	want := `[{"slug":"internal","name":"Internal","kind":"gitea","host":"acme.example:3000"},{"slug":"partners","name":"Partners","kind":"gitlab","host":"gitlab.example.com"}]`
	if got := strings.TrimSpace(res.Body.String()); res.Code != 200 || got != want {
		t.Errorf("forges = %d %s\nwant %s", res.Code, got, want)
	}
}

func TestBaseAndPolicyPerForge(t *testing.T) {
	st := openStore(t)
	addForge(t, st, forge.Conn{Slug: "acme"})
	addForge(t, st, forge.Conn{Slug: "globex", Kind: "gitea", URL: "https://git.globex.example", ClientID: "c"})
	h := newRouter(st, tokenIdP{}, builtUI)
	for slug, host := range map[string]string{"acme": "https://gitlab.example.com", "globex": "https://git.globex.example"} {
		policy := "default-src 'self'; connect-src 'self' " + host + "; img-src 'self' data: " + host + "; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
		for _, path := range []string{"/", "/datasets/x", "/callback?code=1"} {
			res := get(h, "/"+slug+path)
			if !isPage(res, "/"+slug) {
				t.Errorf("/%s%s: %d %s", slug, path, res.Code, res.Body)
			}
			if got := res.Header().Get("Content-Security-Policy"); got != policy {
				t.Errorf("/%s%s: policy = %q, want %q", slug, path, got, policy)
			}
		}
	}
	if res := get(h, "/acme?next=https://evil.example"); res.Code != 302 || res.Header().Get("Location") != "/acme/" {
		t.Errorf("/acme: %d to %q, want /acme/", res.Code, res.Header().Get("Location"))
	}
}

// The server fills the page in by looking for these.
func TestPageTemplate(t *testing.T) {
	html, err := os.ReadFile("../../web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, blank := range []string{emptyBase, plainCommand} {
		if n := strings.Count(string(html), blank); n != 1 {
			t.Errorf("web/index.html has %q %d times, want once", blank, n)
		}
	}
}

// The admin page says how to get in, the way this server is run. How that is
// concerns nobody on the others.
func TestOnlyTheAdminPageHasTheCommand(t *testing.T) {
	st := openStore(t)
	addForge(t, st, forge.Conn{Slug: "acme"})
	h := NewRouter(config.Config{PublicURL: origin}, st, builtUI, RouterOptions{Command: `npx "pullabel" <annotate>`})
	for path, command := range map[string]string{
		"/admin": "npx &#34;pullabel&#34; &lt;annotate&gt;", "/admin/new": "npx &#34;pullabel&#34; &lt;annotate&gt;",
		"/?choose": "pullabel-annotate", "/callback": "pullabel-annotate", "/acme/": "pullabel-annotate",
	} {
		if res := get(h, path); res.Code != 200 || !strings.Contains(res.Body.String(), `<meta name="pullabel-command" content="`+command+`" />`) {
			t.Errorf("%s: %d %s, want the command %s", path, res.Code, res.Body, command)
		}
	}
}

// A browser at an address that isn't there gets a page to go on from, which a
// link from before 0.7.0 is: it lacks the forge. Anything else gets a plain 404.
func TestNoPageHere(t *testing.T) {
	st := openStore(t)
	addForge(t, st, forge.Conn{Slug: "acme"})
	ask := func(h http.Handler, method, path, accept string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Accept", accept)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	const browser = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"
	plain := func(res *httptest.ResponseRecorder) bool {
		return notFound(res) && res.Body.String() == "404 page not found\n"
	}
	h := newRouter(st, tokenIdP{}, builtUI)
	for _, path := range []string{"/nope", "/nope/", "/nope/datasets/x", "/datasets/x/label", "/assets"} {
		res := ask(h, "GET", path, browser)
		if !notFound(res) || !strings.Contains(res.Body.String(), `<meta name="pullabel-base" content="" />`) || !strings.HasPrefix(res.Header().Get("Content-Type"), "text/html") {
			t.Errorf("%s in a browser: %d %s, want the page for no forge, and 404", path, res.Code, res.Body)
		}
		if p, c := res.Header().Get("Content-Security-Policy"), res.Header().Get("Cache-Control"); p != rootPolicy || c != "no-cache" {
			t.Errorf("%s in a browser: policy %q, Cache-Control %q", path, p, c)
		}
		for _, accept := range []string{"", "*/*", "application/json"} {
			if res := ask(h, "GET", path, accept); !plain(res) {
				t.Errorf("%s with Accept %q: %d %s, want a plain 404", path, accept, res.Code, res.Body)
			}
		}
	}
	for _, c := range [][2]string{{"GET", "/nope.png"}, {"GET", "/assets/missing.js"}, {"POST", "/nope"}, {"GET", "//evil.example"}} {
		if res := ask(h, c[0], c[1], browser); !plain(res) {
			t.Errorf("%s %s in a browser: %d %s, want a plain 404", c[0], c[1], res.Code, res.Body)
		}
	}
	// Before the web app is built, there's no page to give.
	if res := ask(newRouter(st, tokenIdP{}, nil), "GET", "/nope", browser); !plain(res) {
		t.Errorf("/nope with no web app: %d %s", res.Code, res.Body)
	}
}

func TestFiles(t *testing.T) {
	st := openStore(t)
	addForge(t, st, forge.Conn{Slug: "acme"})
	h := newRouter(st, tokenIdP{}, builtUI)
	if res := get(h, "/assets/app.js"); res.Code != 200 || res.Body.String() != "console.log(1)" || !strings.Contains(res.Header().Get("Content-Type"), "javascript") {
		t.Errorf("/assets/app.js: %d %q %s", res.Code, res.Body, res.Header().Get("Content-Type"))
	}
	if res := get(h, "/favicon.svg"); res.Code != 200 {
		t.Errorf("/favicon.svg: %d", res.Code)
	}
	// A built file has a hash of what's in it in its name, so browsers can keep
	// it. The page, which says which files those are, they ask for each time.
	for path, want := range map[string]string{
		"/assets/app.js": "public, max-age=31536000, immutable", "/assets/missing.js": "", "/favicon.svg": "",
		"/acme/": "no-cache", "/acme/datasets/x": "no-cache", "/callback": "no-cache", "/?choose": "no-cache", "/admin": "no-cache",
	} {
		if got := get(h, path).Header().Get("Cache-Control"); got != want {
			t.Errorf("%s: Cache-Control = %q, want %q", path, got, want)
		}
	}
	// Files are at the root only, and folders aren't listed.
	for _, path := range []string{
		"/assets/missing.js", "/assets", "/assets/", "/images/", "/acme/assets/app.js", "/acme/favicon.svg",
		"/nope", "/nope/", "/nope/datasets/x", "/datasets/x", "/api", "/api/", "/api/config", "/api/me", "/admin/app.js",
	} {
		if res := get(h, path); !notFound(res) {
			t.Errorf("%s: %d to %q, want 404", path, res.Code, res.Header().Get("Location"))
		}
	}
	// Under /api/, a forge answers in JSON.
	for _, path := range []string{"/acme/api", "/acme/api/", "/acme/api/nope"} {
		if res := get(h, path); !notFound(res) || !strings.Contains(res.Body.String(), `{"error":"not_found"}`) {
			t.Errorf("%s: %d to %q: %s, want 404 in JSON", path, res.Code, res.Header().Get("Location"), res.Body)
		}
	}
	// Before the web app is built, there's the API and nothing else.
	h = newRouter(st, tokenIdP{}, nil)
	if res := get(h, "/acme/api/config"); res.Code != 200 {
		t.Errorf("/acme/api/config with no web app: %d", res.Code)
	}
	for _, path := range []string{"/acme/", "/callback", "/admin", "/favicon.svg"} {
		if res := get(h, path); !notFound(res) {
			t.Errorf("%s with no web app: %d, want 404", path, res.Code)
		}
	}
}

// A folder among the web app's files doesn't get in the way of a forge.
func TestForgeComesBeforeFiles(t *testing.T) {
	st := openStore(t)
	conn, _ := addForge(t, st, forge.Conn{Slug: "images"})
	h := newRouter(st, tokenIdP{}, builtUI)
	if res := get(h, "/images"); res.Code != 302 || res.Header().Get("Location") != "/images/" {
		t.Errorf("/images: %d to %q, want /images/", res.Code, res.Header().Get("Location"))
	}
	if res := get(h, "/images/"); !isPage(res, "/images") {
		t.Errorf("/images/: %d %s, want the forge's page", res.Code, res.Body)
	}
	if res := get(h, "/images/api/config"); res.Code != 200 || !strings.Contains(res.Body.String(), conn.ID) {
		t.Errorf("/images/api/config: %d %s", res.Code, res.Body)
	}
	if res := get(h, "/images/dark.png"); !notFound(res) {
		t.Errorf("/images/dark.png: %d, want 404: that address is the forge's", res.Code)
	}
}

// Paths that could mean something else once cleaned up or decoded: 404, and
// never a redirect, which might go to another site or forge.
func TestOddPaths(t *testing.T) {
	st := openStore(t)
	addForge(t, st, forge.Conn{Slug: "acme"})
	addForge(t, st, forge.Conn{Slug: "globex"})
	h := newRouter(st, tokenIdP{}, builtUI)
	for _, path := range []string{
		"//", "//evil.example", "//evil.example/", "//acme/", "///acme/", "/acme//", "/acme//evil.example", "/acme//api/config", "/acme/api//config",
		"/./acme/", "/acme/.", "/acme/./api/config", "/acme/..", "/acme/../globex/api/config", "/../api/config",
		"/%2e%2e/api/config", "/%2F%2Fevil.example", "/%2Facme/api/config", "/acme%2Fapi/config", "/acme%2F", "/acme%5Capi/config", "/%61cme/api/config",
		"/ACME", "/ACME/", "/Acme/api/config", "/acme%20/", "/acme;/", "/acme./",
	} {
		if res := get(h, path); !notFound(res) {
			t.Errorf("%s: %d to %q, want 404", path, res.Code, res.Header().Get("Location"))
		}
	}
}

func TestHealth(t *testing.T) {
	st := openStore(t)
	h := newRouter(st, tokenIdP{}, nil)
	for _, path := range []string{"/healthz", "/readyz"} {
		if res := get(h, path); res.Code != 200 || res.Body.String() != "ok" {
			t.Errorf("%s: %d %s", path, res.Code, res.Body)
		}
	}
	st.Close()
	// Being alive doesn't depend on the database: a restart wouldn't help.
	if res := get(h, "/healthz"); res.Code != 200 {
		t.Errorf("/healthz without the database: %d", res.Code)
	}
	if res := get(h, "/readyz"); res.Code != 503 {
		t.Errorf("/readyz without the database: %d, want 503", res.Code)
	}
	if h.(*router).forges.Load().handlers != nil {
		t.Error("the health checks read the forges")
	}
}

// Two forges, where one's slug starts with the other's.
func TestCookieStaysOnItsForge(t *testing.T) {
	st := openStore(t)
	addForge(t, st, forge.Conn{Slug: "acme"})
	addForge(t, st, forge.Conn{Slug: "acme-eu"})
	idp := tokenIdP{"uma-token": {ID: 200, Username: "uma"}}
	ts := serve(t, newRouter(st, idp, nil))

	c := signIn(t, ts.URL+"/acme", "uma-token")
	me := func(slug string) int {
		t.Helper()
		c.base = ts.URL + "/" + slug
		return c.json("GET", "/api/me", nil, nil)
	}
	if code := me("acme"); code != 200 {
		t.Fatalf("acme, signed in: %d", code)
	}
	if code := me("acme-eu"); code != 401 {
		t.Errorf("acme-eu, signed in on acme only: %d, want 401", code)
	}

	// The same person on the other forge, with the same browser.
	res := c.do("POST", "/api/session", map[string]string{"access_token": "uma-token"})
	res.Body.Close()
	cookies := res.Cookies()
	if len(cookies) != 1 || cookies[0].Name != auth.CookieName || cookies[0].Path != "/acme-eu" {
		t.Fatalf("cookies = %v, want one for /acme-eu", cookies)
	}
	if a, eu := me("acme"), me("acme-eu"); a != 200 || eu != 200 {
		t.Errorf("signed in on both: %d and %d", a, eu)
	}
	// Copied by hand to an address it isn't for, the cookie is worth nothing.
	copied := &http.Cookie{Name: auth.CookieName, Value: cookies[0].Value}
	if eu, a := get(ts.Config.Handler, "/acme-eu/api/me", copied), get(ts.Config.Handler, "/acme/api/me", copied); eu.Code != 200 || a.Code != 401 {
		t.Errorf("acme-eu's cookie: %d there, %d on acme, want 200 and 401", eu.Code, a.Code)
	}

	// Signing out of one leaves the other.
	if code := c.json("DELETE", "/api/session", map[string]any{}, nil); code != 204 {
		t.Fatalf("sign out of acme-eu: %d", code)
	}
	if a, eu := me("acme"), me("acme-eu"); a != 200 || eu != 401 {
		t.Errorf("signed out of acme-eu: %d on acme, %d there, want 200 and 401", a, eu)
	}
	if u, _ := url.Parse(ts.URL + "/acme-eu/"); len(c.http.Jar.Cookies(u)) != 0 {
		t.Errorf("the browser still has acme-eu's cookie: %v", c.http.Jar.Cookies(u))
	}
	if res := get(ts.Config.Handler, "/acme-eu/api/me", copied); res.Code != 401 {
		t.Errorf("the cookie after signing out: %d, want 401", res.Code)
	}
}

// fakeClock is a time of day that only moves when it's told to.
type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time          { return c.now }
func (c *fakeClock) advance(d time.Duration) { c.now = c.now.Add(d) }

func newClock() *fakeClock { return &fakeClock{now: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)} }

func TestForgeChangesArePickedUp(t *testing.T) {
	ctx, st, clock := context.Background(), openStore(t), newClock()
	made := map[string]int{} // how many handlers each forge has had, by name
	idp := tokenIdP{"uma-token": {ID: 200, Username: "uma", Groups: []string{"acme/eng"}}}
	h := NewRouter(config.Config{PublicURL: origin}, st, nil, RouterOptions{
		Now:      clock.Now,
		Identity: func(c forge.Conn) forge.IdentityProvider { made[c.Name]++; return idp },
	})
	signIn := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/acme/api/session", strings.NewReader(`{"access_token":"uma-token"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	status := func(path string, want int, cookies ...*http.Cookie) {
		t.Helper()
		if res := get(h, path, cookies...); res.Code != want {
			t.Errorf("%s: %d %s, want %d", path, res.Code, strings.TrimSpace(res.Body.String()), want)
		}
	}

	status("/acme/api/config", 404)
	acme, _ := addForge(t, st, forge.Conn{Slug: "acme", Name: "Acme"})
	addForge(t, st, forge.Conn{Slug: "globex", Name: "Globex"})
	status("/acme/api/config", 404)
	clock.advance(10*time.Second - 1)
	status("/acme/api/config", 404)
	clock.advance(1)
	status("/acme/api/config", 200)

	// Narrowing who may sign in applies from the next sign-in.
	in := signIn()
	if in.Code != 200 {
		t.Fatalf("sign in: %d %s", in.Code, in.Body)
	}
	session := in.Result().Cookies()[0]
	acme.AllowedGroups = []string{"acme/ops"}
	if err := st.UpdateForge(ctx, acme); err != nil {
		t.Fatal(err)
	}
	clock.advance(10 * time.Second)
	if res := signIn(); res.Code != 403 || !strings.Contains(res.Body.String(), "not_allowed") {
		t.Errorf("signing in from outside the new groups: %d %s, want 403", res.Code, res.Body)
	}
	status("/acme/api/me", 200, session)

	// A new slug is a new address.
	acme.Slug = "acme-2"
	if err := st.UpdateForge(ctx, acme); err != nil {
		t.Fatal(err)
	}
	clock.advance(10 * time.Second)
	status("/acme/api/config", 404)
	status("/acme-2/api/config", 200)

	if err := st.DeleteForge(ctx, acme.ID); err != nil {
		t.Fatal(err)
	}
	clock.advance(10 * time.Second)
	status("/acme-2/api/config", 404)

	// A handler lasts until its forge changes.
	for name, want := range map[string]int{"Acme": 3, "Globex": 1} {
		if made[name] != want {
			t.Errorf("%s had %d handlers, want %d", name, made[name], want)
		}
	}
}

// A forge removed, and another added with the same settings before the server
// looked again. It has the other's address, and nothing else of it.
func TestForgeReplacedByItsTwin(t *testing.T) {
	st, clock := openStore(t), newClock()
	idp := tokenIdP{"uma-token": {ID: 200, Username: "uma"}}
	ts := serve(t, NewRouter(config.Config{PublicURL: origin}, st, nil, RouterOptions{
		Now:      clock.Now,
		Identity: func(forge.Conn) forge.IdentityProvider { return idp },
	}))
	first, _ := addForge(t, st, forge.Conn{Slug: "acme"})
	c := signIn(t, ts.URL+"/acme", "uma-token")
	if err := st.DeleteForge(context.Background(), first.ID); err != nil {
		t.Fatal(err)
	}
	second, _ := addForge(t, st, forge.Conn{Slug: "acme"})
	clock.advance(10 * time.Second)
	var cfg struct{ ID string }
	if code := c.json("GET", "/api/config", nil, &cfg); code != 200 || cfg.ID != second.ID {
		t.Errorf("config: %d with ID %s, want the second forge's, %s", code, cfg.ID, second.ID)
	}
	if code := c.json("GET", "/api/me", nil, nil); code != 401 {
		t.Errorf("the first forge's session: %d, want 401", code)
	}
}

// Fifty requests find the list too old at once. One reads it again, and none
// of them is answered from the old one.
func TestRefreshUnderLoad(t *testing.T) {
	st, clock := openStore(t), newClock()
	h := NewRouter(config.Config{PublicURL: origin}, st, nil, RouterOptions{Now: clock.Now}).(*router)
	gone, _ := addForge(t, st, forge.Conn{Slug: "gone"})
	if res := get(h, "/gone/api/config"); res.Code != 200 {
		t.Fatalf("before: %d", res.Code)
	}
	var reads atomic.Int32
	read := h.read
	h.read = func(ctx context.Context) ([]forge.Conn, error) {
		reads.Add(1)
		time.Sleep(20 * time.Millisecond) // long enough for the rest to arrive
		return read(ctx)
	}
	if err := st.DeleteForge(context.Background(), gone.ID); err != nil {
		t.Fatal(err)
	}
	addForge(t, st, forge.Conn{Slug: "new"})
	clock.advance(10 * time.Second)

	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			path, want := "/new/api/config", 200
			if i%2 == 1 {
				path, want = "/gone/api/config", 404
			}
			if res := get(h, path); res.Code != want {
				t.Errorf("%s: %d, want %d", path, res.Code, want)
			}
		})
	}
	wg.Wait()
	if n := reads.Load(); n != 1 {
		t.Errorf("the forges were read %d times, want once", n)
	}
}

func TestReadingTheForgesFails(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	st, clock := openStore(t), newClock()
	addForge(t, st, forge.Conn{Slug: "acme"})
	h := NewRouter(config.Config{PublicURL: origin}, st, builtUI, RouterOptions{Now: clock.Now}).(*router)
	read, reads := h.read, 0
	down := func(context.Context) ([]forge.Conn, error) { reads++; return nil, errors.New("database is down") }
	status := func(path string, want int) {
		t.Helper()
		if res := get(h, path); res.Code != want {
			t.Errorf("%s: %d %s, want %d", path, res.Code, strings.TrimSpace(res.Body.String()), want)
		}
	}

	// Never read: the server can't tell which forges there are, and says so
	// rather than that there are none.
	h.read = down
	for _, path := range []string{"/", "/api/forges", "/acme/"} {
		status(path, 503)
	}
	if reads != 1 {
		t.Errorf("%d reads, want one in 10 seconds", reads)
	}
	h.read = read
	status("/acme/", 503)
	clock.advance(10 * time.Second)
	status("/acme/", 200)

	// Read before: the last list stays in use.
	h.read, reads = down, 0
	logs.Reset()
	clock.advance(10 * time.Second)
	status("/acme/", 200)
	status("/acme/api/config", 200)
	if reads != 1 || strings.Count(logs.String(), "database is down") != 1 {
		t.Errorf("%d reads, want 1, and the error logged once: %s", reads, &logs)
	}
	h.read = read
	addForge(t, st, forge.Conn{Slug: "globex"})
	clock.advance(10*time.Second - 1)
	status("/globex/", 404)
	clock.advance(1)
	status("/globex/", 200)
}

// While the database doesn't answer, what can do without it does. The first
// read is another matter: without it there's nothing to go by.
func TestDatabaseThatDoesntAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := NewRouter(config.Config{PublicURL: origin}, nil, builtUI, RouterOptions{}).(*router)
		acme := forge.Conn{ID: "1", Slug: "acme", Kind: "gitlab", URL: "https://gitlab.example.com"}
		globex := forge.Conn{ID: "2", Slug: "globex", Kind: "gitlab", URL: "https://gitlab.example.com"}
		answersIn := func(d time.Duration, conns ...forge.Conn) {
			h.read = func(ctx context.Context) ([]forge.Conn, error) {
				select {
				case <-time.After(d):
					return conns, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
		}
		ask := func(path string, want int, after time.Duration) {
			t.Helper()
			began := time.Now()
			res := get(h, path)
			if took := time.Since(began); res.Code != want || took != after {
				t.Errorf("%s: %d after %v, want %d after %v", path, res.Code, took, want, after)
			}
		}

		answersIn(time.Hour)
		ask("/acme/", 503, 5*time.Second)
		ask("/acme/", 503, 0)
		time.Sleep(5 * time.Second) // 10 since that read began
		answersIn(2*time.Second, acme)
		ask("/acme/", 200, 2*time.Second)

		// Later it stops answering.
		time.Sleep(8 * time.Second)
		answersIn(time.Hour)
		ask("/acme/", 200, time.Second)
		ask("/acme/", 200, 0) // one wait for everyone
		time.Sleep(8 * time.Second)
		ask("/acme/", 200, 0) // it gave up, and the next try isn't due

		// It's back, with a change.
		time.Sleep(time.Second)
		answersIn(500*time.Millisecond, acme, globex)
		ask("/globex/", 200, 500*time.Millisecond)
	})
}

// Whoever starts a read may hang up. The others still get its result.
func TestReadOutlivesItsRequest(t *testing.T) {
	st, clock := openStore(t), newClock()
	h := NewRouter(config.Config{PublicURL: origin}, st, nil, RouterOptions{Now: clock.Now}).(*router)
	addForge(t, st, forge.Conn{Slug: "acme"})
	read := h.read
	h.read = func(ctx context.Context) ([]forge.Conn, error) {
		if by, ok := ctx.Deadline(); !ok || time.Until(by) > 5*time.Second {
			t.Errorf("the read may take until %v, want a limit of 5 seconds", by)
		}
		return read(ctx)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, "GET", "/acme/api/config", nil))
	if res := get(h, "/acme/api/config"); res.Code != 200 {
		t.Errorf("after a request that was cancelled: %d, want 200", res.Code)
	}
}
