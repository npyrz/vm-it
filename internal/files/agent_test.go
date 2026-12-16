package files

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/guard"
)

// link makes a folder link the way an ordinary account can on each system.
func link(t *testing.T, at, to string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, to).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v: %s", err, out)
		}
	} else if err := os.Symlink(to, at); err != nil {
		t.Fatal(err)
	}
}

func save(m *Manager, path, text string) error {
	_, err := m.Save(path, strings.NewReader(text), true, time.Time{})
	return err
}

func TestAgentsStayInTheirFolders(t *testing.T) {
	m, root := setup(t, nil)
	secret := put(t, filepath.Join(root, "private", "key.txt"), "secret")
	work := filepath.Join(root, "work")
	put(t, filepath.Join(work, "a.txt"), "a")
	put(t, filepath.Join(root, "work-not", "b.txt"), "b")
	link(t, filepath.Join(work, "sneaky"), filepath.Join(root, "private"))
	a := m.ForAgent([]string{work}, false)

	if _, err := a.List(work); err != nil {
		t.Fatalf("its own folder: %v", err)
	}
	for _, bad := range []string{
		secret, root, filepath.Join(root, "work-not", "b.txt"),
		work + string(filepath.Separator) + ".." + string(filepath.Separator) + "private",
		filepath.Join(work, "sneaky", "key.txt"),
	} {
		_, _, err := a.Open(bad)
		wantErr(t, "open "+bad, err, ErrOutside)
		wantErr(t, "save "+bad, save(a, bad, "x"), ErrOutside)
		wantErr(t, "move out to "+bad, a.Move(filepath.Join(work, "a.txt"), bad), ErrOutside)
	}
	if _, err := a.Trash(work); !errors.Is(err, ErrRoot) {
		t.Errorf("throwing away its own folder: %v", err)
	}
	if err := save(a, filepath.Join(work, "new.txt"), "x"); err != nil {
		t.Errorf("a new file in its folder: %v", err)
	}
	if p := a.Places(); len(p) != 1 || p[0].Path != work {
		t.Errorf("places: %+v", p)
	}

	// No folders means none, not all of them.
	if _, err := m.ForAgent(nil, false).List(work); !errors.Is(err, ErrOutside) {
		t.Errorf("an agent with no folders: %v", err)
	}
	// The person's own view is as wide as before.
	if _, _, err := m.Open(secret); err != nil {
		t.Errorf("the owner: %v", err)
	}
}

func TestAgentsCannotTouchTheKeys(t *testing.T) {
	m, root := setup(t, nil)
	data := filepath.Join(root, "vmit-data")
	state := put(t, filepath.Join(data, "state.json"), "{}")
	link(t, filepath.Join(root, "shortcut"), data)
	a := m.ForAgent(nil, true)

	bad := []string{state, filepath.Join(root, "shortcut", "state.json"), filepath.Join(data, "new.json")}
	if runtime.GOOS == "windows" {
		bad = append(bad, strings.ToUpper(state), data+`.\state.json`)
	}
	for _, p := range bad {
		_, _, err := a.Open(p)
		wantErr(t, "open "+p, err, ErrOwn)
		wantErr(t, "save "+p, save(a, p, "{}"), ErrOwn)
	}
	if runtime.GOOS == "windows" {
		for _, p := range []string{state + "::$DATA", data + `::$INDEX_ALLOCATION\state.json`} {
			if _, _, err := a.Open(p); err == nil {
				t.Errorf("opened %s", p)
			}
		}
	}
	if _, err := a.List(data); !errors.Is(err, ErrOwn) {
		t.Errorf("list: %v", err)
	}

	// Moving it, or a folder around it, would leave a copy that isn't watched.
	m2, root2 := setup(t, nil)
	up := filepath.Join(root2, "up")
	nested := New(m2.cfg, filepath.Join(up, "vmit"))
	put(t, filepath.Join(up, "vmit", "state.json"), "{}")
	b := nested.ForAgent(nil, true)
	wantErr(t, "move the folder around it", b.Move(up, filepath.Join(root2, "elsewhere")), ErrOwn)
	_, err := b.Trash(up)
	wantErr(t, "throw away the folder around it", err, ErrOwn)

	if _, err := m.Folder(data); !errors.Is(err, ErrOwn) {
		t.Errorf("giving it to an agent: %v", err)
	}
	if _, err := m.Folder(state); err == nil {
		t.Error("a file was taken for a folder")
	}
}

func TestAgentsFollowGuardsAndRoots(t *testing.T) {
	m, root := setup(t, func(root string, c *config.Config) {
		c.Files.Roots = []string{filepath.Join(root, "open")}
		c.Guard.Paths = []string{filepath.Join(root, "open", "recorder")}
	})
	live := put(t, filepath.Join(root, "open", "recorder", "live.bin"), "live")
	other := put(t, filepath.Join(root, "other", "x.txt"), "x")
	a := m.ForAgent([]string{root}, false)

	_, _, err := a.Open(other)
	wantErr(t, "a folder the machine doesn't share", err, ErrOutside)
	if f, _, err := a.Open(live); err != nil {
		t.Errorf("reading a guarded file: %v", err)
	} else {
		f.Close()
	}
	wantErr(t, "overwriting a guarded file", save(a, live, "x"), guard.ErrPath)
	_, err = a.Trash(live)
	wantErr(t, "throwing away a guarded file", err, guard.ErrPath)
}
