package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/auth"
	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/manage"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// adminToken makes a link to the admin page, and returns what's after its #.
func adminToken(t *testing.T, st *store.Store) string {
	t.Helper()
	link, _, err := auth.AdminLink(context.Background(), st, origin, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	_, token, _ := strings.Cut(link, "#")
	return token
}

// openAdmin signs in to the admin page with a link, in a browser of its own.
func openAdmin(t *testing.T, ts *httptest.Server, st *store.Store) *client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, base: ts.URL, http: &http.Client{Jar: jar, Timeout: 10 * time.Second}}
	if code := c.json("POST", "/api/admin/session", map[string]string{"token": adminToken(t, st)}, nil); code != 204 {
		t.Fatalf("opening a link to the admin page: %d", code)
	}
	return c
}

// cookie returns the one cookie that a browser sends to path.
func (c *client) cookie(path string) string {
	c.t.Helper()
	u, _ := url.Parse(c.base + path)
	cookies := c.http.Jar.Cookies(u)
	if len(cookies) != 1 {
		c.t.Fatalf("cookies for %s: %v, want one", path, cookies)
	}
	return cookies[0].Value
}

// stoppedRouter's clock stands still, so a change shows at once or not at all.
func stoppedRouter(st *store.Store, idp forge.IdentityProvider) *router {
	now := time.Now()
	return NewRouter(config.Config{PublicURL: origin}, st, builtUI, RouterOptions{
		Now:      func() time.Time { return now },
		Identity: func(forge.Conn) forge.IdentityProvider { return idp },
	}).(*router)
}

// adminRoutes returns the addresses of the admin API that need a session, and a
// handler for them that asks for none.
func adminRoutes(a *adminAPI) *routeMux {
	mux := &routeMux{ServeMux: http.NewServeMux()}
	a.routes(mux, func(h http.Handler) http.Handler { return h })
	return mux
}

const aForge = `{"slug":"acme","name":"Acme","kind":"gitlab","url":"https://gitlab.acme.com","client_id":"app-1","token_login":false,"allowed_groups":["acme"],"admins":["id:7"]}`

// Every address of the admin API that needs a session, for those who have none.
// A forge's own admin is one of them.
func TestAdminNeedsAnAdmin(t *testing.T) {
	st := openStore(t)
	addForge(t, st, forge.Conn{Slug: "acme", Admins: []string{"id:500"}})
	ts := serve(t, newRouter(st, tokenIdP{"ada-token": {ID: 500, Username: "ada"}}, nil))
	ada := signIn(t, ts.URL+"/acme", "ada-token")
	cookies := map[string]string{"nobody": "", "a forge's admin": ada.cookie("/"), "someone with an unopened link": adminToken(t, st)}

	patterns := adminRoutes(&adminAPI{}).patterns
	if len(patterns) != 9 {
		t.Errorf("%d addresses, want 9", len(patterns))
	}
	for _, pattern := range patterns {
		method, path, _ := strings.Cut(pattern, " ")
		for who, cookie := range cookies {
			r := httptest.NewRequest(method, strings.Replace(path, "{slug}", "acme", 1), strings.NewReader("{}"))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", origin)
			if cookie != "" {
				r.AddCookie(&http.Cookie{Name: auth.AdminCookieName, Value: cookie})
			}
			w := httptest.NewRecorder()
			ts.Config.Handler.ServeHTTP(w, r)
			if w.Code != 401 || strings.TrimSpace(w.Body.String()) != `{"error":"unauthenticated"}` {
				t.Errorf("%s for %s: %d %s, want 401", pattern, who, w.Code, w.Body)
			}
		}
	}
}

// Running the server doesn't make someone a labeler, or show them who labeled
// what.
func TestAdminReadsNoDatasets(t *testing.T) {
	st := openStore(t)
	addForge(t, st, forge.Conn{Slug: "acme"})
	ts := serve(t, newRouter(st, tokenIdP{}, nil))
	session := openAdmin(t, ts, st).cookie("/api/admin/forges")
	for _, path := range []string{"/acme/api/me", "/acme/api/datasets"} {
		for _, name := range []string{auth.AdminCookieName, auth.CookieName} {
			if res := get(ts.Config.Handler, path, &http.Cookie{Name: name, Value: session}); res.Code != 401 {
				t.Errorf("%s with the admin's session as %s: %d %s, want 401", path, name, res.Code, res.Body)
			}
		}
	}
}

