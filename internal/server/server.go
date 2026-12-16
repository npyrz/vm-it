// Package server is the HTTP side of vmit: the web UI, its API, and the public
// pages behind share links.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/npyrz/vm-it/internal/audit"
	"github.com/npyrz/vm-it/internal/auth"
	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/files"
	"github.com/npyrz/vm-it/internal/guard"
	"github.com/npyrz/vm-it/internal/power"
	"github.com/npyrz/vm-it/internal/term"
	"github.com/npyrz/vm-it/internal/vitals"
)

// API is bumped when a change would confuse an older desktop app.
const API = 1

type Server struct {
	Version string
	Cfg     *config.Store
	Auth    *auth.Store
	Log     *audit.Log
	Files   *files.Manager
	Term    *term.Manager
	Vitals  *vitals.Sampler
	Assets  fs.FS

	// Run carries out power actions. DryRun reports them without doing them.
	Run    power.Runner
	DryRun bool

	// SSHFingerprint is empty when the built-in SSH server isn't available.
	SSHFingerprint string
	// Listening lists the addresses in use, for the settings page.
	Listening func() []netip.AddrPort
	// Changed is called after settings change.
	Changed func()

	throttle *auth.Throttle
	runs     chan struct{} // one for each command an agent is running
}

type ctxKey struct{}

func (s *Server) Handler() http.Handler {
	if s.throttle == nil {
		s.throttle = auth.NewThrottle()
	}
	s.runs = make(chan struct{}, maxRuns)
	open := http.NewServeMux()
	open.HandleFunc("GET /api/hello", s.hello)
	open.HandleFunc("POST /api/setup", s.setup)
	open.HandleFunc("POST /api/login", s.login)
	open.HandleFunc("POST /api/pair", s.pair)
	open.HandleFunc("GET /s/{key}", s.sharePage)
	open.HandleFunc("GET /s/{key}/get", s.shareGet)
	mcp := s.mcp()
	for _, method := range []string{"GET", "POST", "DELETE"} {
		open.Handle(method+" /mcp", mcp)
	}
	// Agents look here for another way to sign in. There is none, and answering
	// with the web page makes some of them forget the key they have.
	open.HandleFunc("GET /.well-known/", http.NotFound)
	open.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { ServeUI(w, r, s.Assets) })

	in := http.NewServeMux() // everything here needs a signed-in user
	in.HandleFunc("POST /api/logout", s.logout)
	in.HandleFunc("GET /api/me", s.me)
	in.HandleFunc("GET /api/vitals", s.vitals)
	in.HandleFunc("GET /api/processes", s.processes)
	in.HandleFunc("POST /api/processes/end", s.endProcess)
	in.HandleFunc("POST /api/power", s.power)
	in.HandleFunc("POST /api/wake", s.wake)

	in.HandleFunc("GET /api/places", s.places)
	in.HandleFunc("GET /api/files", s.list)
	in.HandleFunc("GET /api/files/content", s.read)
	in.HandleFunc("PUT /api/files/content", s.save)
	in.HandleFunc("GET /api/files/zip", s.zip)
	in.HandleFunc("POST /api/files/do", s.fileAction)
	in.HandleFunc("GET /api/bin", s.bin)
	in.HandleFunc("POST /api/bin/restore", s.restore)
	in.HandleFunc("POST /api/bin/purge", s.purge)
	in.HandleFunc("GET /api/shares", s.shares)
	in.HandleFunc("POST /api/shares", s.share)
	in.HandleFunc("DELETE /api/shares/{id}", s.unshare)

	in.HandleFunc("GET /api/shells", s.shells)
	in.HandleFunc("DELETE /api/shells/{id}", s.closeShell)
	in.HandleFunc("GET /api/shell", s.shell)

	in.HandleFunc("PATCH /api/settings", s.settings)
	in.HandleFunc("POST /api/password", s.password)
	in.HandleFunc("GET /api/tokens", s.tokens)
	in.HandleFunc("DELETE /api/tokens/{id}", s.revoke)
	in.HandleFunc("GET /api/ssh/keys", s.sshKeys)
	in.HandleFunc("POST /api/ssh/keys", s.addSSHKey)
	in.HandleFunc("DELETE /api/ssh/keys/{id}", s.removeSSHKey)
	in.HandleFunc("GET /api/agents", s.agents)
	in.HandleFunc("POST /api/agents", s.addAgent)
	in.HandleFunc("DELETE /api/agents/{id}", s.removeAgent)
	in.HandleFunc("GET /api/log", s.log)

	root := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		SecurityHeaders(w.Header())
		if _, pattern := open.Handler(r); pattern != "" && (pattern != "GET /" || !strings.HasPrefix(r.URL.Path, "/api/")) {
			open.ServeHTTP(w, r)
			return
		}
		// Anything else is either a private API or a mistake. Sign-in comes
		// first, so a stranger can't tell which.
		tok, found := s.Auth.Check(s.secret(r))
		if !found {
			fail(w, http.StatusUnauthorized, errors.New("sign in first"))
			return
		}
		if _, pattern := in.Handler(r); pattern == "" {
			fail(w, http.StatusNotFound, errors.New("there's no such API"))
			return
		}
		in.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, tok)))
	})
	// Refuses changes sent by other websites, going by what the browser itself
	// says about where a request came from.
	return http.NewCrossOriginProtection().Handler(root)
}

