// Package auth decides who may use this machine. vmit hands out a shell, so
// there is no default password and no way to skip setup: the first person has
// to prove they can read the setup code on the device itself.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/npyrz/vm-it/internal/config"
)

const (
	MinPassword = 10
	maxPassword = 256
	sessionLife = 14 * 24 * time.Hour
)

// Token kinds.
const (
	KindSession = "session" // a browser that signed in; expires
	KindApp     = "app"     // the desktop app or a script; lives until revoked
)

var (
	ErrWrongPassword = errors.New("that password isn't right")
	ErrWrongCode     = errors.New("that setup code isn't right")
	ErrAlreadySetUp  = errors.New("this machine is already set up")
	ErrNotSetUp      = errors.New("this machine hasn't been set up yet")
	ErrWeakPassword  = fmt.Errorf("use at least %d characters", MinPassword)
	ErrLongPassword  = fmt.Errorf("use at most %d characters", maxPassword)
)

// Token is a credential as stored: the secret itself is never written down,
// only its hash.
type Token struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	Label   string    `json:"label"`
	Hash    string    `json:"hash"`
	Created time.Time `json:"created"`
	Used    time.Time `json:"used"`
	Expires time.Time `json:"expires,omitzero"`
}

// SSHKey is a public key allowed to sign in over SSH and SFTP.
type SSHKey struct {
	ID    string    `json:"id"`
	Label string    `json:"label"`
	Key   string    `json:"key"` // authorized_keys format, without the comment
	Added time.Time `json:"added"`
}

type state struct {
	Password  string   `json:"password,omitempty"`
	SetupCode string   `json:"setupCode,omitempty"`
	Tokens    []Token  `json:"tokens,omitempty"`
	SSHKeys   []SSHKey `json:"sshKeys,omitempty"`
	Agents    []Agent  `json:"agents,omitempty"`
}

