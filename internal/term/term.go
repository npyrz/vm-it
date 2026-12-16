// Package term runs shells that outlive the browser tab showing them. Close the
// laptop lid on your side, open your phone, and the same shell is still there.
package term

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/aymanbagabas/go-pty"
)

const (
	MaxSessions = 12
	scrollback  = 256 << 10
	// A shell nobody is watching is closed after this long.
	idleLimit = 12 * time.Hour
)

var (
	ErrTooMany = errors.New("too many shells are open on this machine; close one first")
	ErrGone    = errors.New("that shell has ended")
)

// Viewer receives a shell's output. Both calls must return quickly.
type Viewer interface {
	Output([]byte)
	Ended(code int)
}

type Info struct {
	ID      string    `json:"id"`
	Shell   string    `json:"shell"`
	Started time.Time `json:"started"`
	Viewers int       `json:"viewers"`
}

type Session struct {
	Info
	mgr  *Manager
	pty  pty.Pty
	cmd  *pty.Cmd
	mu   sync.Mutex
	buf  []byte
	view []Viewer
	left time.Time // when the last viewer went away
	done bool
	code int
}

type Manager struct {
	mu   sync.Mutex
	byID map[string]*Session
}

func NewManager() *Manager {
	m := &Manager{byID: map[string]*Session{}}
	go func() {
		for range time.Tick(5 * time.Minute) {
			m.closeIdle(time.Now())
		}
	}()
	return m
}

// Shell picks the shell a person would expect on this machine.
func Shell() (path string, args []string) {
	if runtime.GOOS == "windows" {
		for _, name := range []string{"pwsh.exe", "powershell.exe"} {
			if p, err := exec.LookPath(name); err == nil {
				return p, []string{"-NoLogo"}
			}
		}
		return os.Getenv("ComSpec"), nil
	}
	if p := os.Getenv("SHELL"); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p, []string{"-l"}
		}
	}
	for _, name := range []string{"zsh", "bash", "sh"} {
		if runtime.GOOS != "darwin" && name == "zsh" {
			continue
		}
		if p, err := exec.LookPath(name); err == nil {
			return p, []string{"-l"}
		}
	}
	return "/bin/sh", nil
}

// Env is the environment shells start with, minus vmit's own settings.
func Env() []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool { return len(kv) > 5 && kv[:5] == "VMIT_" })
	if runtime.GOOS != "windows" {
		env = slices.DeleteFunc(env, func(kv string) bool { return len(kv) > 5 && kv[:5] == "TERM=" })
		env = append(env, "TERM=xterm-256color", "COLORTERM=truecolor")
		if os.Getenv("LANG") == "" {
			env = append(env, "LANG=C.UTF-8")
		}
	}
	return env
}

func Home() string {
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return os.TempDir()
}

func (m *Manager) Start(cols, rows int) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.byID) >= MaxSessions {
		return nil, ErrTooMany
	}
	p, err := pty.New()
	if err != nil {
		return nil, err
	}
	cols, rows = clamp(cols, rows)
	_ = p.Resize(cols, rows)
	// go-pty looks for relative names inside Dir, so Shell returns full paths.
	shell, args := Shell()
	cmd := p.Command(shell, args...)
	cmd.Dir, cmd.Env = Home(), Env()
	if err := cmd.Start(); err != nil {
		p.Close()
		return nil, err
	}
	id := make([]byte, 8)
	rand.Read(id)
	s := &Session{
		Info: Info{ID: hex.EncodeToString(id), Shell: shellName(shell), Started: time.Now().UTC()},
		mgr:  m, pty: p, cmd: cmd, left: time.Now(),
	}
	m.byID[s.ID] = s
	go s.pump()
	go s.wait()
	return s, nil
}

func (m *Manager) Get(id string) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.byID[id]; s != nil {
		return s, nil
	}
	return nil, ErrGone
}

func (m *Manager) List() []Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Info, 0, len(m.byID))
	for _, s := range m.byID {
		s.mu.Lock()
		i := s.Info
		i.Viewers = len(s.view)
		s.mu.Unlock()
		out = append(out, i)
	}
	slices.SortFunc(out, func(a, b Info) int { return a.Started.Compare(b.Started) })
	return out
}

func (m *Manager) CloseAll() {
	for _, i := range m.List() {
		if s, err := m.Get(i.ID); err == nil {
			s.Close()
		}
	}
}

func (m *Manager) closeIdle(now time.Time) {
	for _, i := range m.List() {
		s, err := m.Get(i.ID)
		if err != nil {
			continue
		}
		s.mu.Lock()
		idle := len(s.view) == 0 && now.Sub(s.left) > idleLimit
		s.mu.Unlock()
		if idle {
			s.Close()
		}
	}
}

func (s *Session) pump() {
	b := make([]byte, 32<<10)
	for {
		n, err := s.pty.Read(b)
		if n > 0 {
			chunk := slices.Clone(b[:n])
			s.mu.Lock()
			s.buf = append(s.buf, chunk...)
			if over := len(s.buf) - scrollback; over > 0 {
				s.buf = slices.Clone(s.buf[over:])
			}
			for _, v := range s.view {
				v.Output(chunk)
			}
			s.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (s *Session) wait() {
	_ = s.cmd.Wait()
	code := -1
	if s.cmd.ProcessState != nil {
		code = s.cmd.ProcessState.ExitCode()
	}
	time.Sleep(50 * time.Millisecond) // let the last output through
	s.pty.Close()
	s.mgr.mu.Lock()
	delete(s.mgr.byID, s.ID)
	s.mgr.mu.Unlock()
	s.mu.Lock()
	s.done, s.code = true, code
	view := s.view
	s.view = nil
	s.mu.Unlock()
	for _, v := range view {
		v.Ended(code)
	}
}

// Attach replays what's on screen to v, then keeps sending it output. The
// returned function stops that.
func (s *Session) Attach(v Viewer) (detach func(), err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return nil, ErrGone
	}
	if len(s.buf) > 0 {
		v.Output(slices.Clone(s.buf))
	}
	s.view = append(s.view, v)
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.view = slices.DeleteFunc(s.view, func(x Viewer) bool { return x == v })
		s.left = time.Now()
	}, nil
}

func (s *Session) Write(b []byte) error {
	_, err := s.pty.Write(b)
	return err
}

func (s *Session) Resize(cols, rows int) {
	cols, rows = clamp(cols, rows)
	_ = s.pty.Resize(cols, rows)
}

// Close ends the shell.
func (s *Session) Close() {
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
}

func clamp(cols, rows int) (int, int) {
	return min(max(cols, 20), 500), min(max(rows, 5), 300)
}

func shellName(path string) string {
	base := filepath.Base(path)
	return base[:len(base)-len(filepath.Ext(base))]
}
