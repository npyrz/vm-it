// Package files is the file manager behind the web UI.
//
// Every path from the outside goes through Manager.resolve, which is the one
// place that decides whether it may be touched. With no roots configured the
// file manager can reach whatever the account running vmit can reach, the same
// as the terminal. With roots configured it can't leave them, even through a
// symlink.
package files

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/guard"
)

var (
	ErrOutside  = errors.New("that path is outside the folders this machine shares")
	ErrRelative = errors.New("that isn't a full path")
	ErrName     = errors.New("that name can't be used for a file")
	ErrExists   = errors.New("something with that name is already there")
	ErrIntoSelf = errors.New("a folder can't go inside itself")
	ErrRoot     = errors.New("that's a top-level folder, so it can't be changed here")
	ErrChanged  = errors.New("the file changed on the machine since you opened it")
	ErrOwn      = errors.New("that folder holds this machine's keys and settings, so agents can't use it")
)

type Entry struct {
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	Dir      bool      `json:"dir"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	Link     bool      `json:"link,omitempty"`
	Hidden   bool      `json:"hidden,omitempty"`
	Guarded  bool      `json:"guarded,omitempty"`
}

type Listing struct {
	Path    string  `json:"path"`
	Parent  string  `json:"parent,omitempty"`
	Guarded bool    `json:"guarded"`
	Entries []Entry `json:"entries"`
	// Skipped counts entries that vanished or couldn't be read.
	Skipped int `json:"skipped,omitempty"`
}

type Place struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Kind  string `json:"kind"` // home, shared, drive, folder
	Total uint64 `json:"total,omitempty"`
	Free  uint64 `json:"free,omitempty"`
}

type Manager struct {
	cfg     *config.Store
	dataDir string
	*locks

	// Set on the narrower view that agents get.
	agent bool
	only  []string
}

type locks struct{ binMu, shareMu sync.Mutex }

func New(cfg *config.Store, dataDir string) *Manager {
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		abs = dataDir
	}
	return &Manager{cfg: cfg, dataDir: abs, locks: &locks{}}
}

// ForAgent is a view of the same files for a program that isn't trusted as much
// as a person. It can't leave folders, unless all is set, and it can never open
// or move vmit's own folder: whoever can change that can lift their own limits.
func (m *Manager) ForAgent(folders []string, all bool) *Manager {
	v := *m
	v.agent, v.only = true, slices.Clone(folders)
	if all {
		v.only = nil
	} else if v.only == nil {
		v.only = []string{}
	}
	return &v
}

// Folder checks that path is a folder that could be given to an agent.
func (m *Manager) Folder(path string) (string, error) {
	p, err := m.ForAgent(nil, true).resolve(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("that's a file, not a folder")
	}
	return p, nil
}

// resolve turns a path from a request into one that's safe to open.
func (m *Manager) resolve(path string) (string, error) {
	if strings.ContainsRune(path, 0) || !filepath.IsAbs(path) {
		return "", ErrRelative
	}
	clean := filepath.Clean(path)
	if runtime.GOOS == "windows" && strings.HasPrefix(clean, `\\`) {
		// UNC and device paths (\\server\x, \\?\, \\.\) can make Windows send
		// the account's credentials elsewhere or open raw devices.
		return "", ErrOutside
	}
	if strings.ContainsRune(clean[len(filepath.VolumeName(clean)):], ':') && runtime.GOOS == "windows" {
		// name:stream is another way to write a path, which no check expects.
		return "", ErrName
	}
	roots := m.cfg.Get().Files.Roots
	if len(roots) == 0 && !m.agent {
		return clean, nil
	}
	real, err := realPath(clean)
	if err != nil {
		return "", err
	}
	if len(roots) > 0 && !withinAny(roots, real) || m.only != nil && !withinAny(m.only, real) {
		return "", ErrOutside
	}
	if m.agent && (inside(clean, m.dataDir) || inside(real, realOr(m.dataDir))) {
		return "", ErrOwn
	}
	return clean, nil
}

// withinAny reports whether real is in one of the folders, going by where they
// really are.
func withinAny(folders []string, real string) bool {
	return slices.ContainsFunc(folders, func(f string) bool {
		rf, err := evalLinks(f)
		return err == nil && guard.Within(rf, real)
	})
}

// realOr is where path really leads, or path itself if that can't be told.
func realOr(path string) string {
	if real, err := realPath(path); err == nil {
		return real
	}
	return path
}

// realPath follows symlinks in as much of path as exists, so a new file inside
// a linked folder is judged by where it would really land.
func realPath(path string) (string, error) {
	real, err := evalLinks(path)
	if err == nil {
		return real, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	// A dangling symlink would create its target, so refuse to look past one.
	if info, lerr := os.Lstat(path); lerr == nil && info.Mode()&fs.ModeSymlink != 0 {
		return "", ErrOutside
	}
	parent := filepath.Dir(path)
	if parent == path {
		return "", err
	}
	pr, err := realPath(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(pr, filepath.Base(path)), nil
}

// writable resolves a path that's about to be changed or removed.
func (m *Manager) writable(path string) (string, error) {
	p, err := m.resolve(path)
	if err != nil {
		return "", err
	}
	if filepath.Dir(p) == p {
		return "", ErrRoot
	}
	for _, r := range slices.Concat(m.cfg.Get().Files.Roots, m.only) {
		if guard.Within(p, r) || m.agent && guard.Within(realOr(p), realOr(r)) {
			return "", ErrRoot
		}
	}
	// Moving a folder above vmit's own would put that one somewhere unwatched.
	if m.agent && (inside(m.dataDir, p) || inside(realOr(m.dataDir), realOr(p))) {
		return "", ErrOwn
	}
	if m.guarded(p, guard.Path) {
		return "", guard.ErrPath
	}
	return p, nil
}

// creatable resolves a path for something new, or a file's new contents.
func (m *Manager) creatable(path string) (string, error) {
	p, err := m.resolve(path)
	if err != nil {
		return "", err
	}
	if err := checkName(filepath.Base(p)); err != nil {
		return "", err
	}
	if m.guarded(p, guard.Contents) {
		return "", guard.ErrPath
	}
	return p, nil
}

// guarded checks both the path as written and where it really leads.
func (m *Manager) guarded(p string, check func(config.Guard, string) bool) bool {
	g := m.cfg.Get().Guard
	if len(g.Paths) == 0 {
		return false
	}
	if check(g, p) {
		return true
	}
	real, err := realPath(p)
	return err == nil && check(g, real)
}

func checkName(n string) error {
	if n == "" || n == "." || n == ".." || len(n) > 255 || strings.ContainsAny(n, "/\x00") {
		return ErrName
	}
	if runtime.GOOS == "windows" {
		if strings.ContainsAny(n, `<>:"\|?*`) || strings.TrimRight(n, " .") != n {
			return ErrName
		}
		for _, r := range n {
			if r < 32 {
				return ErrName
			}
		}
		base, _, _ := strings.Cut(strings.ToUpper(n), ".")
		if slices.Contains([]string{"CON", "PRN", "AUX", "NUL"}, base) ||
			(len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9') {
			return ErrName
		}
	}
	return nil
}