// Store holds the secrets. It re-reads its file when another process changes
// it, so `vmit passwd` takes effect on a running server straight away.
type Store struct {
	mu   sync.Mutex
	path string
	st   state
	mod  time.Time
	size int64
	now  func() time.Time
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "state.json"), now: time.Now}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return nil, err
	}
	if s.st.Password == "" && s.st.SetupCode == "" {
		s.st.SetupCode = newSetupCode()
		if err := s.save(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) load() error {
	info, err := os.Stat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.ModTime().Equal(s.mod) && info.Size() == s.size {
		return nil
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	var st state
	if err := json.Unmarshal(raw, &st); err != nil {
		return fmt.Errorf("%s is damaged: %w", s.path, err)
	}
	s.st, s.mod, s.size = st, info.ModTime(), info.Size()
	return nil
}

func (s *Store) save() error {
	raw, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	if err := config.WriteFile(s.path, append(raw, '\n')); err != nil {
		return err
	}
	if info, err := os.Stat(s.path); err == nil {
		s.mod, s.size = info.ModTime(), info.Size()
	}
	return nil
}

// change runs fn on fresh state and saves the result.
func (s *Store) change(fn func(*state) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return err
	}
	if err := fn(&s.st); err != nil {
		return err
	}
	return s.save()
}

func (s *Store) read(fn func(state)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// A half-readable file must not lock the owner out mid-session; the copy
	// in memory stays in force until the file is good again.
	_ = s.load()
	fn(s.st)
}

// SetupCode returns the code for first-time setup, or "" once that's done.
func (s *Store) SetupCode() (code string) {
	s.read(func(st state) {
		if st.Password == "" {
			code = st.SetupCode
		}
	})
	return code
}

func (s *Store) NeedsSetup() (need bool) {
	s.read(func(st state) { need = st.Password == "" })
	return need
}

// Setup sets the first password. The code proves physical or shell access.
func (s *Store) Setup(code, password string) error {
	if err := checkPassword(password); err != nil {
		return err
	}
	hash := hashPassword(password)
	return s.change(func(st *state) error {
		if st.Password != "" {
			return ErrAlreadySetUp
		}
		if st.SetupCode == "" || subtle.ConstantTimeCompare([]byte(normalCode(code)), []byte(normalCode(st.SetupCode))) != 1 {
			return ErrWrongCode
		}
		st.Password, st.SetupCode = hash, ""
		return nil
	})
}

// SetPassword replaces the password and signs every browser, app and agent out.
func (s *Store) SetPassword(password string) error {
	if err := checkPassword(password); err != nil {
		return err
	}
	hash := hashPassword(password)
	return s.change(func(st *state) error {
		st.Password, st.SetupCode, st.Tokens, st.Agents = hash, "", nil, nil
		return nil
	})
}

func (s *Store) CheckPassword(password string) error {
	var hash string
	s.read(func(st state) { hash = st.Password })
	if hash == "" {
		return ErrNotSetUp
	}
	if len(password) > maxPassword || !verifyPassword(hash, password) {
		return ErrWrongPassword
	}
	return nil
}

// Issue creates a token and returns the secret, which is shown only this once.
func (s *Store) Issue(kind, label string) (secret string, tok Token, err error) {
	secret = randomText(32)
	now := s.now().UTC()
	tok = Token{ID: randomHex(6), Kind: kind, Label: clip(label, 80), Hash: hashToken(secret), Created: now, Used: now}
	if kind == KindSession {
		tok.Expires = now.Add(sessionLife)
	}
	err = s.change(func(st *state) error {
		st.Tokens = slices.DeleteFunc(st.Tokens, func(t Token) bool { return expired(t, now) })
		st.Tokens = append(st.Tokens, tok)
		return nil
	})
	return secret, tok, err
}

// Check returns the token a secret belongs to.
func (s *Store) Check(secret string) (Token, bool) {
	if secret == "" || len(secret) > 128 {
		return Token{}, false
	}
	want := hashToken(secret)
	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.load()
	for i := range s.st.Tokens {
		t := &s.st.Tokens[i]
		if subtle.ConstantTimeCompare([]byte(t.Hash), []byte(want)) != 1 {
			continue
		}
		if expired(*t, now) {
			return Token{}, false
		}
		// "Last used" only needs to be roughly right; writing it on every
		// request would wear out an old laptop's disk for nothing.
		if now.Sub(t.Used) > time.Hour {
			t.Used = now
			_ = s.save()
		}
		return *t, true
	}
	return Token{}, false
}

func (s *Store) Tokens() (out []Token) {
	now := s.now()
	s.read(func(st state) {
		for _, t := range st.Tokens {
			if !expired(t, now) {
				t.Hash = ""
				out = append(out, t)
			}
		}
	})
	return out
}

func (s *Store) Revoke(id string) error {
	return s.change(func(st *state) error {
		st.Tokens = slices.DeleteFunc(st.Tokens, func(t Token) bool { return t.ID == id })
		return nil
	})
}

func (s *Store) SSHKeys() (out []SSHKey) {
	s.read(func(st state) { out = slices.Clone(st.SSHKeys) })
	return out
}

func (s *Store) AddSSHKey(label, key string) (SSHKey, error) {
	k := SSHKey{ID: randomHex(6), Label: clip(label, 80), Key: key, Added: s.now().UTC()}
	err := s.change(func(st *state) error {
		for _, have := range st.SSHKeys {
			if have.Key == key {
				return errors.New("that key is already on the list")
			}
		}
		st.SSHKeys = append(st.SSHKeys, k)
		return nil
	})
	return k, err
}

func (s *Store) RemoveSSHKey(id string) error {
	return s.change(func(st *state) error {
		st.SSHKeys = slices.DeleteFunc(st.SSHKeys, func(k SSHKey) bool { return k.ID == id })
		return nil
	})
}

func expired(t Token, now time.Time) bool { return !t.Expires.IsZero() && now.After(t.Expires) }

func checkPassword(p string) error {
	switch {
	case len([]rune(p)) < MinPassword:
		return ErrWeakPassword
	case len(p) > maxPassword:
		return ErrLongPassword
	}
	return nil
}

// argon2id with OWASP's low-memory settings: strong, and still quick enough on
// a fifteen-year-old laptop.
const (
	argonTime   = 2
	argonMemory = 19 * 1024
	argonKey    = 32
)

func hashPassword(p string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	key := argon2.IDKey([]byte(p), salt, argonTime, argonMemory, 1, argonKey)
	b64 := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=1$%s$%s", argon2.Version, argonMemory, argonTime, b64(salt), b64(key))
}

func verifyPassword(hash, p string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var mem, iter uint32
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=1", &mem, &iter); err != nil || iter == 0 {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got := argon2.IDKey([]byte(p), salt, iter, mem, 1, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func hashToken(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func randomText(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Letters and digits that can't be mistaken for each other on an old screen.
const codeAlphabet = "ABCDEFGHJKMNPQRSTVWXYZ23456789"

func newSetupCode() string {
	var b strings.Builder
	for b.Len() < 14 {
		if b.Len() == 4 || b.Len() == 9 {
			b.WriteByte('-')
			continue
		}
		var r [1]byte
		rand.Read(r[:])
		// Skip values that would make some letters likelier than others.
		if int(r[0]) >= 256-256%len(codeAlphabet) {
			continue
		}
		b.WriteByte(codeAlphabet[int(r[0])%len(codeAlphabet)])
	}
	return b.String()
}

func normalCode(c string) string {
	return strings.NewReplacer("-", "", " ", "").Replace(strings.ToUpper(strings.TrimSpace(c)))
}

func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// Valid reports whether a token is still good, by its ID.
func (s *Store) Valid(id string) (valid bool) {
	now := s.now()
	s.read(func(st state) {
		valid = slices.ContainsFunc(st.Tokens, func(t Token) bool { return t.ID == id && !expired(t, now) })
	})
	return valid
}
