package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/npyrz/vm-it/internal/auth"
	"github.com/npyrz/vm-it/internal/config"
)

type withKey string

func (k withKey) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(k))
	return http.DefaultTransport.RoundTrip(r)
}

// agent connects the way a real one does, and returns a way to call tools.
func (g *rig) agent(a auth.Agent) (key string, call func(tool string, args map[string]any) (string, bool), tools []string) {
	g.Helper()
	if a.Label == "" {
		a.Label = fmt.Sprintf("agent %d", len(g.s.Auth.Agents())+1)
	}
	key, _, err := g.s.Auth.AddAgent(a)
	if err != nil {
		g.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	g.Cleanup(cancel)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	conn, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: g.web.URL + "/mcp", HTTPClient: &http.Client{Transport: withKey(key)}}, nil)
	if err != nil {
		g.Fatal(err)
	}
	g.Cleanup(func() { conn.Close() })
	list, err := conn.ListTools(ctx, nil)
	if err != nil {
		g.Fatal(err)
	}
	for _, t := range list.Tools {
		tools = append(tools, t.Name)
	}
	return key, func(tool string, args map[string]any) (string, bool) {
		g.Helper()
		res, err := conn.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			return err.Error(), false
		}
		out := ""
		for _, c := range res.Content {
			switch c := c.(type) {
			case *mcp.TextContent:
				out += c.Text
			case *mcp.ImageContent:
				out += "[" + c.MIMEType + "]"
			}
		}
		return out, !res.IsError
	}, tools
}

func (g *rig) file(name, text string) string {
	g.Helper()
	p := filepath.Join(g.root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		g.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		g.Fatal(err)
	}
	return p
}

func wantText(t *testing.T, what, got string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(got, p) {
			t.Errorf("%s: no %q in:\n%s", what, p, got)
		}
	}
}

func TestAgentKeysOpenNothingElse(t *testing.T) {
	g := newRig(t).setUp()
	key, _, _ := g.agent(auth.Agent{All: true, Change: true, Run: true})
	stranger := &http.Client{}
	for _, x := range [][2]string{
		{"GET", "/api/me"}, {"GET", "/api/files?path=" + g.root}, {"GET", "/api/shell"}, {"GET", "/api/tokens"}, {"GET", "/api/log"},
		{"PATCH", "/api/settings"}, {"POST", "/api/power"}, {"POST", "/api/ssh/keys"}, {"POST", "/api/shares"}, {"POST", "/api/logout"},
	} {
		var body any
		if x[0] != "GET" {
			body = map[string]any{}
		}
		if code, text, _ := g.req(stranger, x[0], x[1], body, "Authorization", "Bearer "+key); code != 401 {
			t.Errorf("%s %s with an agent's key: %d %s", x[0], x[1], code, text)
		}
		if code, text, _ := g.req(stranger, x[0], x[1], body, "Cookie", g.s.cookie()+"="+key); code != 401 {
			t.Errorf("%s %s with an agent's key as a cookie: %d %s", x[0], x[1], code, text)
		}
	}
	if _, text, _ := g.req(stranger, "GET", "/api/hello", nil, "Authorization", "Bearer "+key); !strings.Contains(text, `"signedIn":false`) {
		t.Errorf("hello takes an agent for a person: %s", text)
	}
}

func TestOnlyAgentKeysOpenMCP(t *testing.T) {
	g := newRig(t).setUp()
	hi := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}
	accept := []string{"Accept", "application/json, text/event-stream"}
	app, _, _ := g.s.Auth.Issue(auth.KindApp, "desk")
	for what, head := range map[string][]string{
		"nothing": nil, "the desktop app's key": {"Authorization", "Bearer " + app}, "a made-up key": {"Authorization", "Bearer vmit-agent-nope"},
	} {
		// g.c is signed in, so its cookie goes along each time.
		if code, _, _ := g.req(g.c, "POST", "/mcp", hi, append(head, accept...)...); code != 401 {
			t.Errorf("with %s: %d", what, code)
		}
	}
	key, call, _ := g.agent(auth.Agent{All: true})
	if code, text, _ := g.req(&http.Client{}, "POST", "/mcp", hi, append(accept, "Authorization", "Bearer "+key)...); code != 200 || !strings.Contains(text, "machine_info") {
		t.Errorf("with its key: %d %s", code, text)
	}
	// A web page can't borrow it, even if it somehow learned the key.
	if code, _, _ := g.req(&http.Client{}, "POST", "/mcp", hi, append(accept, "Authorization", "Bearer "+key, "Origin", "https://evil.example")...); code != 403 {
		t.Errorf("from another website: %d", code)
	}
	if _, ok := call("machine_info", nil); !ok {
		t.Fatal("machine_info failed")
	}
	g.s.Auth.RemoveAgent(g.s.Auth.Agents()[0].ID)
	if out, ok := call("machine_info", nil); ok {
		t.Errorf("a connected agent goes on after its key is taken away: %s", out)
	}
}

