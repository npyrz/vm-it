package hub

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/zalando/go-keyring"

	"github.com/npyrz/vm-it/internal/config"
)

// Machine is one entry in the app's list.
type Machine struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	URL         string   `json:"url"`
	MACs        []string `json:"macs"`
	Fingerprint string   `json:"fingerprint,omitempty"` // of its own certificate, when it uses one
}

// store keeps the list in machines.json. Each machine's key goes into the
// system's keychain, or into keys.json when there isn't one.
type store struct {
	dir      string
	keychain bool

	mu   sync.Mutex
	list []Machine
	keys map[string]string // read once, so the keychain isn't asked on every request
}

const service = "vm-it"

func openStore(dir string, keychain bool) (*store, error) {
	s := &store{dir: dir, keychain: keychain, keys: map[string]string{}}
	return s, s.load()
}

func readJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

func (s *store) listPath() string { return filepath.Join(s.dir, "machines.json") }
func (s *store) keyPath() string  { return filepath.Join(s.dir, "keys.json") }

// load reads the list again, in case a second window changed it.
func (s *store) load() error {
	var list []Machine
	if err := readJSON(s.listPath(), &list); err != nil {
		return err
	}
	s.list = list
	return nil
}

func (s *store) save() error {
	raw, err := json.MarshalIndent(s.list, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteFile(s.listPath(), append(raw, '\n'))
}

func (s *store) all() []Machine {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	out := make([]Machine, len(s.list))
	for i, m := range s.list {
		if m.MACs == nil {
			m.MACs = []string{}
		}
		out[i] = m
	}
	return out
}

func (s *store) get(id string) (Machine, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, again := range []bool{false, true} {
		if again {
			s.load()
		}
		if i := slices.IndexFunc(s.list, func(m Machine) bool { return m.ID == id }); i >= 0 {
			return s.list[i], true
		}
	}
	return Machine{}, false
}

// add saves a machine and its key. If that address was already in the list it
// takes the old entry's place, and the old entry and key come back.
func (s *store) add(m Machine, token string) (old Machine, oldToken string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return old, "", err
	}
	m.ID = newID()
	i := slices.IndexFunc(s.list, func(x Machine) bool { return x.URL == m.URL })
	if i >= 0 {
		old = s.list[i]
		oldToken = s.key(old.ID)
	}
	if err := s.setKey(m.ID, token); err != nil {
		return old, "", err
	}
	if i >= 0 {
		s.list[i] = m
		s.dropKey(old.ID)
	} else {
		s.list = append(s.list, m)
	}
	return old, oldToken, s.save()
}

func (s *store) remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return err
	}
	s.list = slices.DeleteFunc(s.list, func(m Machine) bool { return m.ID == id })
	s.dropKey(id)
	return s.save()
}

func (s *store) refresh(id, name string, macs []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.load() != nil {
		return
	}
	for i := range s.list {
		if s.list[i].ID == id {
			s.list[i].Name = name
			if len(macs) > 0 {
				s.list[i].MACs = macs
			}
			s.save()
		}
	}
}

func (s *store) token(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.key(id)
}

func (s *store) key(id string) string {
	if k, found := s.keys[id]; found {
		return k
	}
	if s.keychain {
		if k, err := keyring.Get(service, id); err == nil {
			s.keys[id] = k
			return k
		}
	}
	file := map[string]string{}
	readJSON(s.keyPath(), &file)
	if k, found := file[id]; found {
		s.keys[id] = k
		return k
	}
	return ""
}

func (s *store) setKey(id, k string) error {
	s.keys[id] = k
	if s.keychain && keyring.Set(service, id, k) == nil {
		return nil
	}
	file := map[string]string{}
	if err := readJSON(s.keyPath(), &file); err != nil {
		return err
	}
	file[id] = k
	raw, err := json.Marshal(file)
	if err != nil {
		return err
	}
	return config.WriteFile(s.keyPath(), raw) // readable by this account only
}

func (s *store) dropKey(id string) {
	delete(s.keys, id)
	if s.keychain {
		keyring.Delete(service, id)
	}
	file := map[string]string{}
	if readJSON(s.keyPath(), &file) != nil || file[id] == "" {
		return
	}
	delete(file, id)
	if raw, err := json.Marshal(file); err == nil {
		config.WriteFile(s.keyPath(), raw)
	}
}
