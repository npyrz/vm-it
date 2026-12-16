package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/npyrz/vm-it/internal/service"
)

// TestInstall really installs vmit on this machine, uses it, and removes it.
// It only runs on throwaway machines that ask for it (see .github/workflows),
// as root or an administrator:
//
//	VMIT_INSTALL_TEST=path/to/vmit go test -run TestInstall ./cmd/vmit
func TestInstall(t *testing.T) {
	bin := os.Getenv("VMIT_INSTALL_TEST")
	if bin == "" {
		t.Skip("set VMIT_INSTALL_TEST to a vmit binary to install it on this machine for real")
	}
	if service.Installed() {
		t.Fatal("vmit is already installed here; this test would replace and then remove it")
	}
	const base = "http://127.0.0.1:8420"
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 10 * time.Second}

	vmitIn := func(stdin string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		x := exec.CommandContext(ctx, bin, args...)
		x.Stdin = strings.NewReader(stdin)
		out, err := x.CombinedOutput()
		t.Logf("$ vmit %s\n%s", strings.Join(args, " "), out)
		return string(out), err
	}
	vmit := func(args ...string) string {
		t.Helper()
		out, err := vmitIn("", args...)
		if err != nil {
			t.Fatalf("vmit %s: %v", args[0], err)
		}
		return out
	}
	call := func(method, path string, body any) (int, string) {
		t.Helper()
		var r io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			r = bytes.NewReader(raw)
		}
		q, _ := http.NewRequest(method, base+path, r)
		if body != nil {
			q.Header.Set("Content-Type", "application/json")
		}
		res, err := c.Do(q)
		if err != nil {
			return 0, err.Error()
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(raw)
	}
	want := func(code int, method, path string, body any) string {
		t.Helper()
		got, text := call(method, path, body)
		if got != code {
			t.Fatalf("%s %s: %d %s, want %d", method, path, got, text, code)
		}
		return text
	}
	answering := func(yes bool) {
		t.Helper()
		for range 40 {
			code, _ := call("GET", "/api/hello", nil)
			if (code == 200) == yes {
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
		t.Fatalf("answering: want %v", yes)
	}

	t.Cleanup(func() {
		if service.Installed() {
			vmitIn("", "uninstall")
		}
	})
	if out := vmit("install", "--private"); !strings.Contains(out, "installed and running") {
		t.Fatal("it didn't say it was installed")
	}
	if out := vmit("status"); !strings.Contains(out, "vmit is running") {
		t.Fatal("status disagrees")
	}

	// First-time setup with the code from this machine.
	code := strings.TrimSpace(vmit("code"))
	want(200, "POST", "/api/setup", map[string]string{"code": code, "password": "a password for the test"})
	var me struct{ Account, ConfigPath string }
	if err := json.Unmarshal([]byte(want(200, "GET", "/api/me", nil)), &me); err != nil {
		t.Fatal(err)
	}
	expect := os.Getenv("SUDO_USER")
	home := ""
	if expect == "" {
		u, err := user.Current()
		if err != nil {
			t.Fatal(err)
		}
		expect, home = filepath.Base(strings.ReplaceAll(u.Username, `\`, "/")), u.HomeDir
	} else if u, err := user.Lookup(expect); err == nil {
		home = u.HomeDir
	}
	if !strings.EqualFold(me.Account, expect) || me.Account == "root" {
		t.Fatalf("it runs as %q, not %q", me.Account, expect)
	}

	// It can write to that account's files, and a shell runs there.
	note := filepath.Join(home, "vmit-install-test.txt")
	defer os.Remove(note)
	q, _ := http.NewRequest("PUT", base+"/api/files/content?path="+url.QueryEscape(note), strings.NewReader("hello"))
	if res, err := c.Do(q); err != nil || res.StatusCode != 200 {
		t.Fatal("couldn't save a file", res, err)
	}
	if b, err := os.ReadFile(note); err != nil || string(b) != "hello" {
		t.Fatal(string(b), err)
	}
	shell(t, c, base)

	// The running vmit notices a key made by another vmit, possibly as root,
	// and an agent's commands run as the same account as everything else.
	key := regexp.MustCompile(`vmit-agent-\S+`).FindString(vmit("agent", "add", "tester", "--folder", home, "--run"))
	if out, err := askAgent(base, key, "read_file", map[string]any{"path": note}); err != nil || !strings.Contains(out, "hello") {
		t.Fatalf("an agent couldn't read a file: %v %s", err, out)
	}
	if out, err := askAgent(base, key, "run_command", map[string]any{"command": "whoami"}); err != nil || !strings.Contains(strings.ToLower(out), strings.ToLower(expect)) {
		t.Fatalf("an agent's command didn't run as %s: %v %s", expect, err, out)
	}
	vmit("agent", "remove", "tester")
	if out, err := askAgent(base, key, "machine_info", nil); err == nil {
		t.Fatalf("the key still works: %s", out)
	}

	// Installing over a running copy keeps the password and sign-ins.
	vmit("install")
	answering(true)
	want(200, "GET", "/api/me", nil)
	vmit("restart")
	answering(true)
	want(200, "GET", "/api/me", nil)

	if _, err := vmitIn("another password for the test\n", "passwd"); err != nil {
		t.Fatal(err)
	}
	want(401, "GET", "/api/me", nil)
	want(200, "POST", "/api/login", map[string]string{"password": "another password for the test"})

	// Windows waits five seconds before restarting, so there's time to prove
	// the button works and then call it off.
	if runtime.GOOS == "windows" {
		name, _ := os.Hostname()
		want(400, "POST", "/api/power", map[string]string{"action": "restart", "name": "some other machine"})
		want(200, "POST", "/api/power", map[string]string{"action": "restart", "name": name})
		if out, err := exec.Command("shutdown", "/a").CombinedOutput(); err != nil {
			t.Fatalf("no restart was on its way: %s", out)
		}
	}

	vmit("stop")
	answering(false)
	vmit("start")
	answering(true)

	if runtime.GOOS == "windows" {
		rule, _ := exec.Command("netsh", "advfirewall", "firewall", "show", "rule", "name=vmit").CombinedOutput()
		if !strings.Contains(string(rule), "100.64.0.0/10") || strings.Contains(string(rule), "LocalSubnet") {
			t.Fatalf("the firewall rule lets in the wrong people:\n%s", rule)
		}
	}
	vmit("uninstall")
	answering(false)
	if service.Installed() {
		t.Fatal("it's still installed")
	}
	if runtime.GOOS == "windows" {
		if exec.Command("netsh", "advfirewall", "firewall", "show", "rule", "name=vmit").Run() == nil {
			t.Fatal("the firewall rule is still there")
		}
	}
}

type withKey string

func (k withKey) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(k))
	return http.DefaultTransport.RoundTrip(r)
}

func askAgent(base, key, tool string, args map[string]any) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx,
		&mcp.StreamableClientTransport{Endpoint: base + "/mcp", HTTPClient: &http.Client{Transport: withKey(key)}}, nil)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	res, err := conn.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(res)
	return string(raw), nil
}

func shell(t *testing.T, c *http.Client, base string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(base, "http")+"/api/shell?cols=100&rows=30", &websocket.DialOptions{HTTPClient: &http.Client{Jar: c.Jar}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	if err := ws.Write(ctx, websocket.MessageBinary, []byte("echo it-$((40+2))\r")); err != nil {
		t.Fatal(err)
	}
	var seen strings.Builder
	for !strings.Contains(seen.String(), "it-42") {
		_, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(fmt.Errorf("%w after %q", err, seen.String()))
		}
		seen.Write(b)
	}
}
