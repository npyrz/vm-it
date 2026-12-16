// Package config loads and saves the settings a person is expected to edit.
// Secrets (password hash, tokens) live in a separate state file owned by the
// auth package, so config.json is safe to read out loud or paste in an issue.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

const (
	DefaultPort    = 8420
	DefaultSSHPort = 2222
)

// Listen scopes. Anything else in Config.Listen is treated as a literal IP.
const (
	ListenLocal     = "local"     // loopback only
	ListenTailscale = "tailscale" // the Tailscale interface, when there is one
	ListenLAN       = "lan"       // private home-network addresses, over HTTPS
)

type SSH struct {
	Enabled bool `json:"enabled"`
	Port    int  `json:"port"`
}

type Files struct {
	// Roots limits the file manager to these folders. Empty means everything
	// the account running vmit can already reach.
	Roots []string `json:"roots"`
	// Shared is the folder shown as "Shared" in the sidebar.
	Shared string `json:"shared"`
}

// Guard is a seatbelt for machines that already have a job to do. It stops the
// app from killing, editing or powering off something important by accident.
// It is not a security boundary: a shell can still do anything the account can.
type Guard struct {
	Power     bool     `json:"power"`     // true blocks restart, shutdown and sleep
	Processes []string `json:"processes"` // process names that cannot be ended
	Paths     []string `json:"paths"`     // folders the file manager treats as read-only
}

type Config struct {
	Name      string   `json:"name"`
	Port      int      `json:"port"`
	Listen    []string `json:"listen"`
	Terminal  bool     `json:"terminal"`
	SSH       SSH      `json:"ssh"`
	Files     Files    `json:"files"`
	Guard     Guard    `json:"guard"`
	KeepAwake bool     `json:"keepAwake"`
}

func Default() Config {
	return Config{
		Port:     DefaultPort,
		Listen:   []string{ListenLocal, ListenTailscale},
		Terminal: true,
		SSH:      SSH{Enabled: true, Port: DefaultSSHPort},
	}
}

// DisplayName is the configured name, or the hostname when none is set.
func (c Config) DisplayName() string {
	if c.Name != "" {
		return c.Name
	}
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "this machine"
	}
	return strings.TrimSuffix(h, ".local")
}

func (c Config) Validate() error {
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("port %d is not between 1 and 65535", c.Port)
	}
	if c.SSH.Enabled {
		if c.SSH.Port < 1 || c.SSH.Port > 65535 {
			return fmt.Errorf("ssh.port %d is not between 1 and 65535", c.SSH.Port)
		}
		if c.SSH.Port == c.Port {
			return errors.New("port and ssh.port must be different")
		}
	}
	if len(c.Listen) == 0 {
		return errors.New(`listen is empty; use ["local"] to keep vmit on this machine only`)
	}
	for _, p := range slices.Concat(c.Files.Roots, c.Guard.Paths) {
		if !filepath.IsAbs(p) {
			return fmt.Errorf("%q must be a full path", p)
		}
	}
	return nil
}

// Store is the config file plus the copy in memory.
type Store struct {
	mu   sync.RWMutex
	path string
	cur  Config
}

// Open reads config.json from dir, writing a default one on first run.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "config.json"), cur: Default()}
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, s.write(s.cur)
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.cur); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %w", s.path, err)
	}
	if err := s.cur.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", s.path, err)
	}
	return s, nil
}

func (s *Store) Path() string { return s.path }

func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c := s.cur
	c.Listen = slices.Clone(c.Listen)
	c.Files.Roots = slices.Clone(c.Files.Roots)
	c.Guard.Processes = slices.Clone(c.Guard.Processes)
	c.Guard.Paths = slices.Clone(c.Guard.Paths)
	return c
}

// Update applies fn to a copy, validates it, saves it, then swaps it in.
func (s *Store) Update(fn func(*Config)) error {
	next := s.Get()
	fn(&next)
	if err := next.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.write(next); err != nil {
		return err
	}
	s.cur = next
	return nil
}

func (s *Store) write(c Config) error {
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(s.path, append(raw, '\n'))
}

// WriteFile replaces path in one step, so a power cut can't leave half a file.
// The result is readable only by the current user.
func WriteFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".vmit-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// DefaultDir is where vmit keeps its settings unless --data says otherwise.
func DefaultDir() string {
	if d := os.Getenv("VMIT_DATA"); d != "" {
		return d
	}
	if runtime.GOOS == "windows" {
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "vmit")
		}
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "vmit")
	}
	return "vmit-data"
}