// Some agents give up on their key when they get a web page here.
func TestNoOtherWayToSignInIsAdvertised(t *testing.T) {
	g := newRig(t).setUp()
	for _, p := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-authorization-server", "/.well-known/openid-configuration"} {
		if code, _, _ := g.req(&http.Client{}, "GET", p, nil); code != 404 {
			t.Errorf("%s: %d", p, code)
		}
	}
	if _, _, head := g.req(&http.Client{}, "POST", "/mcp", map[string]any{}); head.Get("WWW-Authenticate") != "" {
		t.Errorf("WWW-Authenticate: %s", head.Get("WWW-Authenticate"))
	}
}

func TestAgentsCanLook(t *testing.T) {
	g := newRig(t).setUp()
	g.s.Cfg.Update(func(c *config.Config) {
		c.Guard = config.Guard{Power: true, Processes: []string{"recorder.exe"}, Paths: []string{filepath.Join(g.root, "work", "live")}}
	})
	work := filepath.Join(g.root, "work")
	g.file("work/b.txt", "one\ntwo\nthree\n")
	g.file("work/live/x.bin", "\x00\x01")
	g.file("work/dot.png", "\x89PNG")
	secret := g.file("private/key.txt", "secret")
	_, call, tools := g.agent(auth.Agent{Label: "reader", Folders: []string{work}})

	if got := strings.Join(tools, " "); got != "list_folder list_programs machine_info read_file" {
		t.Errorf("tools: %s", got)
	}
	out, _ := call("machine_info", nil)
	wantText(t, "machine_info", out, "testbox", work, "Changing files: no", "Running commands: no", "recorder.exe", "Don't restart it")
	out, _ = call("list_folder", nil)
	wantText(t, "places", out, work)
	if strings.Contains(out, filepath.Dir(secret)) {
		t.Errorf("places shows too much: %s", out)
	}
	out, _ = call("list_folder", map[string]any{"path": work})
	wantText(t, "list_folder", out, "3 entries", "b.txt", "live"+string(filepath.Separator)+"\t(read-only)")
	out, _ = call("list_folder", map[string]any{"path": work, "name": "B.T"})
	wantText(t, "list_folder by name", out, "has 1 entry with", "b.txt")
	out, _ = call("list_programs", map[string]any{"limit": 5})
	wantText(t, "list_programs", out, "5 shown")
	if out, ok := call("read_file", map[string]any{"path": filepath.Join(work, "b.txt"), "start": 2, "lines": 1}); !ok || !strings.HasPrefix(out, "two\n") || !strings.Contains(out, "start=3") {
		t.Errorf("read_file: %v %s", ok, out)
	}
	if out, ok := call("read_file", map[string]any{"path": filepath.Join(work, "dot.png")}); !ok || out != "[image/png]" {
		t.Errorf("picture: %v %s", ok, out)
	}
	if out, ok := call("read_file", map[string]any{"path": filepath.Join(work, "live", "x.bin")}); ok {
		t.Errorf("a binary file: %s", out)
	}

	for _, p := range []string{secret, filepath.Join(g.s.Cfg.Path())} {
		if out, ok := call("read_file", map[string]any{"path": p}); ok {
			t.Errorf("read %s: %s", p, out)
		}
	}
	if out, _ := call("read_file", map[string]any{"path": secret}); !strings.Contains(out, "folders your key may open") {
		t.Errorf("a refusal doesn't say why: %s", out)
	}
	e := g.s.Log.Recent(1)[0]
	if !e.Bad || e.By != "reader" || !strings.Contains(e.What, "read_file") {
		t.Errorf("the refusal isn't in the logbook: %+v", e)
	}
	if out, ok := call("write_file", map[string]any{"path": filepath.Join(work, "c.txt"), "text": "x"}); ok {
		t.Errorf("a reader could write: %s", out)
	}
}

