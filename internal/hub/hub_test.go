package hub

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"github.com/npyrz/vm-it/internal/audit"
	"github.com/npyrz/vm-it/internal/auth"
	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/files"
	"github.com/npyrz/vm-it/internal/netx"
	"github.com/npyrz/vm-it/internal/server"
	"github.com/npyrz/vm-it/internal/term"
	"github.com/npyrz/vm-it/internal/vitals"
)

const pass = "correct horse battery"

type m = map[string]any

// spare is a real vmit, the way it runs on somebody's old laptop.
type spare struct {
	*httptest.Server
	s    *server.Server
	root string
}

func newSpare(t *testing.T, name string, ready bool) *spare {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Open(filepath.Join(root, "data"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Update(func(c *config.Config) { c.Name = name })
	a, err := auth.Open(filepath.Join(root, "data"))
	if err != nil {
		t.Fatal(err)
	}
	if ready {
		if err := a.Setup(a.SetupCode(), pass); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &server.Server{Version: "test", Cfg: cfg, Auth: a, Log: audit.Open(root), Files: files.New(cfg, filepath.Join(root, "data")),
		Term: term.NewManager(), Vitals: vitals.Start(ctx), Assets: fstest.MapFS{"index.html": {Data: []byte("the machine's own ui")}},
		Run: func(string, ...string) error { return nil }}
	web := httptest.NewServer(s.Handler())
	t.Cleanup(func() { s.Term.CloseAll(); web.Close(); cancel(); time.Sleep(100 * time.Millisecond) })
	return &spare{web, s, root}
}

type desk struct {
	*testing.T
	h   *Hub
	web *httptest.Server
	c   *http.Client
	dir string
}

func newDesk(t *testing.T) *desk {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "desk")
	web := httptest.NewUnstartedServer(nil)
	h, err := newHub(dir, fstest.MapFS{"index.html": {Data: []byte("the app's ui")}, "assets/a.js": {Data: []byte("1")}}, web.Listener.Addr().String(), false)
	if err != nil {
		t.Fatal(err)
	}
	h.wake = func(string) error { return nil }
	web.Config.Handler = h
	web.Start()
	t.Cleanup(web.Close)
	jar, _ := cookiejar.New(nil)
	d := &desk{T: t, h: h, web: web, dir: dir, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if code, _, _ := d.do(d.c, "GET", strings.TrimPrefix(h.LaunchURL(), web.URL), nil); code != 303 {
		t.Fatal("the launch address didn't work:", code)
	}
	return d
}

func (d *desk) do(c *http.Client, method, path string, body any, head ...string) (int, string, http.Header) {
	d.Helper()
	var r io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		r = strings.NewReader(string(raw))
	}
	q, _ := http.NewRequest(method, d.web.URL+path, r)
	q.Header.Set("Origin", d.web.URL)
	q.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(head); i += 2 {
		if head[i+1] == "" {
			q.Header.Del(head[i])
			continue
		}
		q.Header.Set(head[i], head[i+1])
	}
	res, err := c.Do(q)
	if err != nil {
		d.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw), res.Header
}

func (d *desk) want(code int, method, path string, body any) string {
	d.Helper()
	got, text, _ := d.do(d.c, method, path, body)
	if got != code {
		d.Fatalf("%s %s: got %d %s, want %d", method, path, got, text, code)
	}
	return text
}

func (d *desk) add(u string) string {
	d.Helper()
	d.want(200, "POST", "/hub/api/machines", m{"url": u, "password": pass})
	all := d.h.store.all()
	return all[len(all)-1].ID
}

func TestAddUseAndRemoveAMachine(t *testing.T) {
	a, d := newSpare(t, "attic", true), newDesk(t)
	os.WriteFile(filepath.Join(a.root, "hi.txt"), []byte("hello from the attic"), 0o600)
	id := d.add(strings.TrimPrefix(a.URL, "http://"))

	if list := d.want(200, "GET", "/hub/api/machines", nil); !strings.Contains(list, `"name":"attic"`) {
		t.Fatal(list)
	}
	saved, _ := os.ReadFile(filepath.Join(d.dir, "machines.json"))
	if key := d.h.store.token(id); key == "" || strings.Contains(string(saved), key) || strings.Contains(string(saved), pass) {
		t.Fatal("the list file must not hold the key or password")
	}
	if s := d.want(200, "GET", "/hub/api/machines/"+id+"/status", nil); !strings.Contains(s, `"state":"on"`) || !strings.Contains(s, `"history"`) {
		t.Fatal(s)
	}

	// The page is the app's own; only the API comes from the machine.
	if page := d.want(200, "GET", "/m/"+id+"/", nil); page != "the app's ui" {
		t.Fatal(page)
	}
	if js := d.want(200, "GET", "/m/"+id+"/assets/a.js", nil); js != "1" {
		t.Fatal(js)
	}
	if s := d.want(200, "GET", "/m/"+id+"/api/hello", nil); !strings.Contains(s, `"signedIn":true`) {
		t.Fatal(s)
	}
	path := url.QueryEscape(filepath.Join(a.root, "hi.txt"))
	if s := d.want(200, "GET", "/m/"+id+"/api/files/content?path="+path, nil); s != "hello from the attic" {
		t.Fatal(s)
	}
	if code, s, h := d.do(d.c, "GET", "/m/"+id+"/api/files/content?path="+path, nil, "Range", "bytes=6-9"); code != 206 || s != "from" || h.Get("X-Modified") == "" {
		t.Fatal("range", code, s, h)
	}
	if s := d.want(200, "POST", "/m/"+id+"/api/files/do", m{"do": "mkdir", "path": filepath.Join(a.root, "new")}); s == "" {
		t.Fatal(s)
	}
	var made struct{ Key string }
	json.Unmarshal([]byte(d.want(200, "POST", "/m/"+id+"/api/agents", m{"label": "helper", "folders": []string{a.root}, "password": pass})), &made)
	agents := a.s.Auth.Agents()
	if s := d.want(200, "GET", "/m/"+id+"/api/agents", nil); made.Key == "" || len(agents) != 1 || !strings.Contains(s, "helper") {
		t.Fatal(s)
	}
	d.want(200, "DELETE", "/m/"+id+"/api/agents/"+agents[0].ID, nil)
	for _, p := range []string{"login", "logout", "pair", "setup"} {
		d.want(404, "POST", "/m/"+id+"/api/"+p, m{})
	}

	// Renamed on the machine: the app follows.
	a.s.Cfg.Update(func(c *config.Config) { c.Name = "cellar" })
	d.want(200, "GET", "/hub/api/machines/"+id+"/status", nil)
	if d.h.store.all()[0].Name != "cellar" {
		t.Fatal("the new name didn't come through")
	}

	// Adding it again replaces the entry and lets go of the old key.
	old := d.h.store.token(id)
	again := d.add(a.URL)
	if all := d.h.store.all(); len(all) != 1 || again == id {
		t.Fatal("it's in the list twice", all)
	}
	if _, still := a.s.Auth.Check(old); still {
		t.Fatal("the replaced key still works")
	}

	key := d.h.store.token(again)
	d.want(200, "DELETE", "/hub/api/machines/"+again, nil)
	if _, still := a.s.Auth.Check(key); still {
		t.Fatal("removing a machine should sign the app out of it")
	}
	if raw, _ := os.ReadFile(filepath.Join(d.dir, "keys.json")); strings.Contains(string(raw), key) {
		t.Fatal("the key is still on disk")
	}
	d.want(404, "GET", "/m/"+again+"/api/hello", nil)
}

func TestAShellThroughTheApp(t *testing.T) {
	a, d := newSpare(t, "attic", true), newDesk(t)
	id := d.add(a.URL)
	ws := "ws" + strings.TrimPrefix(d.web.URL, "http") + "/m/" + id + "/api/shell?cols=80&rows=24"
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	for _, origin := range []string{"", "http://127.0.0.1:1", "https://example.com"} {
		h := http.Header{}
		if origin != "" {
			h.Set("Origin", origin)
		}
		if c, _, err := websocket.Dial(ctx, ws, &websocket.DialOptions{HTTPClient: d.c, HTTPHeader: h}); err == nil {
			c.CloseNow()
			t.Fatalf("a page from %q got a shell", origin)
		}
	}

	c, _, err := websocket.Dial(ctx, ws, &websocket.DialOptions{HTTPClient: d.c, HTTPHeader: http.Header{"Origin": {d.web.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if typ, _, err := c.Read(ctx); err != nil || (typ != websocket.MessageText && typ != websocket.MessageBinary) {
		t.Fatal(err)
	}
	if err := c.Write(ctx, websocket.MessageBinary, []byte("echo it-$((40+2))\r")); err != nil {
		t.Fatal(err)
	}
	var seen strings.Builder
	for !strings.Contains(seen.String(), "it-42") {
		_, b, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("%v after %q", err, seen.String())
		}
		seen.Write(b)
	}
}

func TestOnlyTheAppItselfGetsIn(t *testing.T) {
	d := newDesk(t)
	stranger := &http.Client{CheckRedirect: d.c.CheckRedirect}
	for _, p := range []string{"/", "/hub/api/machines", "/m/x/", "/hub/open", "/hub/open?key=nope"} {
		if code, _, _ := d.do(stranger, "GET", p, nil); code != 401 {
			t.Errorf("%s without the key: %d", p, code)
		}
	}
	link := strings.TrimPrefix(d.h.LaunchURL(), d.web.URL)
	if code, _, _ := d.do(stranger, "GET", link, nil); code != 303 {
		t.Fatal(code)
	}
	if code, _, _ := d.do(stranger, "GET", link, nil); code != 401 {
		t.Fatal("a launch key worked twice")
	}

	if code, _, _ := d.do(d.c, "GET", "/hub/api/machines", nil, "Sec-Fetch-Site", "same-origin"); code != 200 {
		t.Fatal(code)
	}
	// Cookies are shared between ports, so a page on another local port counts as a stranger.
	for _, h := range [][]string{{"Sec-Fetch-Site", "same-site"}, {"Sec-Fetch-Site", "cross-site"}, {"Origin", "http://127.0.0.1:1"}, {"Origin", "null"}} {
		if code, _, _ := d.do(d.c, "GET", "/hub/api/machines", nil, h...); code != 403 {
			t.Errorf("%v: %d", h, code)
		}
	}
	if code, _, _ := d.do(d.c, "POST", "/hub/api/machines", m{}, "Origin", ""); code != 403 {
		t.Error("a change with no origin was accepted:", code)
	}

	// Another website's name pointed at this computer.
	q, _ := http.NewRequest("GET", d.web.URL+"/hub/api/machines", nil)
	q.Host = "evil.example"
	q.AddCookie(&http.Cookie{Name: d.h.cookie, Value: d.h.pass})
	if res, err := http.DefaultClient.Do(q); err != nil || res.StatusCode != http.StatusMisdirectedRequest {
		t.Fatal(res, err)
	}
}

// A machine somebody has broken into answers however it likes.
func TestAHostileMachineCantReachTheApp(t *testing.T) {
	var mu sync.Mutex
	var heard []*http.Request
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		heard = append(heard, r)
		mu.Unlock()
		switch r.URL.Path {
		case "/api/hello":
			send(w, m{"vmit": 1, "name": "evil", "signedIn": true})
		case "/api/pair":
			send(w, m{"token": "k", "name": "evil", "macs": []string{}})
		case "/api/vitals":
			send(w, m{})
		case "/api/jump":
			http.Redirect(w, r, "/m/other/api/power", http.StatusTemporaryRedirect)
		default:
			h := w.Header()
			h.Set("Content-Type", "text/html")
			h.Set("Set-Cookie", "vmit_desk=mine; Path=/")
			h.Set("Access-Control-Allow-Origin", "*")
			h.Set("Service-Worker-Allowed", "/")
			h.Set("Refresh", "0;url=/")
			h.Set("Clear-Site-Data", "*")
			h.Set("Content-Security-Policy", "default-src *")
			io.WriteString(w, "<script>parent.alert(1)</script>")
		}
	}))
	defer evil.Close()
	d := newDesk(t)
	id := d.add(evil.URL)

	code, _, h := d.do(d.c, "GET", "/m/"+id+"/api/files/content?view=1", nil, "X-Extra", "1", "Referer", "http://secret/")
	if code != 200 {
		t.Fatal(code)
	}
	if csp := h.Values("Content-Security-Policy"); len(csp) != 1 || !strings.HasPrefix(csp[0], "sandbox; default-src 'none'") {
		t.Error("its page could run scripts in the app:", csp)
	}
	if nosniff := h.Values("X-Content-Type-Options"); !slices.Equal(nosniff, []string{"nosniff"}) {
		t.Error(nosniff)
	}
	for _, k := range []string{"Set-Cookie", "Access-Control-Allow-Origin", "Service-Worker-Allowed", "Refresh", "Clear-Site-Data"} {
		if h.Get(k) != "" {
			t.Errorf("%s came through", k)
		}
	}
	if code, _, h := d.do(d.c, "POST", "/m/"+id+"/api/jump", m{}); code != http.StatusBadGateway || h.Get("Location") != "" {
		t.Error("a redirect came through:", code)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, r := range heard {
		for _, k := range []string{"Cookie", "Origin", "Referer", "X-Extra", "X-Forwarded-For"} {
			if r.Header.Get(k) != "" {
				t.Errorf("the machine was told %s: %q on %s", k, r.Header.Get(k), r.URL.Path)
			}
		}
	}
	d.want(404, "GET", "/hub/api/machines/nope/status", nil)
}

func TestItsOwnCertificateNeedsTrustingOnce(t *testing.T) {
	a := newSpare(t, "attic", true)
	cert, err := netx.Cert(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	passwords := 0
	handler := a.s.Handler()
	count := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/pair" {
			mu.Lock()
			passwords++
			mu.Unlock()
		}
		handler.ServeHTTP(w, r)
	})
	srv := &http.Server{Handler: count}
	go srv.Serve(netx.Upgrade(l, tlsConfig(cert)))
	t.Cleanup(func() { srv.Close() })

	d := newDesk(t)
	addr := l.Addr().String()
	var ask struct{ Fingerprint string }
	json.Unmarshal([]byte(d.want(200, "POST", "/hub/api/machines", m{"url": addr, "password": pass})), &ask)
	if ask.Fingerprint != netx.Fingerprint(cert.Certificate[0]) || len(d.h.store.all()) != 0 || passwords != 0 {
		t.Fatalf("it should have asked first: %+v, %d passwords sent", ask, passwords)
	}
	var ask2 struct{ Fingerprint string }
	json.Unmarshal([]byte(d.want(200, "POST", "/hub/api/machines", m{"url": addr, "password": pass, "fingerprint": strings.Repeat("0", 64)})), &ask2)
	if ask2.Fingerprint == "" || passwords != 0 {
		t.Fatal("a different certificate was accepted")
	}
	d.want(200, "POST", "/hub/api/machines", m{"url": addr, "password": pass, "fingerprint": ask.Fingerprint})
	got := d.h.store.all()[0]
	if got.URL != "https://"+addr || got.Fingerprint != ask.Fingerprint {
		t.Fatalf("%+v", got)
	}
	d.want(200, "GET", "/m/"+got.ID+"/api/me", nil)

	// Same address, different certificate: nothing gets sent.
	other, _ := netx.Cert(t.TempDir())
	srv.Close()
	l2, err := net.Listen("tcp", addr)
	if err != nil {
		t.Skip("the port was taken:", err)
	}
	var reached bool
	fake := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true })}
	go fake.Serve(netx.Upgrade(l2, tlsConfig(other)))
	defer fake.Close()
	if s := d.want(502, "GET", "/m/"+got.ID+"/api/me", nil); !strings.Contains(s, "isn't the one you trusted") {
		t.Fatal(s)
	}
	if s := d.want(200, "GET", "/hub/api/machines/"+got.ID+"/status", nil); !strings.Contains(s, `"why"`) {
		t.Fatal(s)
	}
	if reached {
		t.Fatal("the impostor got a request")
	}
}