func TestAdminManagesForges(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey || a.Key == slog.LevelKey {
			return slog.Attr{}
		}
		return a
	}})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	st := openStore(t)
	h := stoppedRouter(st, tokenIdP{"uma-token": {ID: 200, Username: "uma", Groups: []string{"acme"}}})
	ts := serve(t, h)
	admin := openAdmin(t, ts, st)
	ask := func(method, path, body string, wantCode int, want string) {
		t.Helper()
		res := admin.do(method, "/api/admin"+path, json.RawMessage(body))
		if got := strings.TrimSpace(readBody(t, res)); res.StatusCode != wantCode || got != want {
			t.Errorf("%s %s: %d %s\nwant %d %s", method, path, res.StatusCode, got, wantCode, want)
		}
	}
	// What people on the forges find, without waiting for the server to look.
	served := func(slug string, want int) {
		t.Helper()
		if res := get(h, "/"+slug+"/api/config"); res.Code != want {
			t.Errorf("/%s/api/config: %d %s, want %d", slug, res.Code, res.Body, want)
		}
	}
	with := func(forgeJSON, more string) string { return strings.TrimSuffix(forgeJSON, "}") + "," + more + "}" }

	served("acme", 404)
	ask("GET", "/forges", "{}", 200, `{"forges":[]}`)

	acme := with(aForge, `"address":"https://pullabel.example.com/acme/"`)
	ask("POST", "/forges", strings.Replace(aForge, "acme.com", "acme.com/", 1), 201, acme)
	served("acme", 200)
	ask("GET", "/forges", "{}", 200, `{"forges":[`+acme+`]}`)

	uma := signIn(t, ts.URL+"/acme", "uma-token")
	if code := uma.json("POST", "/api/datasets", validInput(), nil); code != 201 {
		t.Fatalf("creating a dataset: %d", code)
	}
	ask("GET", "/forges/acme", "{}", 200, with(acme, `"datasets":1,"answers":0,"sessions":1`))

	// Only what's given changes.
	renamed := strings.Replace(acme, `"Acme"`, `"Acme 2"`, 1)
	ask("PATCH", "/forges/acme", `{"name":" Acme 2"}`, 200, renamed)
	ask("DELETE", "/forges/acme/sessions", "{}", 200, `{"sessions":1}`)
	if code := uma.json("GET", "/api/me", nil, nil); code != 401 {
		t.Errorf("after signing everyone out: %d, want 401", code)
	}
	ask("DELETE", "/forges/acme/sessions", "{}", 200, `{"sessions":0}`)

	moved := strings.ReplaceAll(strings.Replace(renamed, `"slug":"acme"`, `"slug":"acme-2"`, 1), ".com/acme/", ".com/acme-2/")
	ask("PATCH", "/forges/acme", `{"slug":"acme-2"}`, 200, moved)
	served("acme", 404)
	served("acme-2", 200)

	ask("DELETE", "/forges/acme-2", "{}", 204, "")
	served("acme-2", 404)
	ask("GET", "/forges", "{}", 200, `{"forges":[]}`)

	ask("DELETE", "/session", "{}", 204, "")
	ask("GET", "/forges", "{}", 401, `{"error":"unauthenticated"}`)

	want := `msg="admin signed in"
msg="forge added" slug=acme
msg="forge changed" slug=acme
msg="forge signed out" slug=acme sessions=1
msg="forge signed out" slug=acme sessions=0
msg="forge changed" slug=acme new_slug=acme-2
msg="forge removed" slug=acme-2 datasets=1 answers=0 sessions=0
`
	if logs.String() != want {
		t.Errorf("logged\n%s\nwant\n%s", &logs, want)
	}
}

// A read of the forges that began before a change may have missed it, however
// late it ends.
func TestChangeDuringARead(t *testing.T) {
	st := openStore(t)
	h := stoppedRouter(st, tokenIdP{})
	admin := openAdmin(t, serve(t, h), st)

	read, first := h.read, true
	began, letGo := make(chan struct{}), make(chan struct{})
	h.read = func(ctx context.Context) ([]forge.Conn, error) {
		conns, err := read(ctx)
		if first {
			first = false
			close(began)
			<-letGo
		}
		return conns, err
	}
	var wg sync.WaitGroup
	wg.Go(func() { get(h, "/acme/api/config") })
	<-began
	if code := admin.json("POST", "/api/admin/forges", json.RawMessage(aForge), nil); code != 201 {
		t.Fatalf("adding a forge: %d", code)
	}
	wg.Go(func() {
		if res := get(h, "/acme/api/config"); res.Code != 200 {
			t.Errorf("while that read goes on: %d, want 200", res.Code)
		}
	})
	time.Sleep(20 * time.Millisecond) // long enough for it to arrive
	close(letGo)
	wg.Wait()
	if res := get(h, "/acme/api/config"); res.Code != 200 {
		t.Errorf("after it: %d, want 200", res.Code)
	}
}

