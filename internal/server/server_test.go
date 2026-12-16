package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"github.com/npyrz/vm-it/internal/audit"
	"github.com/npyrz/vm-it/internal/auth"
	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/files"
	"github.com/npyrz/vm-it/internal/term"
	"github.com/npyrz/vm-it/internal/vitals"
)

const pass = "correct horse battery"

type rig struct {
	*testing.T
	s    *Server
	web  *httptest.Server
	c    *http.Client
	root string
	ran  []string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "vmit-data")
	cfg, err := config.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Update(func(c *config.Config) { c.Name = "testbox" })
	a, err := auth.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	g := &rig{T: t, root: root}
	g.s = &Server{Version: "test", Cfg: cfg, Auth: a, Log: audit.Open(dir), Files: files.New(cfg, dir), Term: term.NewManager(),
		Vitals: vitals.Start(ctx), Assets: fstest.MapFS{"index.html": {Data: []byte("<p>ui")}, "assets/a.js": {Data: []byte("1")}},
		// Nothing in this suite may ever reach a real power command.
		Run: func(name string, args ...string) error {
			g.ran = append(g.ran, name+" "+strings.Join(args, " "))
			return nil
		},
	}
	g.web = httptest.NewServer(g.s.Handler())
	jar, _ := cookiejar.New(nil)
	g.c = &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	t.Cleanup(func() { g.s.Term.CloseAll(); g.web.Close(); cancel(); time.Sleep(100 * time.Millisecond) })
	return g
}

func (g *rig) req(c *http.Client, method, path string, body any, head ...string) (int, string, http.Header) {
	g.Helper()
	var r io.Reader
	if s, isText := body.(string); isText {
		r = strings.NewReader(s)
	} else if body != nil {
		raw, _ := json.Marshal(body)
		r = strings.NewReader(string(raw))
	}
	q, _ := http.NewRequest(method, g.web.URL+path, r)
	if body != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(head); i += 2 {
		q.Header.Set(head[i], head[i+1])
	}
	res, err := c.Do(q)
	if err != nil {
		g.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw), res.Header
}

func (g *rig) want(code int, method, path string, body any, head ...string) string {
	g.Helper()
	got, text, _ := g.req(g.c, method, path, body, head...)
	if got != code {
		g.Fatalf("%s %s: got %d %s, want %d", method, path, got, text, code)
	}
	return text
}

func (g *rig) setUp() *rig {
	g.Helper()
	g.want(200, "POST", "/api/setup", map[string]string{"code": g.s.Auth.SetupCode(), "password": pass})
	return g
}

type m = map[string]any

func TestNothingPrivateWorksWithoutSigningIn(t *testing.T) {
	g := newRig(t)
	routes := []string{
		"POST /api/logout", "GET /api/me", "GET /api/vitals", "GET /api/processes", "POST /api/processes/end", "POST /api/power",
		"POST /api/wake", "GET /api/places", "GET /api/files", "GET /api/files/content", "PUT /api/files/content", "GET /api/files/zip",
		"POST /api/files/do", "GET /api/bin", "POST /api/bin/restore", "POST /api/bin/purge", "GET /api/shares", "POST /api/shares",
		"DELETE /api/shares/x", "GET /api/shells", "DELETE /api/shells/x", "GET /api/shell", "PATCH /api/settings", "POST /api/password",
		"GET /api/tokens", "DELETE /api/tokens/x", "GET /api/ssh/keys", "POST /api/ssh/keys", "DELETE /api/ssh/keys/x", "GET /api/log",
		"GET /api/agents", "POST /api/agents", "DELETE /api/agents/x",
		"GET /api/made-up",
	}
	try := func(when string) {
		for _, r := range routes {
			method, path, _ := strings.Cut(r, " ")
			for _, head := range [][]string{nil, {"Authorization", "Bearer "}, {"Authorization", "Bearer nope"}, {"Cookie", g.s.cookie() + "="}} {
				if code, body, _ := g.req(http.DefaultClient, method, path, nil, head...); code != 401 {
					t.Errorf("%s, %s %v: got %d %s", when, r, head, code, body)
				}
			}
		}
	}
	try("before setup")
	g.want(409, "POST", "/api/login", m{"password": ""})
	g.want(403, "POST", "/api/setup", m{"code": "AAAA-AAAA-AAAA", "password": pass})
	g.setUp()
	try("after setup")
	g.want(409, "POST", "/api/setup", m{"code": "", "password": "another password"})
	g.want(200, "GET", "/api/me", nil)
	g.want(404, "GET", "/api/made-up", nil)
	if _, body, _ := g.req(http.DefaultClient, "GET", "/api/hello", nil); strings.Contains(body, "version") {
		t.Error("strangers can see the version")
	}
}

