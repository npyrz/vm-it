package auth

import (
	"crypto/subtle"
	"errors"
	"slices"
	"strings"
	"time"
)

// agentPrefix makes a key easy to recognise if it ever turns up somewhere it
// shouldn't be.
const agentPrefix = "vmit-agent-"

// Agent is a key for a program, such as an AI agent, that may use a few tools
// at /mcp and nothing else.
//
// Agents are kept apart from Tokens on purpose. A token opens everything, and a
// version of vmit from before agents existed would take an agent in that list
// for one. It just ignores this list.
type Agent struct {
	ID      string    `json:"id"`
	Label   string    `json:"label"`
	Hash    string    `json:"hash,omitempty"`
	Folders []string  `json:"folders"`    // the only folders it can reach
	All     bool      `json:"allFolders"` // or everything vmit can; never assumed from an empty list
	Change  bool      `json:"change"`     // may change files
	Run     bool      `json:"run"`        // may run commands, which no folder or guard limits
	Created time.Time `json:"created"`
	Used    time.Time `json:"used,omitzero"` // zero until the first time
}

// AddAgent saves a, and returns the key to give to the agent. It's shown only
// this once.
func (s *Store) AddAgent(a Agent) (key string, _ Agent, err error) {
	a.Label = clip(a.Label, 80)
	if a.Label == "" {
		return "", a, errors.New("give it a name, so you can tell later whose key this is")
	}
	if a.Folders == nil {
		a.Folders = []string{}
	}
	key = agentPrefix + randomText(32)
	a.ID, a.Hash, a.Created, a.Used = randomHex(6), hashToken(key), s.now().UTC(), time.Time{}
	err = s.change(func(st *state) error {
		if st.Password == "" {
			return ErrNotSetUp
		}
		if slices.ContainsFunc(st.Agents, func(x Agent) bool { return strings.EqualFold(x.Label, a.Label) }) {
			return errors.New("there's already an agent with that name")
		}
		st.Agents = append(st.Agents, a)
		return nil
	})
	a.Hash = ""
	return key, a, err
}

// CheckAgent returns the agent a key belongs to.
func (s *Store) CheckAgent(key string) (Agent, bool) {
	if !strings.HasPrefix(key, agentPrefix) || len(key) > 128 {
		return Agent{}, false
	}
	want, now := hashToken(key), s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.load()
	for i := range s.st.Agents {
		a := &s.st.Agents[i]
		if subtle.ConstantTimeCompare([]byte(a.Hash), []byte(want)) != 1 {
			continue
		}
		if now.Sub(a.Used) > time.Hour { // roughly right is enough, as in Check
			a.Used = now
			_ = s.save()
		}
		out := *a
		out.Hash, out.Folders = "", slices.Clone(a.Folders)
		return out, true
	}
	return Agent{}, false
}

func (s *Store) Agents() []Agent {
	out := []Agent{}
	s.read(func(st state) {
		for _, a := range st.Agents {
			a.Hash, a.Folders = "", append([]string{}, a.Folders...)
			out = append(out, a)
		}
	})
	return out
}

// HasAgent reports whether an agent's key still works, by its ID.
func (s *Store) HasAgent(id string) (has bool) {
	s.read(func(st state) { has = slices.ContainsFunc(st.Agents, func(a Agent) bool { return a.ID == id }) })
	return has
}

func (s *Store) RemoveAgent(id string) error {
	return s.change(func(st *state) error {
		st.Agents = slices.DeleteFunc(st.Agents, func(a Agent) bool { return a.ID == id })
		return nil
	})
}