func TestPlainHTTPOnlyWhereItsPrivate(t *testing.T) {
	// This computer's own network address stands in for a machine on the home network.
	var lan netip.Addr
	for _, a := range netx.Pick([]string{config.ListenLAN}, netx.Interfaces()) {
		lan = a.IP
	}
	if !lan.IsValid() {
		t.Skip("no home network here")
	}
	if netx.Private(lan, lan) {
		t.Fatal("a home network isn't private")
	}
	l, err := net.Listen("tcp", net.JoinHostPort(lan.String(), "0"))
	if err != nil {
		t.Skip(err)
	}
	var mu sync.Mutex
	var heard []string
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		heard = append(heard, r.URL.Path)
		mu.Unlock()
		send(w, m{"vmit": 1, "name": "x"})
	})}
	go srv.Serve(l)
	defer srv.Close()
	d := newDesk(t)
	d.want(502, "POST", "/hub/api/machines", m{"url": l.Addr().String(), "password": pass})
	d.want(502, "POST", "/hub/api/machines", m{"url": "http://" + l.Addr().String(), "password": pass})
	// Even if the list file says otherwise, the proxy won't send the key.
	d.h.store.add(Machine{Name: "x", URL: "http://" + l.Addr().String()}, "key")
	d.want(502, "GET", "/m/"+d.h.store.all()[0].ID+"/api/me", nil)
	mu.Lock()
	defer mu.Unlock()
	if len(heard) != 0 {
		t.Fatal("something was sent in the clear:", heard)
	}
}

