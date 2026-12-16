package sshd

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	gossh "golang.org/x/crypto/ssh"

	"github.com/npyrz/vm-it/internal/audit"
	"github.com/npyrz/vm-it/internal/auth"
)

func newKey(t *testing.T) gossh.Signer {
	t.Helper()
	_, k, _ := ed25519.GenerateKey(rand.Reader)
	s, err := gossh.NewSignerFromKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestServer(t *testing.T) {
	dir := t.TempDir()
	store, err := auth.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(dir, store, audit.Open(dir))
	if err != nil {
		t.Fatal(err)
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	go srv.Serve(l)

	mine := newKey(t)
	dial := func(a ...gossh.AuthMethod) (*gossh.Client, error) {
		return gossh.Dial("tcp", l.Addr().String(), &gossh.ClientConfig{User: "anyone", Auth: a,
			HostKeyCallback: gossh.InsecureIgnoreHostKey(), Timeout: 5 * time.Second})
	}
	refuse := func(what string, a ...gossh.AuthMethod) {
		t.Helper()
		if c, err := dial(a...); err == nil {
			c.Close()
			t.Fatalf("signed in with %s", what)
		}
	}
	refuse("no key on the list", gossh.PublicKeys(mine))
	refuse("nothing")
	refuse("a password", gossh.Password("hunter2"))

	text, _, err := ParseKey(string(gossh.MarshalAuthorizedKey(mine.PublicKey())))
	if err != nil {
		t.Fatal(err)
	}
	k, err := store.AddSSHKey("test laptop", text)
	if err != nil {
		t.Fatal(err)
	}
	refuse("somebody else's key", gossh.PublicKeys(newKey(t)))
	c, err := dial(gossh.PublicKeys(mine))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	s, _ := c.NewSession()
	out, err := s.Output("echo hello-$(echo there)")
	if err != nil || strings.TrimSpace(string(out)) != "hello-there" {
		t.Fatalf("exec: %q, %v", out, err)
	}
	s, _ = c.NewSession()
	if err := s.Run("exit 4"); err == nil || err.(*gossh.ExitError).ExitStatus() != 4 {
		t.Fatalf("exit code: %v", err)
	}

	s, _ = c.NewSession()
	var screen bytes.Buffer
	s.Stdout = &screen
	in, _ := s.StdinPipe()
	if err := s.RequestPty("xterm", 30, 100, gossh.TerminalModes{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Shell(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	in.Write([]byte("echo pty-$(echo works)\r"))
	time.Sleep(500 * time.Millisecond)
	in.Write([]byte("exit\r"))
	done := make(chan error, 1)
	go func() { done <- s.Wait() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("an interactive shell never ended")
	}
	if !strings.Contains(screen.String(), "pty-works") {
		t.Fatalf("interactive shell showed %q", screen.String())
	}

	f, err := sftp.NewClient(c)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.ToSlash(filepath.Join(dir, "up.txt"))
	if strings.Contains(p, ":") {
		p = "/" + p
	}
	w, err := f.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("over sftp"))
	w.Close()
	if got, _ := os.ReadFile(filepath.Join(dir, "up.txt")); string(got) != "over sftp" {
		t.Fatalf("sftp wrote %q", got)
	}
	f.Close()

	if l2, err := c.Listen("tcp", "127.0.0.1:0"); err == nil {
		l2.Close()
		t.Error("remote port forwarding is allowed")
	}
	if conn, err := c.Dial("tcp", l.Addr().String()); err == nil {
		conn.Close()
		t.Error("local port forwarding is allowed")
	}

	store.RemoveSSHKey(k.ID)
	refuse("a key that was removed", gossh.PublicKeys(mine))
}

func TestParseKey(t *testing.T) {
	for _, bad := range []string{"", "hello", "-----BEGIN OPENSSH PRIVATE KEY-----\nabc"} {
		if _, _, err := ParseKey(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