func (m *Manager) List(path string) (Listing, error) {
	p, err := m.resolve(path)
	if err != nil {
		return Listing{}, err
	}
	items, err := os.ReadDir(p)
	if err != nil {
		return Listing{}, err
	}
	g := m.cfg.Get().Guard
	out := Listing{Path: p, Guarded: m.guarded(p, guard.Contents), Entries: make([]Entry, 0, len(items))}
	if parent := filepath.Dir(p); parent != p {
		if _, err := m.resolve(parent); err == nil {
			out.Parent = parent
		}
	}
	for _, it := range items {
		full := filepath.Join(p, it.Name())
		info, err := it.Info()
		if err != nil {
			out.Skipped++
			continue
		}
		e := entry(full, info)
		if e.Link {
			if target, err := os.Stat(full); err == nil {
				e.Dir, e.Size = target.IsDir(), target.Size()
			}
		}
		if e.Dir {
			e.Size = 0
		}
		e.Guarded = guard.Contents(g, full)
		out.Entries = append(out.Entries, e)
	}
	return out, nil
}

func entry(full string, info fs.FileInfo) Entry {
	return Entry{
		Name: info.Name(), Path: full, Dir: info.IsDir(), Size: info.Size(),
		Modified: info.ModTime().UTC(), Hidden: hidden(info),
		Link: info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0,
	}
}

// Open returns a regular file for reading.
func (m *Manager) Open(path string) (*os.File, fs.FileInfo, error) {
	p, err := m.resolve(path)
	if err != nil {
		return nil, nil, err
	}
	return openRegular(p)
}

func openRegular(p string) (*os.File, fs.FileInfo, error) {
	// Check before opening: opening a named pipe would block for ever.
	info, err := os.Stat(p)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.New("that isn't a regular file")
	}
	f, err := openRead(p)
	return f, info, err
}