func TestAnAgentStaysInTheMachinesOwnFolders(t *testing.T) {
	g := newRig(t).setUp()
	in, out := g.file("work/a.txt", "fine"), g.file("private/key.txt", "secret")
	g.s.Cfg.Update(func(c *config.Config) { c.Files.Roots = []string{filepath.Dir(in)} })
	_, call, _ := g.agent(auth.Agent{Label: "all", All: true, Change: true})
	if got, ok := call("read_file", map[string]any{"path": in}); !ok {
		t.Error(got)
	}
	if got, ok := call("read_file", map[string]any{"path": out}); ok {
		t.Error(got)
	}
	if got, ok := call("write_file", map[string]any{"path": filepath.Join(filepath.Dir(out), "b.txt"), "text": "x"}); ok {
		t.Error(got)
	}
	got, _ := call("machine_info", nil)
	wantText(t, "machine_info", got, "Folders: "+filepath.Dir(in)+", and nothing outside")
}

func TestReadText(t *testing.T) {
	read := func(s string, start, count int, end bool) string {
		body, note, err := readText(strings.NewReader(s), int64(len(s)), start, count, end)
		if err != nil {
			return "error: " + err.Error()
		}
		return body + "|" + note
	}
	for _, x := range []struct {
		in           string
		start, count int
		end          bool
		want         string
	}{
		{"", 1, 9, false, "|The file is empty."},
		{"a\nb\nc", 1, 9, false, "a\nb\nc\n|"},
		{"a\r\nb\r\n", 1, 9, false, "a\nb\n|"},
		{"a\nb\nc\n", 1, 3, false, "a\nb\nc\n|"},
		{"a\nb\nc\n", 1, 2, false, "a\nb\n|That was lines 1 to 2. There's more: go on with start=3."},
		{"a\nb\nc\n", 9, 2, false, "|The file has only 3 lines."},
		{"a\nb\nc\n", 0, 2, true, "b\nc\n|Those were the last 2 lines."},
		{"a\nb\nc\n", 0, 9, true, "a\nb\nc\n|"},
		{"a\x00b", 1, 9, false, "error: that isn't a text file (3 bytes)"},
	} {
		if got := read(x.in, x.start, x.count, x.end); got != x.want {
			t.Errorf("%q from %d, %d lines, end %v: got %q, want %q", x.in, x.start, x.count, x.end, got, x.want)
		}
	}

	wide := "\xFF\xFE"
	for _, u := range utf16.Encode([]rune("héllo\r\nworld\r\n")) {
		wide += string([]byte{byte(u), byte(u >> 8)})
	}
	if got := read(wide, 1, 9, false); got != "héllo\nworld\n|" {
		t.Errorf("UTF-16: %q", got)
	}

	long := strings.Repeat("x", maxText*2)
	if got := read(long+"\nend\n", 1, 9, false); len(got) > maxText+200 || !strings.Contains(got, "Cut off in line 1") {
		t.Errorf("a very long line: %d characters, %q", len(got), got[max(len(got)-80, 0):])
	}
	many := strings.Repeat("0123456789abcde\n", maxText/8)
	got := read(many, 1, 1e9, false)
	if _, note, _ := strings.Cut(got, "|"); len(got) > maxText+200 || note != "That was lines 1 to 4096. There's more: go on with start=4097." {
		t.Errorf("a long file: %d characters, %q", len(got), note)
	}
	if got := read(many, 0, 1e9, true); len(got) > maxText+200 || !strings.HasPrefix(got, "0123456789abcde\n") || !strings.Contains(got, "the last 4095 lines") {
		t.Errorf("the end of a long file: %d characters, %q", len(got), got[max(len(got)-60, 0):])
	}
}