func TestOtherWebsitesCannotUseASignedInBrowser(t *testing.T) {
	g := newRig(t).setUp()
	for _, head := range [][]string{{"Sec-Fetch-Site", "cross-site"}, {"Sec-Fetch-Site", "same-site"}, {"Origin", "https://evil.example"}} {
		g.want(403, "POST", "/api/files/do", m{"do": "mkdir", "path": filepath.Join(g.root, "evil")}, head...)
		g.want(403, "PUT", "/api/files/content?path="+url.QueryEscape(filepath.Join(g.root, "evil.txt")), "x", head...)
	}
	// A form on another site can send text/plain without asking first.
	g.want(415, "POST", "/api/files/do", `{"do":"mkdir","path":"x"}`, "Content-Type", "text/plain")

	dial := func(origin string) error {
		h := http.Header{"Origin": {origin}}
		u, _ := url.Parse(g.web.URL)
		for _, c := range g.c.Jar.Cookies(u) {
			h.Add("Cookie", c.String())
		}
		c, _, err := websocket.Dial(context.Background(), g.web.URL+"/api/shell?cols=80&rows=24", &websocket.DialOptions{HTTPHeader: h})
		if err == nil {
			c.CloseNow()
		}
		return err
	}
	if dial("https://evil.example") == nil {
		t.Fatal("another website opened a shell")
	}
	if err := dial(g.web.URL); err != nil {
		t.Fatalf("our own page couldn't open a shell: %v", err)
	}
}

func TestSessionCookieAndSignOut(t *testing.T) {
	g := newRig(t).setUp()
	_, _, h := g.req(&http.Client{}, "POST", "/api/login", m{"password": pass})
	cookie := h.Get("Set-Cookie")
	if !strings.Contains(cookie, "HttpOnly") || !strings.Contains(cookie, "SameSite=Strict") {
		t.Fatalf("weak cookie: %s", cookie)
	}
	g.want(200, "POST", "/api/logout", m{})
	g.want(401, "GET", "/api/me", nil)
	g.want(200, "POST", "/api/login", m{"password": pass})
	g.want(200, "GET", "/api/me", nil)
	other := &http.Client{}
	_, body, _ := g.req(other, "POST", "/api/pair", m{"password": pass, "label": "my desk"})
	var p struct{ Token string }
	json.Unmarshal([]byte(body), &p)
	if code, _, _ := g.req(other, "GET", "/api/me", nil, "Authorization", "Bearer "+p.Token); code != 200 {
		t.Fatal("the app's token doesn't work")
	}
	g.want(403, "POST", "/api/password", m{"old": "wrong wrong wrong", "new": "brand new password"})
	g.want(200, "POST", "/api/password", m{"old": pass, "new": "brand new password"})
	g.want(200, "GET", "/api/me", nil)
	if code, _, _ := g.req(other, "GET", "/api/me", nil, "Authorization", "Bearer "+p.Token); code != 401 {
		t.Fatal("the app is still signed in after a password change")
	}
}

func TestGuessingIsSlowedDown(t *testing.T) {
	g := newRig(t).setUp()
	for i := range 5 {
		if code, body, _ := g.req(http.DefaultClient, "POST", "/api/login", m{"password": fmt.Sprint("guess number ", i)}); code != 403 {
			t.Fatalf("guess %d: %d %s", i, code, body)
		}
	}
	code, _, h := g.req(http.DefaultClient, "POST", "/api/login", m{"password": pass})
	if code != 429 || h.Get("Retry-After") == "" {
		t.Fatalf("after five misses: %d", code)
	}
	if log := g.want(200, "GET", "/api/log", nil); !strings.Contains(log, "sign-in refused") || strings.Contains(log, "guess number") {
		t.Fatal("the log should show refusals, and never the password that was tried")
	}
}

