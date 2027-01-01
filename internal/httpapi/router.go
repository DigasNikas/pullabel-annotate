package httpapi

import (
	"bytes"
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/httpx"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

const (
	// rereadAfter is how old the list of forges may get, so how long a change
	// to one takes to reach a running server.
	rereadAfter = 10 * time.Second
	// rereadTimeout is how long reading it may take.
	rereadTimeout = 5 * time.Second
)

type RouterOptions struct {
	// Identity returns the client that asks a forge who a token belongs to.
	// nil: forge.Conn.Identity.
	Identity func(forge.Conn) forge.IdentityProvider
	// Now tells the time. nil: time.Now.
	Now func() time.Time
}

// router sends each request to the forge its path starts with, and answers
// those at the root itself.
type router struct {
	http.Handler
	cfg      config.Config
	st       *store.Store
	ui       fs.FS // nil: not built
	opts     RouterOptions
	rootPage http.Handler // the web app, for no forge in particular

	read   func(context.Context) ([]forge.Conn, error) // st.Forges
	forges atomic.Pointer[forgeList]
	// rereading is held by the one request that reads the forges again.
	rereading sync.Mutex
}

// forgeList is the forges as they were read, and a handler for each. It's
// replaced, never changed, so a request can go on with the one it has.
type forgeList struct {
	at       time.Time    // when reading them began
	conns    []forge.Conn // by name
	handlers map[string]forgeHandler
}

// forgeHandler serves a forge as conn describes it.
type forgeHandler struct {
	conn forge.Conn
	http.Handler
}

// NewRouter returns the HTTP handler for the whole server. Each forge in st
// has its address under its slug, /acme/…, and shares nothing with the others.
// At the root are the files of the web app, ui (nil if it isn't built), the
// list of forges, the page sign-ins come back to, and the health checks.
func NewRouter(cfg config.Config, st *store.Store, ui fs.FS, opts RouterOptions) http.Handler {
	if opts.Identity == nil {
		opts.Identity = forge.Conn.Identity
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	rt := &router{cfg: cfg, st: st, ui: ui, opts: opts, rootPage: page(ui, ""), read: st.Forges}
	rt.forges.Store(&forgeList{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /readyz", rt.readyz)
	mux.HandleFunc("GET /{$}", rt.withForges(rt.choose))
	mux.Handle("GET /callback", rt.rootPage)
	mux.HandleFunc("GET /api/forges", rt.withForges(rt.listForges))
	mux.HandleFunc("/", rt.withForges(rt.forgeOrFile))
	rt.Handler = securityHeaders(forge.Conn{}, cleanPathsOnly(mux))
	return rt
}

// cleanPathsOnly answers 404 to a path with an empty, "." or ".." part.
// ServeMux would redirect to the path without them, which may be another
// forge's, or another site.
func cleanPathsOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.EscapedPath()
		if clean := path.Clean("/" + p); p != clean && (clean == "/" || p != clean+"/") {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (rt *router) readyz(w http.ResponseWriter, r *http.Request) {
	if err := rt.st.Ping(r.Context()); err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Write([]byte("ok"))
}

// choose is the front page: the one forge there is, or the page to choose one,
// which /?choose always gives.
func (rt *router) choose(w http.ResponseWriter, r *http.Request, l *forgeList) {
	if len(l.conns) == 1 && !r.URL.Query().Has("choose") {
		http.Redirect(w, r, "/"+l.conns[0].Slug+"/", http.StatusFound)
		return
	}
	rt.rootPage.ServeHTTP(w, r)
}

// listForges says which forges there are, to anyone: what the page to choose
// one shows, and no more.
func (rt *router) listForges(w http.ResponseWriter, _ *http.Request, l *forgeList) {
	type item struct {
		Slug string `json:"slug"`
		Name string `json:"name"`
		Kind string `json:"kind"`
		Host string `json:"host"`
	}
	out := make([]item, 0, len(l.conns))
	for _, c := range l.conns {
		it := item{Slug: c.Slug, Name: c.Name, Kind: c.Kind}
		if u, err := url.Parse(c.URL); err == nil {
			it.Host = u.Host
		}
		out = append(out, it)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// forgeOrFile serves /<slug>/… from that forge, and the web app's files. The
// forge comes first: there's a folder called home among the files, and a forge
// may be called that too. The slug is looked up as it's written in the
// address, so an encoded slash doesn't end it.
func (rt *router) forgeOrFile(w http.ResponseWriter, r *http.Request, l *forgeList) {
	slug, _, slash := strings.Cut(r.URL.EscapedPath()[1:], "/")
	if h, ok := l.handlers[slug]; ok {
		if !slash {
			http.Redirect(w, r, "/"+slug+"/", http.StatusFound)
			return
		}
		h.ServeHTTP(w, r)
		return
	}
	if rt.ui != nil {
		name := r.URL.Path[1:]
		if info, err := fs.Stat(rt.ui, name); err == nil && !info.IsDir() {
			http.ServeFileFS(w, r, rt.ui, name)
			return
		}
	}
	http.NotFound(w, r)
}

// withForges calls fn with the forges. If they've never been read, because the
// database doesn't answer, nobody knows which there are: 503.
func (rt *router) withForges(fn func(http.ResponseWriter, *http.Request, *forgeList)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		l := rt.current(r.Context())
		if l.handlers == nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		fn(w, r, l)
	}
}

// current returns the forges, read at most rereadAfter ago. The first request
// to find them older reads them again, and the others wait for it. If that
// fails, the last list stays in use until the next try, rereadAfter later.
func (rt *router) current(ctx context.Context) *forgeList {
	fresh := func(l *forgeList) bool { return rt.opts.Now().Sub(l.at) < rereadAfter }
	if l := rt.forges.Load(); fresh(l) {
		return l
	}
	rt.rereading.Lock()
	defer rt.rereading.Unlock()
	last := rt.forges.Load()
	if fresh(last) {
		return last // another request read them while this one waited
	}
	next := &forgeList{at: rt.opts.Now()}
	// The result is for every request, so it doesn't end with this one.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rereadTimeout)
	defer cancel()
	conns, err := rt.read(ctx)
	if err != nil {
		slog.Error("reading the forges failed; the last list stays in use", "err", err)
		next.conns, next.handlers = last.conns, last.handlers
	} else {
		next.conns, next.handlers = conns, make(map[string]forgeHandler, len(conns))
		for _, c := range conns {
			h, ok := last.handlers[c.Slug]
			if !ok || !reflect.DeepEqual(h.conn, c) {
				h = forgeHandler{c, rt.newForge(c)}
			}
			next.handlers[c.Slug] = h
		}
	}
	rt.forges.Store(next)
	return next
}

// newForge returns the handler for everything under a forge's slug.
func (rt *router) newForge(c forge.Conn) http.Handler {
	base := "/" + c.Slug
	return http.StripPrefix(base, newServer(rt.cfg, c, rt.st.Forge(c.ID), rt.opts.Identity(c), page(rt.ui, base), rt.opts.Now))
}

// emptyBase is where web/index.html says which address the web app is at:
// none, until the server fills it in.
const emptyBase = `name="pullabel-base" content=""`

// page serves the web app at base, "/acme" or "", for every address there: the
// app shows what belongs at each. An address with an extension is a file that
// isn't there.
func page(ui fs.FS, base string) http.Handler {
	if ui == nil {
		return http.NotFoundHandler()
	}
	html, err := fs.ReadFile(ui, "index.html")
	if err != nil || !bytes.Contains(html, []byte(emptyBase)) {
		slog.Error("the web app's index.html has no place for the base path, so it won't work", "err", err)
	}
	html = bytes.Replace(html, []byte(emptyBase), []byte(`name="pullabel-base" content="`+base+`"`), 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path.Ext(r.URL.Path) != "" {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(html))
	})
}
