package httpapi

import (
	"bytes"
	"context"
	"html"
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
	// rereadTimeout is how long reading it may take, and rereadWait how long
	// requests wait for that when there's an older list to go on with.
	rereadTimeout = 5 * time.Second
	rereadWait    = time.Second
)

type RouterOptions struct {
	// Identity returns the client that asks a forge who a token belongs to.
	// nil: forge.Conn.Identity.
	Identity func(forge.Conn) forge.IdentityProvider
	// Now tells the time. nil: time.Now.
	Now func() time.Time
	// Command is how whoever runs this server starts its commands, for the
	// admin page, which says how to get in. Empty: pullabel-annotate.
	Command string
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

	read    func(context.Context) ([]forge.Conn, error) // st.Forges
	forges  atomic.Pointer[forgeList]
	changes atomic.Int64 // how often the admin page changed them, on this server

	mu sync.Mutex
	// rereading is there while the forges are being read, and closes when
	// requests should go on with the list there is.
	rereading <-chan struct{}
}

// forgeList is the forges as they were read, and a handler for each. It's
// replaced, never changed, so a request can go on with the one it has.
type forgeList struct {
	at       time.Time    // when reading them began
	changes  int64        // router.changes at that time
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
// list of forges, the admin page and its API, the page sign-ins come back to, and
// the health checks.
func NewRouter(cfg config.Config, st *store.Store, ui fs.FS, opts RouterOptions) http.Handler {
	if opts.Identity == nil {
		opts.Identity = forge.Conn.Identity
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	rt := &router{cfg: cfg, st: st, ui: ui, opts: opts, rootPage: page(ui, "", ""), read: st.Forges}
	rt.forges.Store(&forgeList{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /readyz", rt.readyz)
	mux.HandleFunc("GET /{$}", rt.withForges(rt.choose))
	mux.Handle("GET /callback", rt.rootPage)
	mux.HandleFunc("GET /api/forges", rt.withForges(rt.listForges))
	adminPage := page(ui, "", opts.Command)
	mux.Handle("GET /admin", adminPage)
	mux.Handle("GET /admin/", adminPage)
	admin := newAdminAPI(cfg, st, opts.Now, func() { rt.changes.Add(1) }).handler(cfg)
	mux.Handle("/api/admin", admin)
	mux.Handle("/api/admin/", admin)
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
// which /?choose always gives. Without a forge, it's the page to add one.
func (rt *router) choose(w http.ResponseWriter, r *http.Request, l *forgeList) {
	switch {
	case len(l.conns) == 0:
		http.Redirect(w, r, "/admin", http.StatusFound)
	case len(l.conns) == 1 && !r.URL.Query().Has("choose"):
		http.Redirect(w, r, "/"+l.conns[0].Slug+"/", http.StatusFound)
	default:
		rt.rootPage.ServeHTTP(w, r)
	}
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
// forge comes first, should there be a folder of that name among the files. The
// slug is looked up as it's written in the address, so an encoded slash doesn't
// end it.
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
			if strings.HasPrefix(name, "assets/") {
				// The build puts a hash of what's in these files in their names.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFileFS(w, r, rt.ui, name)
			return
		}
	}
	if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html") {
		// Someone following a link: the web app says there's no such page.
		rt.rootPage.ServeHTTP(missing{w}, r)
		return
	}
	http.NotFound(w, r)
}

// missing answers 404 with what would be a page.
type missing struct{ http.ResponseWriter }

func (m missing) WriteHeader(int) { m.ResponseWriter.WriteHeader(http.StatusNotFound) }

// withForges calls fn with the forges. If they've never been read, because the
// database doesn't answer, nobody knows which there are: 503.
func (rt *router) withForges(fn func(http.ResponseWriter, *http.Request, *forgeList)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		l := rt.current()
		if l.handlers == nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		fn(w, r, l)
	}
}

// current returns the forges, read at most rereadAfter ago and after every
// change made on this server. The first request to find them older has them read
// again, and the others wait with it.
func (rt *router) current() *forgeList {
	fresh := func(l *forgeList) bool {
		return l.changes == rt.changes.Load() && rt.opts.Now().Sub(l.at) < rereadAfter
	}
	// Twice, because the first read to wait for may have begun before a change.
	for range 2 {
		if l := rt.forges.Load(); fresh(l) {
			return l
		}
		rt.mu.Lock()
		if last := rt.forges.Load(); rt.rereading == nil && !fresh(last) {
			rt.reread(last)
		}
		wait := rt.rereading
		rt.mu.Unlock()
		if wait != nil {
			<-wait
		}
	}
	return rt.forges.Load()
}

// reread starts reading the forges, for current. If that fails, the last list
// stays in use until the next try, rereadAfter later.
func (rt *router) reread(last *forgeList) {
	wait := rereadTimeout
	if last.handlers != nil {
		wait = rereadWait
	}
	waiting, goOn := context.WithTimeout(context.Background(), wait)
	rt.rereading = waiting.Done()
	next, read := &forgeList{at: rt.opts.Now(), changes: rt.changes.Load()}, rt.read
	go func() {
		defer goOn()
		ctx, cancel := context.WithTimeout(context.Background(), rereadTimeout)
		defer cancel()
		conns, err := read(ctx)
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
		rt.mu.Lock()
		rt.rereading = nil
		rt.mu.Unlock()
	}()
}

// newForge returns the handler for everything under a forge's slug.
func (rt *router) newForge(c forge.Conn) http.Handler {
	base := "/" + c.Slug
	return http.StripPrefix(base, newServer(rt.cfg, c, rt.st.Forge(c.ID), rt.opts.Identity(c), page(rt.ui, base, ""), rt.opts.Now))
}

// emptyBase is where web/index.html says which address the web app is at:
// none, until the server fills it in.
const emptyBase = `name="pullabel-base" content=""`

// plainCommand is where it says how to start Pullabel's commands.
const plainCommand = `name="pullabel-command" content="pullabel-annotate"`

// page serves the web app at base, "/acme" or "", for every address there: the
// app shows what belongs at each. An address with an extension is a file that
// isn't there. Browsers ask for the page each time: after an upgrade it names
// other files. command is how to start Pullabel's commands, if the page is to
// say so.
func page(ui fs.FS, base, command string) http.Handler {
	if ui == nil {
		return http.NotFoundHandler()
	}
	index, err := fs.ReadFile(ui, "index.html")
	if err != nil || !bytes.Contains(index, []byte(emptyBase)) {
		slog.Error("the web app's index.html has no place for the base path, so it won't work", "err", err)
	}
	index = bytes.Replace(index, []byte(emptyBase), []byte(`name="pullabel-base" content="`+base+`"`), 1)
	if command != "" {
		index = bytes.Replace(index, []byte(plainCommand), []byte(`name="pullabel-command" content="`+html.EscapeString(command)+`"`), 1)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path.Ext(r.URL.Path) != "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(index))
	})
}
