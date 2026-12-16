package files

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/npyrz/vm-it/internal/config"
)

// Binned is something in the recycle bin.
type Binned struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	From    string    `json:"from"`
	Dir     bool      `json:"dir"`
	Size    int64     `json:"size"`
	Deleted time.Time `json:"deleted"`
}

var ErrNotInBin = errors.New("that isn't in the bin any more")

func (m *Manager) binDir() string { return filepath.Join(m.dataDir, "bin") }

// Trash moves something into vmit's own recycle bin.
func (m *Manager) Trash(path string) (Binned, error) {
	p, err := m.writable(path)
	if err != nil {
		return Binned{}, err
	}
	info, err := os.Lstat(p)
	if err != nil {
		return Binned{}, err
	}
	if inside(p, m.dataDir) || inside(m.dataDir, p) {
		return Binned{}, errors.New("vmit needs that folder to run")
	}
	id := make([]byte, 8)
	rand.Read(id)
	b := Binned{ID: hex.EncodeToString(id), Name: filepath.Base(p), From: p, Dir: info.IsDir(), Deleted: time.Now().UTC()}
	if !b.Dir {
		b.Size = info.Size()
	}
	m.binMu.Lock()
	defer m.binMu.Unlock()
	dir := filepath.Join(m.binDir(), b.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Binned{}, err
	}
	raw, _ := json.Marshal(b)
	if err := config.WriteFile(filepath.Join(dir, "info.json"), raw); err != nil {
		os.RemoveAll(dir)
		return Binned{}, err
	}
	if err := moveTree(p, filepath.Join(dir, "item")); err != nil {
		os.RemoveAll(dir)
		return Binned{}, err
	}
	return b, nil
}

func (m *Manager) Bin() ([]Binned, error) {
	m.binMu.Lock()
	defer m.binMu.Unlock()
	items, err := os.ReadDir(m.binDir())
	if errors.Is(err, fs.ErrNotExist) {
		return []Binned{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Binned{}
	for _, it := range items {
		if b, err := m.binned(it.Name()); err == nil {
			out = append(out, b)
		}
	}
	slices.SortFunc(out, func(a, b Binned) int { return b.Deleted.Compare(a.Deleted) })
	return out, nil
}

func (m *Manager) binned(id string) (b Binned, err error) {
	if raw, err := hex.DecodeString(id); err != nil || len(raw) != 8 {
		return b, ErrNotInBin
	}
	raw, err := os.ReadFile(filepath.Join(m.binDir(), id, "info.json"))
	if err != nil {
		return b, ErrNotInBin
	}
	if err := json.Unmarshal(raw, &b); err != nil || b.ID != id {
		return b, ErrNotInBin
	}
	return b, nil
}

// Restore puts something back where it came from.
func (m *Manager) Restore(id string) (Binned, error) {
	m.binMu.Lock()
	defer m.binMu.Unlock()
	b, err := m.binned(id)
	if err != nil {
		return b, err
	}
	to, err := m.creatable(b.From)
	if err != nil {
		return b, err
	}
	if _, err := os.Lstat(to); err == nil {
		return b, ErrExists
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return b, err
	}
	dir := filepath.Join(m.binDir(), id)
	if err := moveTree(filepath.Join(dir, "item"), to); err != nil {
		return b, err
	}
	return b, os.RemoveAll(dir)
}

// Purge removes one thing from the bin for good, or everything when id is "".
func (m *Manager) Purge(id string) error {
	m.binMu.Lock()
	defer m.binMu.Unlock()
	if id == "" {
		return os.RemoveAll(m.binDir())
	}
	if _, err := m.binned(id); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(m.binDir(), id))
}