// SecurityHeaders are sent with everything.
func SecurityHeaders(h http.Header) {
	h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; "+
		"media-src 'self' blob:; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer") // share links are secrets
	h.Set("X-Frame-Options", "DENY")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")
}

// cookie includes the port because browsers share cookies between ports, and
// two machines can sit behind one name.
func (s *Server) cookie() string { return "vmit_" + strconv.Itoa(s.Cfg.Get().Port) }

func (s *Server) secret(r *http.Request) string {
	if b, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); found {
		return b
	}
	if c, err := r.Cookie(s.cookie()); err == nil {
		return c.Value
	}
	return ""
}

func from(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func (s *Server) note(r *http.Request, what, note string) {
	s.Log.Add(audit.Event{What: what, Note: note, From: from(r)})
}

func (s *Server) noteBad(r *http.Request, what, note string) {
	s.Log.Add(audit.Event{What: what, Note: note, From: from(r), Bad: true})
}

var ok = map[string]bool{"ok": true}

func send(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("reply cut short", "error", err)
	}
}

func fail(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func failed(w http.ResponseWriter, err error) {
	code, msg := explain(err)
	fail(w, code, msg)
}

// explain picks the status and wording for an error from the packages below.
func explain(err error) (code int, msg error) {
	is := func(list ...error) bool {
		for _, e := range list {
			if errors.Is(err, e) {
				return true
			}
		}
		return false
	}
	var big *http.MaxBytesError
	code, msg = http.StatusInternalServerError, err
	switch {
	case is(guard.ErrPath, guard.ErrPower, guard.ErrProcess, files.ErrOutside, files.ErrRoot, files.ErrOwn):
		code = http.StatusForbidden
	case is(files.ErrExists, files.ErrChanged, auth.ErrAlreadySetUp, auth.ErrNotSetUp):
		code = http.StatusConflict
	case is(files.ErrRelative, files.ErrName, files.ErrIntoSelf, auth.ErrWeakPassword, auth.ErrLongPassword, power.ErrAction):
		code = http.StatusBadRequest
	case is(files.ErrNoShare, files.ErrNotInBin, term.ErrGone):
		code = http.StatusNotFound
	case is(term.ErrTooMany):
		code = http.StatusTooManyRequests
	case is(fs.ErrNotExist):
		code, msg = http.StatusNotFound, errors.New("that isn't there any more")
	case is(fs.ErrPermission):
		code, msg = http.StatusForbidden, errors.New("the account running vmit isn't allowed to do that")
	case is(fs.ErrExist):
		code, msg = http.StatusConflict, files.ErrExists
	case errors.As(err, &big):
		code, msg = http.StatusRequestEntityTooLarge, errors.New("that's too big")
	}
	return code, msg
}

func take(w http.ResponseWriter, r *http.Request, v any) bool {
	if ct, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";"); ct != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, errors.New("send JSON"))
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("that request doesn't make sense: %w", err))
		return false
	}
	return true
}

// ---- signing in ----