// The other half of TestCommandAddsWhatThePageDoes.
func TestPageAddsWhatTheCommandDoes(t *testing.T) {
	file, err := os.ReadFile("../manage/testdata/forges.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		What, Refused string
		Forge         forge.Conn
		Stored        *forge.Conn // if it isn't as it was given
	}
	if err := json.Unmarshal(file, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.What, func(t *testing.T) {
			ctx, st := context.Background(), openStore(t)
			addForge(t, st, forge.Conn{Slug: "taken"})
			admin := openAdmin(t, serve(t, newRouter(st, tokenIdP{}, nil)), st)
			var got struct {
				manage.Forge
				Error string
			}
			code := admin.json("POST", "/api/admin/forges", tc.Forge, &got)
			if tc.Refused != "" {
				if forges, err := st.Forges(ctx); code != 400 || got.Error != tc.Refused || len(forges) != 1 {
					t.Errorf("%d %q, want 400 %q; stored %+v, %v", code, got.Error, tc.Refused, forges, err)
				}
				return
			}
			want := tc.Forge
			if tc.Stored != nil {
				want = *tc.Stored
			}
			stored, err := st.ForgeBySlug(ctx, want.Slug)
			stored.ID = ""
			if code != 201 || err != nil || !reflect.DeepEqual(stored, want) {
				t.Errorf("%d %q; stored %+v, %v, want %+v", code, got.Error, stored, err, want)
			}
			if answer := (manage.Forge{Conn: want, Address: origin + "/" + want.Slug + "/"}); !reflect.DeepEqual(got.Forge, answer) {
				t.Errorf("answered %+v, want %+v", got.Forge, answer)
			}
		})
	}
}

// What's wrong with what the page sent is in words, for whoever sent it. What's
// wrong with Pullabel is in the log.
func TestAdminErrors(t *testing.T) {
	st := openStore(t)
	addForge(t, st, forge.Conn{Slug: "acme"})
	h := newRouter(st, tokenIdP{}, builtUI)
	admin := openAdmin(t, serve(t, h), st)
	const nobody, invalid = `{"error":"there's no forge \"nobody\""}`, `{"error":"invalid"}`
	for _, tc := range []struct {
		method, path, body string
		code               int
		want               string
	}{
		{"GET", "/forges/nobody", "{}", 404, nobody},
		{"PATCH", "/forges/nobody", `{"name":"x"}`, 404, nobody},
		{"DELETE", "/forges/nobody", "{}", 404, nobody},
		{"DELETE", "/forges/nobody/sessions", "{}", 404, nobody},
		{"PATCH", "/forges/acme", `{"url":"https://gitlab.com"}`, 400, invalid},
		{"PATCH", "/forges/acme", `{"name":""}`, 400, `{"error":"--name is required"}`},
		{"POST", "/forges", `{"id":"1"}`, 400, invalid},
		{"POST", "/forges", `"acme"`, 400, invalid},
		{"POST", "/test", `{"kind":"gitlab","url":"gitlab.com"}`, 400, `{"error":"--url must be the forge's http:// or https:// address, such as https://gitlab.example.com"}`},
		{"POST", "/app", `{"kind":"bitbucket"}`, 400, `{"error":"--kind must be gitlab, github, gitea or forgejo, got \"bitbucket\""}`},
		{"POST", "/app", `[]`, 400, invalid},
		{"GET", "", "{}", 404, `{"error":"not_found"}`},
		{"GET", "/", "{}", 404, `{"error":"not_found"}`},
		{"GET", "/nope", "{}", 404, `{"error":"not_found"}`},
		{"PUT", "/forges", "{}", 404, `{"error":"not_found"}`},
	} {
		res := admin.do(tc.method, "/api/admin"+tc.path, json.RawMessage(tc.body))
		if got := strings.TrimSpace(readBody(t, res)); res.StatusCode != tc.code || got != tc.want {
			t.Errorf("%s %s %s: %d %s\nwant %d %s", tc.method, tc.path, tc.body, res.StatusCode, got, tc.code, tc.want)
		}
	}

	st.Close()
	const internal = `{"error":"internal"}`
	res := admin.do("GET", "/api/admin/forges", nil)
	if got := strings.TrimSpace(readBody(t, res)); res.StatusCode != 500 || got != internal {
		t.Errorf("without the database: %d %s, want 500 internal", res.StatusCode, got)
	}
	// The database may also fail once it has found the session.
	routes := adminRoutes(newAdminAPI(config.Config{PublicURL: origin}, st, time.Now, func() {}))
	for _, pattern := range routes.patterns {
		method, path, _ := strings.Cut(pattern, " ")
		if path == "/api/admin/test" || path == "/api/admin/app" {
			continue // they ask it nothing
		}
		body := "{}"
		if pattern == "POST /api/admin/forges" {
			body = aForge
		}
		r := httptest.NewRequest(method, strings.Replace(path, "{slug}", "acme", 1), strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: auth.AdminCookieName, Value: "x"})
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		if got := strings.TrimSpace(w.Body.String()); w.Code != 500 || got != internal {
			t.Errorf("%s without the database: %d %s, want 500 internal", pattern, w.Code, got)
		}
	}
}

