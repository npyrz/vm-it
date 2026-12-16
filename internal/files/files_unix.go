//go:build !windows

package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/shirou/gopsutil/v4/disk"
)

func hidden(info fs.FileInfo) bool { return strings.HasPrefix(info.Name(), ".") }

func crossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }

// drives is the root plus anything mounted where people plug disks in.
func drives() []string {
	out := []string{"/"}
	parts, err := disk.Partitions(false)
	if err != nil {
		return out
	}
	for _, p := range parts {
		for _, base := range []string{"/mnt/", "/media/", "/run/media/", "/Volumes/", "/srv/"} {
			if strings.HasPrefix(p.Mountpoint, base) && !slices.Contains(out, p.Mountpoint) {
				out = append(out, p.Mountpoint)
			}
		}
	}
	return out
}

func driveName(root string) string {
	if root == "/" {
		return "System"
	}
	return filepath.Base(root)
}

// evalLinks returns where path really leads.
func evalLinks(path string) (string, error) { return filepath.EvalSymlinks(path) }

// openRead opens a file without getting in anyone's way.
func openRead(path string) (*os.File, error) { return os.Open(path) }