func TestFilesOverHTTP(t *testing.T) {
	g := newRig(t).setUp()
	at := func(name string) string { return url.QueryEscape(filepath.Join(g.root, name)) }
	big := strings.Repeat("0123456789", 300_000) // over the JSON limit
	g.want(200, "PUT", "/api/files/content?path="+at("big.bin"), big)
	g.want(409, "PUT", "/api/files/content?path="+at("big.bin"), "x")
	if got := g.want(200, "GET", "/api/files/content?path="+at("big.bin"), nil); got != big {
		t.Fatal("the file came back different")
	}
	if got := g.want(206, "GET", "/api/files/content?path="+at("big.bin"), nil, "Range", "bytes=5-9"); got != "56789" {
		t.Fatalf("partial read: %q", got)
	}
	// Anything that can carry a script must never open as a page on this site.
	for _, name := range []string{"page.html", "pic.svg", "x.xhtml", "y.xml", "z.htm", "noext", "doc.pdf"} {
		g.want(200, "PUT", "/api/files/content?path="+at(name), "<script>alert(1)</script>")
		_, _, h := g.req(g.c, "GET", "/api/files/content?view=1&path="+at(name), nil)
		if h.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") ||
			!strings.HasPrefix(h.Get("Content-Security-Policy"), "sandbox;") || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s could run as a page: %v", name, h)
		}
	}
	g.want(200, "PUT", "/api/files/content?path="+at("cat.png"), "png")
	if _, _, h := g.req(g.c, "GET", "/api/files/content?view=1&path="+at("cat.png"), nil); h.Get("Content-Type") != "image/png" {
		t.Error("pictures don't open")
	}
	g.want(404, "GET", "/api/files?path="+at("nowhere"), nil)
	g.want(404, "GET", "/api/files/zip?path="+at("nowhere"), nil)
	g.want(400, "POST", "/api/files/do", m{"do": "format", "path": g.root})
	g.want(400, "POST", "/api/bin/purge", m{})
}

func TestShareLinks(t *testing.T) {
	g := newRig(t).setUp()
	p := filepath.Join(g.root, "song <b>.txt")
	if runtime.GOOS == "windows" {
		p = filepath.Join(g.root, "song &amp.txt")
	}
	os.WriteFile(p, []byte("la la la"), 0o644)
	var sh struct{ ID, Key string }
	json.Unmarshal([]byte(g.want(200, "POST", "/api/shares", m{"path": p, "hours": 1, "limit": 1})), &sh)
	stranger := &http.Client{CheckRedirect: g.c.CheckRedirect}
	code, page, _ := g.req(stranger, "GET", "/s/"+sh.Key, nil)
	if code != 200 || !strings.Contains(page, "Download") || strings.Contains(page, "<b>.txt") {
		t.Fatalf("share page: %d %s", code, page)
	}
	if strings.Contains(page, g.root) {
		t.Error("the share page gives away the folder it came from")
	}
	code, body, _ := g.req(stranger, "GET", "/s/"+sh.Key+"/get", nil, "Range", "bytes=1-")
	if code != 200 || body != "la la la" {
		t.Fatalf("download: %d %q", code, body)
	}
	if code, _, _ = g.req(stranger, "GET", "/s/"+sh.Key+"/get", nil); code != 303 {
		t.Fatalf("a one-time link worked twice: %d", code)
	}
	if code, _, _ = g.req(stranger, "GET", "/s/made-up", nil); code != 404 {
		t.Fatalf("made-up link: %d", code)
	}
}

func TestGuardsHoldOverHTTP(t *testing.T) {
	g := newRig(t).setUp()
	cmd := exec.Command("sleep", "60")
	name := "sleep"
	if runtime.GOOS == "windows" {
		cmd, name = exec.Command("ping", "-n", "60", "127.0.0.1"), "PING"
	}
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	defer cmd.Process.Kill()
	var started int64
	var ps []vitals.Process
	json.Unmarshal([]byte(g.want(200, "GET", "/api/processes", nil)), &ps)
	for _, p := range ps {
		if int(p.PID) == cmd.Process.Pid {
			started = p.Started
		}
		if int(p.PID) == os.Getpid() && !p.Guarded {
			t.Error("vmit can be told to end itself")
		}
	}
	end := m{"pid": cmd.Process.Pid, "started": started}
	g.want(200, "PATCH", "/api/settings", m{"guard": m{"power": true, "processes": []string{name}, "paths": []string{}}})
	g.want(403, "POST", "/api/processes/end", end)
	g.want(403, "POST", "/api/power", m{"action": "shutdown", "name": "testbox"})
	if len(g.ran) != 0 {
		t.Fatalf("a guarded machine ran %v", g.ran)
	}
	g.want(200, "PATCH", "/api/settings", m{"guard": m{"power": false}})
	g.want(404, "POST", "/api/processes/end", m{"pid": cmd.Process.Pid, "started": started + 1})
	g.want(200, "POST", "/api/processes/end", end)
	g.want(400, "POST", "/api/power", m{"action": "shutdown", "name": ""})
	g.want(400, "POST", "/api/power", m{"action": "explode", "name": "testbox"})
	g.want(200, "POST", "/api/power", m{"action": "shutdown", "name": "testbox"})
	if len(g.ran) != 1 {
		t.Fatalf("ran %v", g.ran)
	}
	g.s.DryRun = true
	g.want(200, "POST", "/api/power", m{"action": "restart", "name": "testbox"})
	if len(g.ran) != 1 {
		t.Fatal("a dry run ran something")
	}
}

