package server

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/npyrz/vm-it/internal/auth"
	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/sshd"
)

// settings changes what the web UI is allowed to change. Two things are left
// out on purpose: turning the terminal back on, and which folders can be
// reached. They limit what a signed-in browser can do, so a browser can't lift
// them; that takes someone on the machine itself, editing config.json.
func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name      *string
		Shared    *string
		SSH       *bool
		KeepAwake *bool
		LAN       *bool
		Guard     *config.Guard
	}
	if !take(w, r, &in) {
		return
	}
	if in.SSH != nil && !s.Cfg.Get().Terminal {
		fail(w, http.StatusForbidden, errNoShell)
		return
	}
	err := s.Cfg.Update(func(c *config.Config) {
		if in.Name != nil {
			c.Name = strings.TrimSpace(*in.Name)
			if runes := []rune(c.Name); len(runes) > 40 {
				c.Name = string(runes[:40])
			}
		}
		if in.Shared != nil {
			c.Files.Shared = strings.TrimSpace(*in.Shared)
			if c.Files.Shared != "" {
				c.Files.Shared = filepath.Clean(c.Files.Shared)
			}
		}
		if in.SSH != nil {
			c.SSH.Enabled = *in.SSH
		}
		if in.KeepAwake != nil {
			c.KeepAwake = *in.KeepAwake
		}
		if in.LAN != nil {
			c.Listen = slices.DeleteFunc(c.Listen, func(l string) bool { return l == config.ListenLAN })
			if *in.LAN {
				c.Listen = append(c.Listen, config.ListenLAN)
			}
		}
		if in.Guard != nil {
			c.Guard = *in.Guard
		}
	})
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.note(r, "changed settings", "")
	if s.Changed != nil {
		s.Changed()
	}
	s.me(w, r)
}

func (s *Server) password(w http.ResponseWriter, r *http.Request) {
	var in struct{ Old, New string }
	if !take(w, r, &in) || !s.guess(w, r, func() error { return s.Auth.CheckPassword(in.Old) }) {
		return
	}
	if err := s.Auth.SetPassword(in.New); err != nil {
		failed(w, err)
		return
	}
	s.note(r, "changed the password", "everyone else was signed out")
	s.startSession(w, r)
}

func (s *Server) tokens(w http.ResponseWriter, r *http.Request) {
	me, _ := r.Context().Value(ctxKey{}).(auth.Token)
	type row struct {
		auth.Token
		Me bool `json:"me"`
	}
	out := []row{}
	for _, t := range s.Auth.Tokens() {
		out = append(out, row{t, t.ID == me.ID})
	}
	send(w, out)
}

func (s *Server) revoke(w http.ResponseWriter, r *http.Request) {
	if err := s.Auth.Revoke(r.PathValue("id")); err != nil {
		failed(w, err)
		return
	}
	s.note(r, "signed out a device", "")
	send(w, ok)
}

func (s *Server) sshKeys(w http.ResponseWriter, _ *http.Request) {
	out := s.Auth.SSHKeys()
	if out == nil {
		out = []auth.SSHKey{}
	}
	send(w, out)
}

// addSSHKey asks for the password again: a key keeps working after its owner
// is signed out, so a borrowed browser shouldn't be enough to add one.
func (s *Server) addSSHKey(w http.ResponseWriter, r *http.Request) {
	var in struct{ Key, Label, Password string }
	if !take(w, r, &in) {
		return
	}
	if !s.Cfg.Get().Terminal {
		fail(w, http.StatusForbidden, errNoShell)
		return
	}
	key, comment, err := sshd.ParseKey(in.Key)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if !s.guess(w, r, func() error { return s.Auth.CheckPassword(in.Password) }) {
		return
	}
	label := strings.TrimSpace(in.Label)
	if label == "" {
		label = comment
	}
	if label == "" {
		label = "Unnamed key"
	}
	k, err := s.Auth.AddSSHKey(label, key)
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	s.note(r, "added an SSH key", k.Label)
	send(w, k)
}

func (s *Server) removeSSHKey(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("id") == "" {
		fail(w, http.StatusBadRequest, errors.New("which key?"))
		return
	}
	if err := s.Auth.RemoveSSHKey(r.PathValue("id")); err != nil {
		failed(w, err)
		return
	}
	s.note(r, "removed an SSH key", "")
	send(w, ok)
}

func (s *Server) agents(w http.ResponseWriter, _ *http.Request) { send(w, s.Auth.Agents()) }

// addAgent asks for the password again, for the same reason as addSSHKey.
func (s *Server) addAgent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Label, Password string
		Folders         []string
		AllFolders      bool
		Change, Run     bool
	}
	if !take(w, r, &in) {
		return
	}
	a, err := s.NewAgent(auth.Agent{Label: in.Label, Folders: in.Folders, All: in.AllFolders, Change: in.Change, Run: in.Run})
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if !s.guess(w, r, func() error { return s.Auth.CheckPassword(in.Password) }) {
		return
	}
	key, a, err := s.Auth.AddAgent(a)
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	s.note(r, "made a key for an agent", a.Label)
	send(w, map[string]any{"key": key, "agent": a})
}

// NewAgent checks what an agent would be allowed, before it gets a key.
func (s *Server) NewAgent(a auth.Agent) (auth.Agent, error) {
	if a.Run && !s.Cfg.Get().Terminal {
		return a, errNoShell
	}
	if a.All {
		a.Folders = nil
		return a, nil
	}
	if len(a.Folders) == 0 {
		return a, errors.New("pick at least one folder it may open")
	}
	for i, f := range a.Folders {
		p, err := s.Files.Folder(strings.TrimSpace(f))
		if err != nil {
			_, msg := explain(err)
			return a, fmt.Errorf("%s: %w", f, msg)
		}
		a.Folders[i] = p
	}
	return a, nil
}

func (s *Server) removeAgent(w http.ResponseWriter, r *http.Request) {
	if err := s.Auth.RemoveAgent(r.PathValue("id")); err != nil {
		failed(w, err)
		return
	}
	s.note(r, "took away an agent's key", "")
	send(w, ok)
}
