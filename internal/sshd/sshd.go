// Package sshd is a small SSH and SFTP server, for machines that don't have one
// (Windows Home, most old laptops). It accepts keys only, never passwords, and
// signs everyone in as the account vmit runs under. If the machine already runs
// its own SSH server, leave this one off and use that.
package sshd

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/aymanbagabas/go-pty"
	"github.com/gliderlabs/ssh"
	"github.com/pkg/sftp"
	gossh "golang.org/x/crypto/ssh"

	"github.com/npyrz/vm-it/internal/audit"
	"github.com/npyrz/vm-it/internal/auth"
	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/term"
)

type Server struct {
	srv *ssh.Server
	fp  string
}

func New(dir string, store *auth.Store, log *audit.Log) (*Server, error) {
	signer, err := hostKey(dir)
	if err != nil {
		return nil, err
	}
	s := &Server{fp: gossh.FingerprintSHA256(signer.PublicKey())}
	s.srv = &ssh.Server{
		Version:     "vmit",
		IdleTimeout: 12 * time.Hour,
		HostSigners: []ssh.Signer{signer},
		Handler:     shell,
		PublicKeyHandler: func(ctx ssh.Context, key ssh.PublicKey) bool {
			for _, k := range store.SSHKeys() {
				pub, _, _, _, err := gossh.ParseAuthorizedKey([]byte(k.Key))
				if err == nil && ssh.KeysEqual(pub, key) {
					ctx.SetValue(labelKey{}, k.Label)
					return true
				}
			}
			return false
		},
		SubsystemHandlers: map[string]ssh.SubsystemHandler{"sftp": files},
		// No port or agent forwarding: gliderlabs/ssh refuses both unless a
		// callback allows them, and none is set here.
		ConnectionFailedCallback: func(c net.Conn, err error) {
			slog.Debug("ssh sign-in failed", "from", c.RemoteAddr(), "error", err)
		},
	}
	s.srv.SessionRequestCallback = func(sess ssh.Session, kind string) bool {
		label, _ := sess.Context().Value(labelKey{}).(string)
		what := map[string]string{"shell": "opened an SSH shell", "exec": "ran a command over SSH"}[kind]
		if what != "" {
			log.Add(audit.Event{What: what, Note: label, From: host(sess.RemoteAddr())})
		}
		return true
	}
	return s, nil
}

type labelKey struct{}

func (s *Server) Serve(l net.Listener) error { return s.srv.Serve(l) }

// Fingerprint is what ssh asks people to confirm the first time they connect.
func (s *Server) Fingerprint() string { return s.fp }

func host(a net.Addr) string {
	h, _, err := net.SplitHostPort(a.String())
	if err != nil {
		return a.String()
	}
	return h
}

func hostKey(dir string) (gossh.Signer, error) {
	path := filepath.Join(dir, "ssh_host_ed25519")
	if raw, err := os.ReadFile(path); err == nil {
		return gossh.ParsePrivateKey(raw)
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	block, err := gossh.MarshalPrivateKey(key, "vmit")
	if err != nil {
		return nil, err
	}
	if err := config.WriteFile(path, pem.EncodeToMemory(block)); err != nil {
		return nil, err
	}
	return gossh.NewSignerFromKey(key)
}

// ParseKey checks a pasted public key and returns it tidied up, with its comment.
func ParseKey(text string) (key, comment string, err error) {
	text = strings.TrimSpace(text)
	if strings.Contains(text, "PRIVATE KEY") {
		return "", "", errors.New("that's the private half of the key; paste the one ending in .pub, and keep this one to yourself")
	}
	pub, comment, _, _, err := gossh.ParseAuthorizedKey([]byte(text))
	if err != nil {
		return "", "", errors.New("that doesn't look like a public key; it should start with ssh-ed25519 or ssh-rsa")
	}
	return strings.TrimSpace(string(gossh.MarshalAuthorizedKey(pub))), comment, nil
}

func shell(s ssh.Session) {
	code := 1
	defer func() { s.Exit(code) }()
	path, args := term.Shell()
	if line := s.RawCommand(); line != "" {
		args = oneCommand(line)
	}
	size, winch, isPty := s.Pty()
	if !isPty {
		cmd := exec.CommandContext(s.Context(), path, args...)
		cmd.Dir, cmd.Env = term.Home(), term.Env()
		cmd.Stdout, cmd.Stderr = s, s.Stderr()
		// Not cmd.Stdin = s: Wait would then hang until the client hangs up.
		in, err := cmd.StdinPipe()
		if err == nil {
			err = cmd.Start()
		}
		if err != nil {
			io.WriteString(s.Stderr(), err.Error()+"\n")
			return
		}
		go func() { io.Copy(in, s); in.Close() }()
		_ = cmd.Wait()
		code = cmd.ProcessState.ExitCode()
		return
	}
	p, err := pty.New()
	if err != nil {
		io.WriteString(s.Stderr(), err.Error()+"\n")
		return
	}
	_ = p.Resize(max(size.Window.Width, 20), max(size.Window.Height, 5))
	cmd := p.CommandContext(s.Context(), path, args...)
	cmd.Dir, cmd.Env = term.Home(), term.Env()
	if err := cmd.Start(); err != nil {
		p.Close()
		io.WriteString(s.Stderr(), err.Error()+"\n")
		return
	}
	go func() {
		for w := range winch {
			_ = p.Resize(max(w.Width, 20), max(w.Height, 5))
		}
	}()
	go io.Copy(p, s)
	out := make(chan struct{})
	go func() { io.Copy(s, p); close(out) }()
	_ = cmd.Wait()
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	time.Sleep(50 * time.Millisecond) // let the last output through
	p.Close()
	select {
	case <-out:
	case <-time.After(time.Second):
	}
}

func oneCommand(line string) []string {
	if runtime.GOOS == "windows" {
		return []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", line}
	}
	return []string{"-c", line}
}

func files(s ssh.Session) {
	srv, err := sftp.NewServer(s, sftp.WithServerWorkingDirectory(term.Home()))
	if err != nil {
		return
	}
	_ = srv.Serve()
	srv.Close()
}
