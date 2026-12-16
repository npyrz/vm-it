package files

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/guard"
)

// Anyone can make a junction, no admin needed, and Go's EvalSymlinks does not
// follow them.
func TestJunctionsCannotEscape(t *testing.T) {
	m, root := setup(t, func(root string, c *config.Config) {
		os.MkdirAll(filepath.Join(root, "open"), 0o755)
		c.Files.Roots = []string{filepath.Join(root, "open")}
	})
	put(t, filepath.Join(root, "private", "secret.txt"), "secret")
	link := filepath.Join(root, "open", "sneaky")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, filepath.Join(root, "private")).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v: %s", err, out)
	}
	_, _, err := m.Open(filepath.Join(link, "secret.txt"))
	wantErr(t, "read through a junction", err, ErrOutside)
	_, err = m.List(link)
	wantErr(t, "list a junction", err, ErrOutside)
	_, err = m.Save(filepath.Join(link, "new.txt"), strings.NewReader("x"), false, time.Time{})
	wantErr(t, "write through a junction", err, ErrOutside)
}

func TestJunctionsCannotGetAroundTheGuard(t *testing.T) {
	m, root := setup(t, func(root string, c *config.Config) {
		c.Guard.Paths = []string{filepath.Join(root, "recorder")}
	})
	live := put(t, filepath.Join(root, "recorder", "live.bin"), "live")
	link := filepath.Join(root, "shortcut")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, filepath.Join(root, "recorder")).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v: %s", err, out)
	}
	wantErr(t, "delete through a junction", m.Delete(filepath.Join(link, "live.bin")), guard.ErrPath)
	if _, err := os.Stat(live); err != nil {
		t.Fatal("the guarded file is gone")
	}
	if err := m.Delete(link); err == nil {
		if _, err := os.Stat(live); err != nil {
			t.Fatal("deleting the junction deleted what it points to")
		}
	}
}