func TestAgentsCanChangeFiles(t *testing.T) {
	g := newRig(t).setUp()
	work := filepath.Join(g.root, "work")
	g.s.Cfg.Update(func(c *config.Config) { c.Guard.Paths = []string{filepath.Join(work, "live")} })
	live := g.file("work/live/x.txt", "live")
	outside := g.file("private/key.txt", "secret")
	_, call, tools := g.agent(auth.Agent{Label: "writer", Folders: []string{work}, Change: true})
	if got := strings.Join(tools, " "); got != "edit_file list_folder list_programs machine_info make_folder move move_to_bin read_file write_file" {
		t.Errorf("tools: %s", got)
	}
	in := func(name string) string { return filepath.Join(work, filepath.FromSlash(name)) }
	must := func(tool string, args m) {
		t.Helper()
		if out, ok := call(tool, args); !ok {
			t.Errorf("%s %v: %s", tool, args, out)
		}
	}
	mustNot := func(why, tool string, args m) {
		t.Helper()
		if out, ok := call(tool, args); ok {
			t.Errorf("%s %v worked: %s; but %s", tool, args, out, why)
		}
	}
	holds := func(path, want string) {
		t.Helper()
		if raw, _ := os.ReadFile(path); string(raw) != want {
			t.Errorf("%s holds %q, want %q", path, raw, want)
		}
	}

	must("make_folder", m{"path": in("notes")})
	must("write_file", m{"path": in("notes/a.txt"), "text": "one\ntwo\ntwo\n"})
	mustNot("it would overwrite", "write_file", m{"path": in("notes/a.txt"), "text": "x"})
	holds(in("notes/a.txt"), "one\ntwo\ntwo\n")
	must("edit_file", m{"path": in("notes/a.txt"), "old": "one\ntwo", "new": "1\n2"})
	holds(in("notes/a.txt"), "1\n2\ntwo\n")
	must("write_file", m{"path": in("notes/a.txt"), "text": "x x\r\ny\r\n", "replace": true})
	mustNot("it's there twice", "edit_file", m{"path": in("notes/a.txt"), "old": "x", "new": "z"})
	mustNot("it isn't there", "edit_file", m{"path": in("notes/a.txt"), "old": "q", "new": "z"})
	must("edit_file", m{"path": in("notes/a.txt"), "old": "x", "new": "z", "all": true})
	must("edit_file", m{"path": in("notes/a.txt"), "old": "z\ny\n", "new": "z\nw\n"})
	holds(in("notes/a.txt"), "z z\r\nw\r\n") // Windows line endings stay as they were
	must("move", m{"from": in("notes/a.txt"), "to": in("notes/b.txt")})
	must("move_to_bin", m{"path": in("notes/b.txt")})
	if _, err := os.Stat(in("notes/b.txt")); err == nil {
		t.Error("it's still there after going to the bin")
	}
	if bin, _ := g.s.Files.Bin(); len(bin) != 1 || bin[0].Name != "b.txt" {
		t.Errorf("bin: %+v", bin)
	}

	for _, p := range []string{live, outside, g.s.Cfg.Path()} {
		mustNot("it's off limits", "write_file", m{"path": p, "text": "x", "replace": true})
		mustNot("it's off limits", "edit_file", m{"path": p, "old": "e", "new": "x"})
		mustNot("it's off limits", "move", m{"from": p, "to": in("stolen")})
		mustNot("it's off limits", "move_to_bin", m{"path": p})
	}
	mustNot("a guarded folder is inside", "move", m{"from": work, "to": filepath.Join(g.root, "w2")})
	holds(live, "live")
	holds(outside, "secret")

	by := 0
	for _, e := range g.s.Log.Recent(100) {
		if e.By == "writer" && !e.Bad {
			by++
		}
	}
	if by != 8 {
		t.Errorf("%d changes in the logbook, want 8", by)
	}
}