// Someone who opens the page at another address than PUBLIC_URL is told which
// one it is. Their link still works there.
func TestAdminFromAnotherAddress(t *testing.T) {
	st := openStore(t)
	h := newRouter(st, tokenIdP{}, nil)
	token := adminToken(t, st)
	open := func(from string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/admin/session", strings.NewReader(`{"token":"`+token+`"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", from)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := open("http://127.0.0.1:8080"); w.Code != 403 || !strings.Contains(w.Body.String(), origin) {
		t.Errorf("from another address: %d %s, want 403 with %s", w.Code, w.Body, origin)
	}
	if w := open(origin); w.Code != 204 {
		t.Errorf("from the right one after that: %d %s, want 204", w.Code, w.Body)
	}
}

// What the page needs to help someone fill in its form.
func TestAdminTestAndApp(t *testing.T) {
	gitLab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		if r.URL.Path == "/oauth/token" {
			w.Write([]byte(`{"error":"invalid_client"}`))
			return
		}
		w.Write([]byte(`{"message":"401 Unauthorized"}`))
	}))
	defer gitLab.Close()
	st := openStore(t)
	admin := openAdmin(t, serve(t, newRouter(st, tokenIdP{}, nil)), st)

	res := admin.do("POST", "/api/admin/test", map[string]string{"kind": "gitlab", "url": gitLab.URL + "/", "client_id": "app-2"})
	if got, want := readBody(t, res), `{"checks":[{"name":"forge","status":"ok","detail":"`+gitLab.URL+`/api/v4 answers"},{"name":"app","status":"fail","detail":"the forge doesn't accept client ID app-2`; res.StatusCode != 200 || !strings.HasPrefix(got, want) {
		t.Errorf("test: %d %s\nwant %s…", res.StatusCode, got, want)
	}
	res = admin.do("POST", "/api/admin/app", map[string]string{"kind": "gitea", "url": "https://gitea.acme.com"})
	if got, want := strings.TrimSpace(readBody(t, res)), `{"kind":"gitea","app":"an OAuth2 application","page":"https://gitea.acme.com/user/settings/applications","fields":[{"name":"Application name","value":"Pullabel Annotate"},{"name":"Redirect URIs","value":"https://pullabel.example.com/callback"},{"name":"Confidential client","value":"unchecked"}]}`; res.StatusCode != 200 || got != want {
		t.Errorf("app: %d %s\nwant %s", res.StatusCode, got, want)
	}
}

// The address to test can be anything this server reaches, so what's there
// stays there.
func TestAdminTestKeepsTheAnswerBack(t *testing.T) {
	const secret = "s3cret"
	inJSON := `{"message":"s3cret","error":"s3cret","error_description":"s3cret"}`
	st := openStore(t)
	admin := openAdmin(t, serve(t, newRouter(st, tokenIdP{}, nil)), st)
	for _, tc := range []struct {
		status int
		body   string
	}{{200, secret}, {200, inJSON}, {302, secret}, {401, secret}, {401, inJSON}, {500, secret}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "https://"+secret+".example.com")
			w.WriteHeader(tc.status)
			w.Write([]byte(tc.body))
		}))
		for _, kind := range []string{"gitlab", "github", "gitea", "forgejo"} {
			res := admin.do("POST", "/api/admin/test", map[string]string{"kind": kind, "url": srv.URL, "client_id": "app-1"})
			if got := readBody(t, res); res.StatusCode != 200 || !strings.Contains(got, `"status":"`) || strings.Contains(got, secret) {
				t.Errorf("%s, where the answer is %d %s: %d %s", kind, tc.status, tc.body, res.StatusCode, got)
			}
		}
		srv.Close()
	}
}
