//go:build !windows

package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/npyrz/vm-it/internal/service"
)

// serviceData is the installed service's settings folder, when root is asking.
func serviceData() (string, bool) {
	if os.Geteuid() != 0 || !service.Installed() {
		return "", false
	}
	d, err := service.DataFor("")
	return d, err == nil
}

func installData(user string) (string, error) {
	if os.Geteuid() != 0 {
		return "", service.ErrNeedAdmin
	}
	return service.DataFor(user)
}

// handOver gives files root just made to the account vmit runs as: whoever
// owns the nearest folder above that root doesn't own.
func handOver(dir, _ string) error {
	if os.Geteuid() != 0 {
		return nil
	}
	uid, gid, top := 0, 0, dir
	for p := dir; p != filepath.Dir(p); p = filepath.Dir(p) {
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		if st, isStat := info.Sys().(*syscall.Stat_t); isStat && st.Uid != 0 {
			uid, gid = int(st.Uid), int(st.Gid)
			break
		}
		top = p
	}
	if uid == 0 {
		return nil
	}
	return filepath.WalkDir(top, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Lchown(p, uid, gid)
	})
}