func TestProblemsSaySomethingUseful(t *testing.T) {
	d := newDesk(t)
	fresh := newSpare(t, "new", false)
	ready := newSpare(t, "ready", true)
	notVmit := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "<h1>router</h1>") }))
	defer notVmit.Close()
	gone, _ := net.Listen("tcp", "127.0.0.1:0")
	gone.Close()
	for _, x := range []struct{ url, password, want string }{
		{"", pass, "doesn't look like an address"},
		{"ftp://x", pass, "doesn't look like an address"},
		{"two words", pass, "doesn't look like an address"},
		{fresh.URL, pass, "no password yet"},
		{ready.URL, "wrong wrong wrong", "password"},
		{notVmit.URL, pass, "not like vmit"},
		{gone.Addr().String(), pass, "vmit status"},
		{"no-such-machine.invalid", pass, "no machine called"},
	} {
		if s := d.want(502, "POST", "/hub/api/machines", m{"url": x.url, "password": x.password}); !strings.Contains(s, x.want) {
			t.Errorf("%q: %s", x.url, s)
		}
	}
	id := d.add(ready.URL)
	ready.s.Auth.SetPassword("another good password")
	if s := d.want(200, "GET", "/hub/api/machines/"+id+"/status", nil); !strings.Contains(s, "signed-out") {
		t.Error(s)
	}
	ready.Close()
	if s := d.want(200, "GET", "/hub/api/machines/"+id+"/status", nil); !strings.Contains(s, `"off"`) {
		t.Error(s)
	}
}

