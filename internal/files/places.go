package files

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/npyrz/vm-it/internal/guard"
)

func inside(path, root string) bool { return guard.Within(root, path) }

// Places is the sidebar: where a person is likely to want to start.
func (m *Manager) Places() []Place {
	cfg := m.cfg.Get()
	out := []Place{}
	if m.only != nil {
		for _, f := range m.only {
			if _, err := m.resolve(f); err == nil {
				out = append(out, Place{Name: filepath.Base(f), Path: f, Kind: "folder"})
			}
		}
		return out
	}
	if len(cfg.Files.Roots) == 0 {
		if home, err := os.UserHomeDir(); err == nil {
			out = append(out, Place{Name: "Home", Path: home, Kind: "home"})
		}
	}
	if cfg.Files.Shared != "" {
		if _, err := m.resolve(cfg.Files.Shared); err == nil {
			out = append(out, Place{Name: "Shared", Path: cfg.Files.Shared, Kind: "shared"})
		}
	}
	if len(cfg.Files.Roots) > 0 {
		for _, r := range cfg.Files.Roots {
			if r != cfg.Files.Shared {
				out = append(out, Place{Name: filepath.Base(r), Path: r, Kind: "folder"})
			}
		}
		return out
	}
	for _, d := range drives() {
		p := Place{Name: driveName(d), Path: d, Kind: "drive"}
		if u, err := disk.Usage(d); err == nil {
			p.Total, p.Free = u.Total, u.Free
		}
		out = append(out, p)
	}
	return slices.Clip(out)
}
