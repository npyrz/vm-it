// Package hub is the desktop app's engine: a small web server, on this computer
// only, that shows every machine you've added in one place.
//
// The UI it serves is always its own copy. Machines only ever answer API calls,
// and both the calls and the answers are stripped down to what the UI needs, so
// a machine that has been broken into can't run anything in the app or reach
// the other machines through it.
package hub

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/npyrz/vm-it/internal/power"
	"github.com/npyrz/vm-it/internal/server"
)

const (
	keyLife = 2 * time.Minute
	// How long a machine gets before it counts as not answering.
	patience = 5 * time.Second
)

type Hub struct {
	assets fs.FS
	store  *store
	host   string // 127.0.0.1:port, the only name this answers to
	cookie string // the cookie's name
	pass   string // the cookie's value
	mux    *http.ServeMux
	wake   func(mac string) error

	mu     sync.Mutex
	keys   map[[32]byte]time.Time // unused launch keys, hashed
	routes map[string]*route
}

// route is the way to one machine.
type route struct {
	url, pin string
	rt       *http.Transport
}

// New prepares a hub that will answer on l.
func New(dir string, assets fs.FS, l net.Listener) (*Hub, error) {
	return newHub(dir, assets, l.Addr().String(), true)
}

func newHub(dir string, assets fs.FS, host string, keychain bool) (*Hub, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s, err := openStore(dir, keychain)
	if err != nil {
		return nil, err
	}
	_, port, err := net.SplitHostPort(host)
	if err != nil {
		return nil, err
	}
	h := &Hub{
		assets: assets, store: s, host: host, cookie: "vmit_desk_" + port, pass: rand.Text(), wake: power.Wake,
		keys: map[[32]byte]time.Time{}, routes: map[string]*route{}, mux: http.NewServeMux(),
	}
	h.mux.HandleFunc("GET /hub/api/hello", func(w http.ResponseWriter, _ *http.Request) { send(w, map[string]bool{"hub": true}) })
	h.mux.HandleFunc("GET /hub/api/machines", func(w http.ResponseWriter, _ *http.Request) { send(w, h.store.all()) })
	h.mux.HandleFunc("POST /hub/api/machines", h.add)
	h.mux.HandleFunc("DELETE /hub/api/machines/{id}", h.machine(h.remove))
	h.mux.HandleFunc("GET /hub/api/machines/{id}/status", h.machine(h.status))
	h.mux.HandleFunc("POST /hub/api/machines/{id}/wake", h.machine(h.wakeUp))
	h.mux.HandleFunc("/hub/", func(w http.ResponseWriter, _ *http.Request) { fail(w, http.StatusNotFound, "there's no such API") })
	h.mux.HandleFunc("/m/{id}/api/{rest...}", h.machine(h.proxy))
	h.mux.HandleFunc("/m/{id}/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		http.StripPrefix("/m/"+r.PathValue("id"), http.HandlerFunc(h.ui)).ServeHTTP(w, r)
	})
	h.mux.HandleFunc("/", h.ui)
	return h, nil
}

// LaunchURL opens the app, once. Other programs on this computer can connect to
// the hub too, so only whoever holds a fresh key gets in.
func (h *Hub) LaunchURL() string {
	key := rand.Text()
	h.mu.Lock()
	h.keys[sha256.Sum256([]byte(key))] = time.Now().Add(keyLife)
	h.mu.Unlock()
	return "http://" + h.host + "/hub/open?key=" + key
}

func (h *Hub) useKey(key string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	sum := sha256.Sum256([]byte(key))
	until, found := h.keys[sum]
	delete(h.keys, sum)
	return found && time.Now().Before(until)
}

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	server.SecurityHeaders(w.Header())
	if r.Host != h.host { // some other website's name, pointed at this computer
		fail(w, http.StatusMisdirectedRequest, "this address isn't the vmit app")
		return
	}
	c, err := r.Cookie(h.cookie)
	known := err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(h.pass)) == 1
	if r.URL.Path == "/hub/open" {
		if !known && !h.useKey(r.URL.Query().Get("key")) {
			h.stranger(w)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: h.cookie, Value: h.pass, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if !known {
		h.stranger(w)
		return
	}
	if !h.sameOrigin(r) {
		fail(w, http.StatusForbidden, "that came from another page")
		return
	}
	h.mux.ServeHTTP(w, r)
}

// sameOrigin is strict because cookies are shared between every port of this
// computer, so a page on some other local port could otherwise send requests.
func (h *Hub) sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin != "" && origin != "http://"+h.host {
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	// Browsers always name the origin for these, so its absence is suspicious.
	needs := r.Header.Get("Upgrade") != "" || (r.Method != http.MethodGet && r.Method != http.MethodHead)
	return !needs || origin != ""
}

func (h *Hub) stranger(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	io.WriteString(w, `<!doctype html><meta name="viewport" content="width=device-width"><title>vmit</title>`+
		`<body style="font:16px/1.5 system-ui;background:#1e1b29;color:#eeecf6;padding:2rem"><p>This window has expired. Close it and open the vmit app again.`)
}

func (h *Hub) ui(w http.ResponseWriter, r *http.Request) { server.ServeUI(w, r, h.assets) }

func (h *Hub) machine(f func(http.ResponseWriter, *http.Request, Machine)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, found := h.store.get(r.PathValue("id"))
		if !found {
			fail(w, http.StatusNotFound, "that machine isn't in your list any more")
			return
		}
		f(w, r, m)
	}
}