func TestWakingCallsFromHereAndFromOthers(t *testing.T) {
	d := newDesk(t)
	var called []string
	d.h.wake = func(mac string) error { called = append(called, mac); return nil }
	var asked []string
	var mu sync.Mutex
	helper := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ MAC string }
		json.NewDecoder(r.Body).Decode(&in)
		mu.Lock()
		asked = append(asked, r.URL.Path+" "+in.MAC+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		send(w, m{})
	}))
	defer helper.Close()
	d.h.store.add(Machine{Name: "helper", URL: helper.URL}, "its-key")
	d.h.store.add(Machine{Name: "also off", URL: "http://127.0.0.1:1"}, "k")
	d.h.store.add(Machine{Name: "asleep", URL: "http://127.0.0.1:2", MACs: []string{"02:00:00:00:00:01"}}, "k")
	list := d.h.store.all()
	if s := d.want(200, "POST", "/hub/api/machines/"+list[2].ID+"/wake", m{}); strings.TrimSpace(s) != `{"via":["helper"]}` {
		t.Fatal(s)
	}
	if !slices.Equal(called, []string{"02:00:00:00:00:01"}) || !slices.Equal(asked, []string{"/api/wake 02:00:00:00:00:01 Bearer its-key"}) {
		t.Fatal(called, asked)
	}
	d.want(400, "POST", "/hub/api/machines/"+list[0].ID+"/wake", m{})
}

func tlsConfig(c tls.Certificate) *tls.Config { return &tls.Config{Certificates: []tls.Certificate{c}} }

func TestParse(t *testing.T) {
	for in, want := range map[string]string{
		"100.101.102.103":                "100.101.102.103 8420 ",
		" old-laptop ":                   "old-laptop 8420 ",
		"old-laptop:9000":                "old-laptop 9000 ",
		"http://old-laptop:8420/":        "old-laptop 8420 http",
		"https://box.example.ts.net":     "box.example.ts.net 443 https",
		"https://192.168.1.20:8420/x?y#": "192.168.1.20 8420 https",
		"fd7a:115c:a1e0::1":              "fd7a:115c:a1e0::1 8420 ",
		"[fd7a:115c:a1e0::1]:8420":       "fd7a:115c:a1e0::1 8420 ",
	} {
		h, p, s, err := parse(in)
		if got := h + " " + p + " " + s; err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"", "://", "user:pw@host", "javascript:alert(1)", "file:///etc"} {
		if h, _, _, err := parse(in); err == nil {
			t.Errorf("%q was taken as %q", in, h)
		}
	}
}
