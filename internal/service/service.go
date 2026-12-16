// Package service keeps vmit running in the background, starting at boot,
// before anyone signs in. It always runs as an ordinary account, not as the
// system's all-powerful one, so the shell it offers is that account's shell.
package service

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Name is the scheduled task, systemd unit and launchd label.
const Name = "vmit"

type Options struct {
	Data string // settings folder
	User string // account to run as; empty means whoever is installing
	LAN  bool   // open the firewall to the home network as well as Tailscale
	Port int
	SSH  int // 0 when the built-in SSH server is off
	// Firewall adds a Windows Firewall rule. Other systems are left alone.
	Firewall bool
}

var ErrNeedAdmin = errors.New(needAdmin)

// PreviousPath is where an update keeps the version it replaced until the new
// one has been seen running. Only Windows needs it: see Blocked.
func PreviousPath() string { return BinaryPath() + ".old" }

// Restore goes back to the version an update replaced, and starts it.
func Restore() error {
	if err := os.Rename(PreviousPath(), BinaryPath()); err != nil {
		return err
	}
	return Start()
}

// copyBinary puts this program at to, replacing an older version.
func copyBinary(to string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return err
	}
	if a, err := os.Stat(self); err == nil {
		if b, err := os.Stat(to); err == nil && os.SameFile(a, b) {
			return nil // already running from there
		}
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return copyFile(self, to)
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := to + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	// The old copy can stay locked for a moment after it stops.
	for range 40 {
		if err = os.Rename(tmp, to); err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("couldn't replace %s: %w", to, err)
}
