// Package guard is the seatbelt for machines that already have a job to do.
package guard

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/npyrz/vm-it/internal/config"
)

var (
	ErrPower   = errors.New("power controls are guarded on this machine")
	ErrProcess = errors.New("that process is guarded on this machine")
	ErrPath    = errors.New("that folder is guarded, so it's read-only here")
)

// Process reports whether a process name is on the guard list.
func Process(g config.Guard, name string) bool {
	for _, p := range g.Processes {
		if sameName(p, name) {
			return true
		}
	}
	return false
}

// Path reports whether changing path would touch a guarded folder: path is
// inside one, is one, or contains one (deleting a parent deletes the child).
func Path(g config.Guard, path string) bool {
	for _, p := range g.Paths {
		if Within(p, path) || Within(path, p) {
			return true
		}
	}
	return false
}

// Contents reports whether path is a guarded folder or inside one. Adding a new
// file next to a guarded folder is fine, so creating things uses this check.
func Contents(g config.Guard, path string) bool {
	for _, p := range g.Paths {
		if Within(p, path) {
			return true
		}
	}
	return false
}

// Within reports whether path is root itself or somewhere below it. Both must
// be clean absolute paths.
func Within(root, path string) bool {
	root, path = fold(filepath.Clean(root)), fold(filepath.Clean(path))
	if root == path {
		return true
	}
	sep := string(filepath.Separator)
	if !strings.HasSuffix(root, sep) {
		root += sep
	}
	return strings.HasPrefix(path, root)
}

func sameName(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	return strings.TrimSuffix(a, ".exe") == strings.TrimSuffix(b, ".exe")
}

// Windows and macOS treat Photos and photos as the same folder.
func fold(p string) string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(p)
	}
	return p
}