func TestAgentsCanRunCommands(t *testing.T) {
	old := recheck
	recheck = 200 * time.Millisecond
	defer func() { recheck = old }()
	g := newRig(t).setUp()
	_, _, none := g.agent(auth.Agent{Label: "writer", All: true, Change: true})
	if strings.Contains(strings.Join(none, " "), "run_command") {
		t.Error("a key without it can run commands")
	}
	_, call, _ := g.agent(auth.Agent{Label: "runner", Run: true})
	out, ok := call("run_command", m{"command": "echo hello; exit 4", "folder": g.root})
	if !ok || !strings.Contains(out, "hello") || !strings.Contains(out, "Exit code 4") {
		t.Errorf("run: %v %s", ok, out)
	}
	if e := g.s.Log.Recent(1)[0]; e.By != "runner" || e.What != "ran a command" || !strings.Contains(e.Note, "echo hello") {
		t.Errorf("logbook: %+v", e)
	}
	if out, ok := call("run_command", m{"command": "echo hi", "folder": "relative"}); ok {
		t.Errorf("a relative folder: %s", out)
	}
	wait := "sleep 30"
	began := time.Now()
	out, _ = call("run_command", m{"command": wait, "seconds": 1})
	wantText(t, "a slow command", out, "Stopped after 1s")

	go func() {
		time.Sleep(time.Second)
		for _, a := range g.s.Auth.Agents() {
			g.s.Auth.RemoveAgent(a.ID)
		}
	}()
	out, _ = call("run_command", m{"command": wait})
	wantText(t, "a key taken away", out, "taken away")
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("stopping took %s", took)
	}

	g.s.Cfg.Update(func(c *config.Config) { c.Terminal = false })
	_, call, tools := g.agent(auth.Agent{Label: "late", Run: true, All: true})
	if strings.Contains(strings.Join(tools, " "), "run_command") {
		t.Error("commands are offered where shells are turned off")
	}
	if out, ok := call("run_command", m{"command": "echo hi"}); ok {
		t.Errorf("commands work where shells are turned off: %s", out)
	}
}

func TestClipped(t *testing.T) {
	var c clipped
	for range 100 {
		fmt.Fprint(&c, strings.Repeat("a", 1000))
	}
	fmt.Fprint(&c, "end")
	s := c.String()
	if len(s) > keepHead+keepTail+100 || !strings.HasSuffix(s, "end") || !strings.Contains(s, "left out here") {
		t.Errorf("%d characters, ends %q", len(s), s[len(s)-20:])
	}
}

func TestMakingAnAgentKey(t *testing.T) {
	g := newRig(t).setUp()
	work := filepath.Dir(g.file("work/a.txt", "a"))
	ask := func(change m) m {
		in := m{"label": "helper", "folders": []string{work}, "allFolders": false, "change": false, "run": false, "password": pass}
		for k, v := range change {
			in[k] = v
		}
		return in
	}
	g.want(403, "POST", "/api/agents", ask(m{"password": "not the password"}))
	g.want(400, "POST", "/api/agents", ask(m{"folders": []string{}}))
	g.want(400, "POST", "/api/agents", ask(m{"folders": []string{"work"}}))
	g.want(400, "POST", "/api/agents", ask(m{"folders": []string{filepath.Join(work, "a.txt")}}))
	g.want(400, "POST", "/api/agents", ask(m{"folders": []string{filepath.Dir(g.s.Cfg.Path())}}))
	g.want(409, "POST", "/api/agents", ask(m{"label": " "}))
	if n := len(g.s.Auth.Agents()); n != 0 {
		t.Fatalf("%d agents after nothing but mistakes", n)
	}

	var made struct {
		Key   string
		Agent auth.Agent
	}
	if err := json.Unmarshal([]byte(g.want(200, "POST", "/api/agents", ask(nil))), &made); err != nil {
		t.Fatal(err)
	}
	if a, found := g.s.Auth.CheckAgent(made.Key); !found || a.Change || a.Run || a.All || len(a.Folders) != 1 {
		t.Errorf("made %+v, found %v", a, found)
	}
	list := g.want(200, "GET", "/api/agents", nil)
	if !strings.Contains(list, "helper") || strings.Contains(list, made.Key) || strings.Contains(list, "hash") {
		t.Errorf("list: %s", list)
	}
	g.want(200, "DELETE", "/api/agents/"+made.Agent.ID, nil)
	if _, found := g.s.Auth.CheckAgent(made.Key); found {
		t.Error("the key still works")
	}

	g.s.Cfg.Update(func(c *config.Config) { c.Terminal = false })
	g.want(400, "POST", "/api/agents", ask(m{"run": true}))
}
