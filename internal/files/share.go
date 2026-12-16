package files

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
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

// Share is a link that lets someone download one file or folder without
// signing in. It works only for people who can already reach this machine.
type Share struct {
	ID        string    `json:"id"`
	Key       string    `json:"key"` // the secret part of the link
	Path      string    `json:"path"`
	Name      string    `json:"name"`
	Dir       bool      `json:"dir"`
	Size      int64     `json:"size"`
	Created   time.Time `json:"created"`
	Expires   time.Time `json:"expires,omitzero"`
	Limit     int       `json:"limit"` // 0 means no limit
	Downloads int       `json:"downloads"`
}

var ErrNoShare = errors.New("this link has expired or was turned off")

func (m *Manager) sharesPath() string { return filepath.Join(m.dataDir, "shares.json") }

func (s Share) live(now time.Time) bool {
	return (s.Expires.IsZero() || now.Before(s.Expires)) && (s.Limit == 0 || s.Downloads < s.Limit)
}

func (m *Manager) loadShares() ([]Share, error) {
	raw, err := os.ReadFile(m.sharesPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Share
	return out, json.Unmarshal(raw, &out)
}

func (m *Manager) saveShares(list []Share) error {
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteFile(m.sharesPath(), raw)
}

func (m *Manager) Share(path string, life time.Duration, limit int) (Share, error) {
	p, err := m.resolve(path)
	if err != nil {
		return Share{}, err
	}
	// Never hand out vmit's own folder: it holds the password hash and keys.
	if inside(p, m.dataDir) || inside(m.dataDir, p) {
		return Share{}, errors.New("that folder holds this machine's keys, so it can't be shared")
	}
	info, err := os.Stat(p)
	if err != nil {
		return Share{}, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return Share{}, errors.New("only files and folders can be shared")
	}
	key := make([]byte, 18)
	rand.Read(key)
	s := Share{Key: base64.RawURLEncoding.EncodeToString(key), Path: p, Name: filepath.Base(p), Dir: info.IsDir(), Created: time.Now().UTC(), Limit: max(limit, 0)}
	sum := sha256.Sum256([]byte(s.Key))
	s.ID = hex.EncodeToString(sum[:6])
	if !s.Dir {
		s.Size = info.Size()
	}
	if life > 0 {
		s.Expires = s.Created.Add(life)
	}
	m.shareMu.Lock()
	defer m.shareMu.Unlock()
	list, err := m.loadShares()
	if err != nil {
		return Share{}, err
	}
	return s, m.saveShares(append(list, s))
}

func (m *Manager) Shares() ([]Share, error) {
	m.shareMu.Lock()
	defer m.shareMu.Unlock()
	list, err := m.loadShares()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	list = slices.DeleteFunc(list, func(s Share) bool { return !s.live(now) })
	slices.SortFunc(list, func(a, b Share) int { return b.Created.Compare(a.Created) })
	if list == nil {
		list = []Share{}
	}
	return list, nil
}

func (m *Manager) Unshare(id string) error {
	m.shareMu.Lock()
	defer m.shareMu.Unlock()
	list, err := m.loadShares()
	if err != nil {
		return err
	}
	return m.saveShares(slices.DeleteFunc(list, func(s Share) bool { return s.ID == id }))
}

// Shared looks a link up. With count set it also uses up one download.
func (m *Manager) Shared(key string, count bool) (Share, error) {
	m.shareMu.Lock()
	defer m.shareMu.Unlock()
	list, err := m.loadShares()
	if err != nil {
		return Share{}, err
	}
	now := time.Now()
	for i := range list {
		s := &list[i]
		if subtle.ConstantTimeCompare([]byte(s.Key), []byte(key)) != 1 {
			continue
		}
		if !s.live(now) {
			break
		}
		// The roots may have been tightened since the link was made.
		if _, err := m.resolve(s.Path); err != nil {
			break
		}
		if _, err := os.Stat(s.Path); err != nil {
			break
		}
		if count {
			s.Downloads++
			if err := m.saveShares(list); err != nil {
				return Share{}, err
			}
		}
		return *s, nil
	}
	return Share{}, ErrNoShare
}