// Save streams r into path. The data lands in a temporary file first, so a
// dropped connection never leaves half an upload under the real name.
// If unless is set, the save is refused when the file has changed since then.
func (m *Manager) Save(path string, r io.Reader, overwrite bool, unless time.Time) (Entry, error) {
	p, err := m.creatable(path)
	if err != nil {
		return Entry{}, err
	}
	mode := fs.FileMode(0o644)
	// Write through a symlink instead of replacing it with a plain file.
	if real, err := evalLinks(p); err == nil {
		p = real
	}
	if old, err := os.Stat(p); err == nil {
		switch {
		case old.IsDir() || !overwrite:
			return Entry{}, ErrExists
		case !unless.IsZero() && !old.ModTime().Truncate(time.Millisecond).Equal(unless.Truncate(time.Millisecond)):
			return Entry{}, ErrChanged
		}
		mode = old.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".vmit-upload-*")
	if err != nil {
		return Entry{}, err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return Entry{}, err
	}
	if err := tmp.Close(); err != nil {
		return Entry{}, err
	}
	// CreateTemp makes private files; give this one the mode it should have.
	os.Chmod(tmp.Name(), mode)
	if !overwrite {
		if _, err := os.Lstat(p); err == nil {
			return Entry{}, ErrExists
		}
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		return Entry{}, err
	}
	info, err := os.Stat(p)
	if err != nil {
		return Entry{}, err
	}
	return entry(p, info), nil
}

func (m *Manager) Mkdir(path string) error {
	p, err := m.creatable(path)
	if err != nil {
		return err
	}
	if err := os.Mkdir(p, 0o755); errors.Is(err, fs.ErrExist) {
		return ErrExists
	} else {
		return err
	}
}

// Move renames from to to, copying when they're on different disks.
func (m *Manager) Move(from, to string) error {
	src, err := m.writable(from)
	if err != nil {
		return err
	}
	dst, err := m.creatable(to)
	if err != nil {
		return err
	}
	if src == dst {
		return nil
	}
	if err := checkTarget(src, dst); err != nil {
		return err
	}
	return moveTree(src, dst)
}

func (m *Manager) Copy(from, to string) error {
	src, err := m.resolve(from)
	if err != nil {
		return err
	}
	dst, err := m.creatable(to)
	if err != nil {
		return err
	}
	if err := checkTarget(src, dst); err != nil {
		return err
	}
	if err := copyTree(src, dst); err != nil {
		os.RemoveAll(dst)
		return err
	}
	return nil
}

// Delete removes something for good. The UI uses Trash unless asked not to.
func (m *Manager) Delete(path string) error {
	p, err := m.writable(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(p); err != nil {
		return err
	}
	return os.RemoveAll(p)
}

func checkTarget(src, dst string) error {
	si, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if si.IsDir() && src != dst && guard.Within(src, dst) && !strings.EqualFold(src, dst) {
		return ErrIntoSelf
	}
	if di, err := os.Lstat(dst); err == nil && !os.SameFile(si, di) {
		return ErrExists // a change of upper/lower case is the same file, and fine
	} else if err == nil && src == dst {
		return ErrExists
	}
	return nil
}

func moveTree(src, dst string) error {
	err := os.Rename(src, dst)
	if err == nil || !crossDevice(err) {
		return err
	}
	if err := copyTree(src, dst); err != nil {
		os.RemoveAll(dst)
		return err
	}
	return os.RemoveAll(src)
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(to, info.Mode().Perm()|0o700)
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(target, to)
		case !info.Mode().IsRegular():
			return nil // sockets, pipes and devices have nothing to copy
		}
		return copyFile(p, to, info)
	})
}

func copyFile(src, dst string, info fs.FileInfo) error {
	in, err := openRead(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}

// Zip writes the given files and folders to w as one archive. Links are left
// out, because following them could pull in files from somewhere else.
func (m *Manager) Zip(w io.Writer, paths []string) error {
	z := zip.NewWriter(w)
	used := map[string]bool{}
	for _, path := range paths {
		p, err := m.resolve(path)
		if err != nil {
			return err
		}
		base := filepath.Base(p)
		if filepath.Dir(p) == p {
			base = "drive"
		}
		for i, name := 2, base; used[base]; i++ {
			base = fmt.Sprintf("%s (%d)", name, i)
		}
		used[base] = true
		if err := zipTree(z, p, base); err != nil {
			return err
		}
	}
	return z.Close()
}

func zipTree(z *zip.Writer, root, base string) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && p != root {
				return nil // unreadable: leave it out, keep going
			}
			return err
		}
		info, err := d.Info()
		if err != nil || (!d.IsDir() && !info.Mode().IsRegular()) {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		h, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		h.Name = filepath.ToSlash(filepath.Join(base, rel))
		if d.IsDir() {
			h.Name += "/"
			_, err := z.CreateHeader(h)
			return err
		}
		f, err := openRead(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		h.Method = zip.Deflate
		out, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, f)
		return err
	})
}

// Check reports whether a path exists and may be read here.
func (m *Manager) Check(path string) error {
	p, err := m.resolve(path)
	if err != nil {
		return err
	}
	_, err = os.Stat(p)
	return err
}