func (h *Hub) route(m Machine) *route {
	h.mu.Lock()
	defer h.mu.Unlock()
	if x := h.routes[m.ID]; x != nil && x.url == m.URL && x.pin == m.Fingerprint {
		return x
	}
	x := &route{m.URL, m.Fingerprint, transport(m.URL, m.Fingerprint)}
	h.routes[m.ID] = x
	return x
}

// ---- the list ----

func (h *Hub) add(w http.ResponseWriter, r *http.Request) {
	var in struct{ URL, Password, Fingerprint string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in) != nil {
		fail(w, http.StatusBadRequest, "that request doesn't make sense")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	found, err := find(ctx, in.URL, strings.ToLower(in.Fingerprint))
	var t *trustError
	if errors.As(err, &t) {
		send(w, map[string]string{"fingerprint": t.fingerprint})
		return
	} else if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	rt := transport(found.URL, found.Fingerprint)
	defer rt.CloseIdleConnections()
	label := "Desktop app"
	if name, err := os.Hostname(); err == nil {
		label += " on " + name
	}
	var got struct {
		Token, Name string
		MACs        []string
	}
	if err := call(ctx, rt, "POST", found.URL+"/api/pair", "", map[string]string{"password": in.Password, "label": label}, &got); err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	m := Machine{Name: got.Name, URL: found.URL, MACs: got.MACs, Fingerprint: found.Fingerprint}
	old, oldToken, err := h.store.add(m, got.Token)
	if err != nil {
		fail(w, http.StatusInternalServerError, "couldn't save it: "+err.Error())
		return
	}
	if oldToken != "" { // the same machine again: let go of its previous key
		call(ctx, transport(old.URL, old.Fingerprint), "POST", old.URL+"/api/logout", oldToken, map[string]string{}, nil)
	}
	send(w, map[string]bool{"ok": true})
}

func (h *Hub) remove(w http.ResponseWriter, r *http.Request, m Machine) {
	token := h.store.token(m.ID)
	if err := h.store.remove(m.ID); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if token != "" { // if it's off, its list of apps keeps a stale line; harmless, the key is gone
		ctx, cancel := context.WithTimeout(r.Context(), patience)
		defer cancel()
		call(ctx, h.route(m).rt, "POST", m.URL+"/api/logout", token, map[string]string{}, nil)
	}
	h.mu.Lock()
	delete(h.routes, m.ID)
	h.mu.Unlock()
	send(w, map[string]bool{"ok": true})
}

type status struct {
	State   string          `json:"state"` // on, off or signed-out
	Name    string          `json:"name"`
	Why     string          `json:"why,omitempty"`
	Reading json.RawMessage `json:"reading,omitempty"`
}

func (h *Hub) status(w http.ResponseWriter, r *http.Request, m Machine) {
	ctx, cancel := context.WithTimeout(r.Context(), patience)
	defer cancel()
	send(w, h.look(ctx, m))
}

func (h *Hub) look(ctx context.Context, m Machine) status {
	rt, token := h.route(m).rt, h.store.token(m.ID)
	var hi hello
	if err := call(ctx, rt, "GET", m.URL+"/api/hello", token, nil, &hi); err != nil {
		var changed *trustError
		if errors.As(err, &changed) {
			return status{State: "off", Name: m.Name, Why: err.Error()}
		}
		return status{State: "off", Name: m.Name}
	}
	if !hi.SignedIn {
		return status{State: "signed-out", Name: m.Name}
	}
	if hi.Name != "" && (hi.Name != m.Name || (len(hi.MACs) > 0 && !slices.Equal(hi.MACs, m.MACs))) {
		h.store.refresh(m.ID, hi.Name, hi.MACs)
		m.Name = hi.Name
	}
	out := status{State: "on", Name: m.Name}
	call(ctx, rt, "GET", m.URL+"/api/vitals", token, nil, &out.Reading)
	return out
}

// wakeUp calls from this computer, and from every other machine that's on:
// the sleeping one only hears callers on its own network.
func (h *Hub) wakeUp(w http.ResponseWriter, r *http.Request, m Machine) {
	if len(m.MACs) == 0 {
		fail(w, http.StatusBadRequest, "its network address isn't known, so it can't be called")
		return
	}
	for _, mac := range m.MACs {
		h.wake(mac)
	}
	ctx, cancel := context.WithTimeout(r.Context(), patience)
	defer cancel()
	via := []string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, o := range h.store.all() {
		if o.ID == m.ID {
			continue
		}
		wg.Go(func() {
			sent := false
			for _, mac := range m.MACs {
				sent = call(ctx, h.route(o).rt, "POST", o.URL+"/api/wake", h.store.token(o.ID), map[string]string{"mac": mac}, nil) == nil || sent
			}
			if sent {
				mu.Lock()
				via = append(via, o.Name)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	slices.Sort(via)
	send(w, map[string]any{"via": via})
}

// ---- passing requests on ----

// What may cross between the app and a machine. Anything else is dropped:
// cookies, redirects, and headers that change how a browser treats the app.
var (
	goingOut   = []string{"Accept", "Content-Type", "Content-Length", "If-Modified-Since", "If-Range", "Range", "Sec-Websocket-Key", "Sec-Websocket-Version", "Connection", "Upgrade"}
	comingBack = []string{"Accept-Ranges", "Content-Disposition", "Content-Length", "Content-Range", "Content-Type", "Last-Modified", "Retry-After", "X-Modified", "Sec-Websocket-Accept", "Connection", "Upgrade"}
	// Signing in and out is the hub's business.
	hubOnly = []string{"login", "logout", "pair", "setup"}
)

func keep(h http.Header, allowed []string) {
	for k := range h {
		if !slices.Contains(allowed, k) {
			delete(h, k)
		}
	}
}

func (h *Hub) proxy(w http.ResponseWriter, r *http.Request, m Machine) {
	rest := r.PathValue("rest")
	if slices.Contains(hubOnly, rest) {
		fail(w, http.StatusNotFound, "the app does that by itself")
		return
	}
	to, err := url.Parse(m.URL)
	if err != nil {
		fail(w, http.StatusInternalServerError, "its saved address is broken; remove it and add it again")
		return
	}
	token := h.store.token(m.ID)
	// The machine decides what a file's type is, so never let a page from one
	// run as if it were part of the app.
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'")
	p := &httputil.ReverseProxy{
		Transport:     h.route(m).rt,
		FlushInterval: -1,
		Rewrite: func(p *httputil.ProxyRequest) {
			keep(p.Out.Header, goingOut)
			p.Out.Header.Set("User-Agent", "vmit-desk")
			p.Out.Header.Set("Authorization", "Bearer "+token)
			p.Out.URL = &url.URL{Scheme: to.Scheme, Host: to.Host, Path: "/api/" + rest, RawQuery: p.In.URL.RawQuery}
			p.Out.Host = to.Host
		},
		ModifyResponse: func(res *http.Response) error {
			if res.StatusCode >= 300 && res.StatusCode < 400 && res.StatusCode != http.StatusNotModified {
				return errors.New("the machine tried to send the app somewhere else")
			}
			keep(res.Header, comingBack)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			fail(w, http.StatusBadGateway, explain(err).Error())
		},
	}
	p.ServeHTTP(w, r)
}

// ---- small things ----

func send(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func newID() string {
	b := make([]byte, 5)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Run serves the app until show returns (its window was closed) or ctx ends.
func Run(ctx context.Context, dir string, assets fs.FS, show func(ctx context.Context, url string) error) error {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	h, err := New(dir, assets, l)
	if err != nil {
		l.Close()
		return err
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	defer srv.Close()
	served := make(chan error, 1)
	go func() { served <- srv.Serve(l) }()
	shown := make(chan error, 1)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { shown <- show(ctx, h.LaunchURL()) }()
	select {
	case err = <-served:
		return fmt.Errorf("the app stopped: %w", err)
	case err = <-shown:
		return err
	case <-ctx.Done():
		return nil
	}
}