func (s *Server) hello(w http.ResponseWriter, r *http.Request) {
	_, in := s.Auth.Check(s.secret(r))
	out := map[string]any{
		"vmit": API, "name": s.Cfg.Get().DisplayName(), "needsSetup": s.Auth.NeedsSetup(),
		"signedIn": in, "time": time.Now().Format(time.RFC3339),
	}
	if in {
		out["version"] = s.Version
		out["macs"] = macs() // keeps the desktop app's copy fresh, for waking it later
	}
	send(w, out)
}

// guess runs a check that could be brute-forced, behind the throttle.
func (s *Server) guess(w http.ResponseWriter, r *http.Request, check func() error) bool {
	addr := from(r)
	if wait := s.throttle.Wait(addr); wait > 0 {
		secs := int(wait.Seconds()) + 1
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		fail(w, http.StatusTooManyRequests, fmt.Errorf("too many tries; wait %d seconds", secs))
		return false
	}
	err := check()
	if errors.Is(err, auth.ErrWrongPassword) || errors.Is(err, auth.ErrWrongCode) {
		s.throttle.Miss(addr)
		s.noteBad(r, "sign-in refused", "")
		fail(w, http.StatusForbidden, err)
		return false
	}
	if err != nil {
		failed(w, err)
		return false
	}
	s.throttle.Hit(addr)
	return true
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request) {
	secret, tok, err := s.Auth.Issue(auth.KindSession, browser(r.UserAgent()))
	if err != nil {
		failed(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: s.cookie(), Value: secret, Path: "/", Expires: tok.Expires,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil,
	})
	send(w, ok)
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code, Password string }
	if !take(w, r, &in) || !s.guess(w, r, func() error { return s.Auth.Setup(in.Code, in.Password) }) {
		return
	}
	s.note(r, "set up this machine", "")
	s.startSession(w, r)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password string }
	if !take(w, r, &in) || !s.guess(w, r, func() error { return s.Auth.CheckPassword(in.Password) }) {
		return
	}
	s.note(r, "signed in", browser(r.UserAgent()))
	s.startSession(w, r)
}

// pair gives the desktop app its own token, which can be revoked on its own.
func (s *Server) pair(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password, Label string }
	if !take(w, r, &in) || !s.guess(w, r, func() error { return s.Auth.CheckPassword(in.Password) }) {
		return
	}
	secret, tok, err := s.Auth.Issue(auth.KindApp, in.Label)
	if err != nil {
		failed(w, err)
		return
	}
	s.note(r, "connected an app", tok.Label)
	send(w, map[string]any{"token": secret, "name": s.Cfg.Get().DisplayName(), "macs": macs()})
}

// logout drops the credential that was used: a browser's session, or the
// desktop app's own token when a machine is removed there.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if t, found := r.Context().Value(ctxKey{}).(auth.Token); found {
		if err := s.Auth.Revoke(t.ID); err != nil {
			failed(w, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: s.cookie(), Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	send(w, ok)
}

// browser boils a user agent down to something a person can recognise.
func browser(ua string) string {
	first := func(list [][2]string) string {
		for _, x := range list {
			if strings.Contains(ua, x[0]) {
				return x[1]
			}
		}
		return ""
	}
	app := first([][2]string{{"Edg/", "Edge"}, {"OPR/", "Opera"}, {"Firefox/", "Firefox"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"}})
	if app == "" {
		app = "Browser"
	}
	if on := first([][2]string{{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"}, {"Windows", "Windows"}, {"Mac OS", "Mac"}, {"Linux", "Linux"}}); on != "" {
		return app + " on " + on
	}
	return app
}

// ---- the web UI ----

const notBuilt = `<!doctype html><meta charset="utf-8"><title>vmit</title><body style="font:16px system-ui;margin:3rem">` +
	`<p>vmit is running, but this build has no web UI in it.<p>Run <code>npm ci && npm run build</code> in <code>web/</code>, then build vmit again.`

// ServeUI sends a file from the built UI, or the UI itself for anything else.
func ServeUI(w http.ResponseWriter, r *http.Request, assets fs.FS) {
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name != "" && name != "index.html" && fs.ValidPath(name) {
		if info, err := fs.Stat(assets, name); err == nil && !info.IsDir() {
			if strings.HasPrefix(name, "assets/") { // file names change with their contents
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFileFS(w, r, assets, name)
			return
		}
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
	}
	page, err := fs.ReadFile(assets, "index.html")
	if err != nil {
		page = []byte(notBuilt)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(page)
}