func TestLockedDownMachineCannotBeOpenedFromTheBrowser(t *testing.T) {
	g := newRig(t).setUp()
	g.s.Cfg.Update(func(c *config.Config) { c.Terminal = false; c.Files.Roots = []string{g.root} })
	g.want(403, "GET", "/api/shell", nil)
	g.want(403, "PATCH", "/api/settings", m{"ssh": true})
	g.want(403, "POST", "/api/ssh/keys", m{"key": "ssh-ed25519 AAAA", "password": pass})
	g.want(400, "PATCH", "/api/settings", m{"terminal": true})
	g.want(400, "PATCH", "/api/settings", m{"roots": []string{}})
	if c := g.s.Cfg.Get(); c.Terminal || len(c.Files.Roots) != 1 {
		t.Fatal("a browser lifted the limits")
	}
}

func TestShellOverWebSocket(t *testing.T) {
	recheck = 100 * time.Millisecond
	defer func() { recheck = 20 * time.Second }()
	g := newRig(t).setUp()
	_, body, _ := g.req(g.c, "POST", "/api/pair", m{"password": pass, "label": "t"})
	var p struct{ Token string }
	json.Unmarshal([]byte(body), &p)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	open := func(q string) (*websocket.Conn, map[string]any) {
		t.Helper()
		c, _, err := websocket.Dial(ctx, g.web.URL+"/api/shell?"+q, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + p.Token}}})
		if err != nil {
			t.Fatal(err)
		}
		c.SetReadLimit(1 << 20)
		_, raw, err := c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var hello map[string]any
		json.Unmarshal(raw, &hello)
		return c, hello
	}
	until := func(c *websocket.Conn, want string) {
		t.Helper()
		var seen strings.Builder
		for !strings.Contains(seen.String(), want) {
			_, raw, err := c.Read(ctx)
			if err != nil {
				t.Fatalf("waiting for %q: %v\n%s", want, err, seen.String())
			}
			seen.Write(raw)
		}
	}
	c, hello := open("cols=100&rows=30")
	id, _ := hello["id"].(string)
	if id == "" || hello["again"] != false {
		t.Fatalf("hello: %v", hello)
	}
	c.Write(ctx, websocket.MessageBinary, []byte("echo one-$(echo two)\r"))
	until(c, "one-two")
	c.CloseNow()

	c, hello = open("id=" + id)
	if hello["id"] != id || hello["again"] != true {
		t.Fatalf("came back to a different shell: %v", hello)
	}
	until(c, "one-two")

	for _, tok := range g.s.Auth.Tokens() {
		if tok.Kind == auth.KindApp {
			g.want(200, "DELETE", "/api/tokens/"+tok.ID, nil)
		}
	}
	for {
		if _, _, err := c.Read(ctx); err != nil {
			if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
				t.Fatalf("after sign-out: %v", err)
			}
			break
		}
	}
	if c, hello = func() (*websocket.Conn, map[string]any) {
		_, body, _ := g.req(g.c, "POST", "/api/pair", m{"password": pass, "label": "t"})
		json.Unmarshal([]byte(body), &p)
		return open("id=0000")
	}(); hello["ended"] == nil {
		t.Fatalf("a shell that's gone: %v", hello)
	}
	c.CloseNow()
}

func TestUI(t *testing.T) {
	g := newRig(t)
	for _, p := range []string{"/", "/files", "/../../etc/passwd", "/index.html"} {
		if code, body, h := g.req(g.c, "GET", p, nil); code == 200 && (body != "<p>ui" || !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'")) {
			t.Errorf("%s: %s", p, body)
		}
	}
	g.want(200, "GET", "/assets/a.js", nil)
	g.want(404, "GET", "/assets/missing.js", nil)
}
