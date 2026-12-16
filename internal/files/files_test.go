package files

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/guard"
)

func setup(t *testing.T, fn func(root string, c *config.Config)) (m *Manager, root string) {
	t.Helper()
	// EvalSymlinks: macOS temp folders are links, and Windows ones can be 8.3 names.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(root, "vmit-data")
	cfg, err := config.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	if fn != nil {
		if err := cfg.Update(func(c *config.Config) { fn(root, c) }); err != nil {
			t.Fatal(err)
		}
	}
	return New(cfg, data), root
}

func put(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func wantErr(t *testing.T, what string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func TestRootsCannotBeEscaped(t *testing.T) {
	m, root := setup(t, func(root string, c *config.Config) {
		os.MkdirAll(filepath.Join(root, "open"), 0o755)
		c.Files.Roots = []string{filepath.Join(root, "open")}
	})
	secret := put(t, filepath.Join(root, "private", "secret.txt"), "secret")
	put(t, filepath.Join(root, "open-but-not-really", "x.txt"), "x")
	open := filepath.Join(root, "open")
	put(t, filepath.Join(open, "ok.txt"), "ok")

	if _, err := m.List(open); err != nil {
		t.Fatalf("listing an allowed folder: %v", err)
	}
	sep := string(filepath.Separator)
	for _, bad := range []string{
		secret,
		root,
		open + sep + ".." + sep + "private" + sep + "secret.txt",
		filepath.Join(root, "open-but-not-really", "x.txt"), // shares a prefix only
	} {
		_, _, err := m.Open(bad)
		wantErr(t, "open "+bad, err, ErrOutside)
		_, err = m.List(bad)
		wantErr(t, "list "+bad, err, ErrOutside)
		_, err = m.Save(bad, strings.NewReader("x"), true, time.Time{})
		wantErr(t, "save "+bad, err, ErrOutside)
		wantErr(t, "delete "+bad, m.Delete(bad), ErrOutside)
		wantErr(t, "move out to "+bad, m.Move(filepath.Join(open, "ok.txt"), bad), ErrOutside)
		_, err = m.Share(bad, 0, 0)
		wantErr(t, "share "+bad, err, ErrOutside)
	}
	for _, bad := range []string{"", "ok.txt", "../private", "a\x00b"} {
		_, err := m.List(bad)
		wantErr(t, "relative path", err, ErrRelative)
	}
	wantErr(t, "delete the root", m.Delete(open), ErrRoot)

	if err := os.Symlink(filepath.Join(root, "private"), filepath.Join(open, "sneaky")); err != nil {
		t.Skipf("can't make symlinks here: %v", err)
	}
	_, _, err := m.Open(filepath.Join(open, "sneaky", "secret.txt"))
	wantErr(t, "read through a symlink", err, ErrOutside)
	_, err = m.Save(filepath.Join(open, "sneaky", "new.txt"), strings.NewReader("x"), false, time.Time{})
	wantErr(t, "write through a symlink", err, ErrOutside)
	os.Symlink(filepath.Join(root, "private", "ghost.txt"), filepath.Join(open, "dangling"))
	_, err = m.Save(filepath.Join(open, "dangling"), strings.NewReader("x"), true, time.Time{})
	wantErr(t, "write through a dangling symlink", err, ErrOutside)
}

func TestNetworkAndDevicePathsAreRefusedOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	m, _ := setup(t, nil)
	for _, bad := range []string{`\\evil\share`, `\\?\C:\Windows`, `\\.\PhysicalDrive0`, `//evil/share`} {
		if _, err := m.List(bad); err == nil || (!errors.Is(err, ErrOutside) && !errors.Is(err, ErrRelative)) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	for _, bad := range []string{"CON", "nul.txt", "com1", "a:b", "what?", "trailing."} {
		if checkName(bad) == nil {
			t.Errorf("name %q accepted", bad)
		}
	}
	for _, ok := range []string{"console.txt", "common", "a b.txt", ".gitignore"} {
		if err := checkName(ok); err != nil {
			t.Errorf("name %q refused", ok)
		}
	}
}

func TestGuardedFoldersAreReadOnly(t *testing.T) {
	m, root := setup(t, func(root string, c *config.Config) {
		c.Guard.Paths = []string{filepath.Join(root, "work", "recorder")}
	})
	data := put(t, filepath.Join(root, "work", "recorder", "data", "live.bin"), "live")
	other := put(t, filepath.Join(root, "work", "notes.txt"), "notes")

	l, err := m.List(filepath.Join(root, "work"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range l.Entries {
		if e.Guarded != (e.Name == "recorder") {
			t.Errorf("%s guarded = %v", e.Name, e.Guarded)
		}
	}
	if f, _, err := m.Open(data); err != nil {
		t.Errorf("reading a guarded file: %v", err)
	} else {
		f.Close()
	}
	_, err = m.Save(data, strings.NewReader("x"), true, time.Time{})
	wantErr(t, "overwrite", err, guard.ErrPath)
	wantErr(t, "mkdir inside", m.Mkdir(filepath.Join(root, "work", "recorder", "new")), guard.ErrPath)
	wantErr(t, "delete", m.Delete(data), guard.ErrPath)
	_, err = m.Trash(filepath.Join(root, "work", "recorder"))
	wantErr(t, "trash the folder", err, guard.ErrPath)
	_, err = m.Trash(filepath.Join(root, "work"))
	wantErr(t, "trash the folder above", err, guard.ErrPath)
	wantErr(t, "rename the folder above", m.Move(filepath.Join(root, "work"), filepath.Join(root, "w2")), guard.ErrPath)
	wantErr(t, "move a file in", m.Move(other, filepath.Join(root, "work", "recorder", "notes.txt")), guard.ErrPath)
	if err := m.Copy(data, filepath.Join(root, "copy.bin")); err != nil {
		t.Errorf("copying out of a guarded folder: %v", err)
	}
	if got, _ := os.ReadFile(data); string(got) != "live" {
		t.Fatal("the guarded file changed")
	}
	if err := m.Move(other, filepath.Join(root, "work", "renamed.txt")); err != nil {
		t.Errorf("renaming next to a guarded folder: %v", err)
	}
}

type brokenReader struct{ n int }

func (b *brokenReader) Read(p []byte) (int, error) {
	if b.n++; b.n > 3 {
		return 0, errors.New("connection lost")
	}
	return len(p), nil
}

func TestSave(t *testing.T) {
	m, root := setup(t, nil)
	p := filepath.Join(root, "a.txt")
	first, err := m.Save(p, strings.NewReader("one"), false, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Save(p, strings.NewReader("two"), false, time.Time{})
	wantErr(t, "overwrite without asking", err, ErrExists)
	if _, err = m.Save(p, &brokenReader{}, true, time.Time{}); err == nil {
		t.Fatal("a dropped upload was reported as saved")
	}
	if got, _ := os.ReadFile(p); string(got) != "one" {
		t.Fatalf("a dropped upload damaged the file: %q", got)
	}
	items, _ := os.ReadDir(root)
	for _, it := range items {
		if strings.HasPrefix(it.Name(), ".vmit-upload") {
			t.Fatal("a dropped upload left a temporary file behind")
		}
	}
	if _, err = m.Save(p, strings.NewReader("two"), true, first.Modified); err != nil {
		t.Fatalf("save over the version that was opened: %v", err)
	}
	os.Chtimes(p, time.Now(), time.Now().Add(-time.Hour))
	_, err = m.Save(p, strings.NewReader("three"), true, first.Modified)
	wantErr(t, "save over someone else's change", err, ErrChanged)
}

func TestMoveAndCopy(t *testing.T) {
	m, root := setup(t, nil)
	dir := filepath.Join(root, "Photos")
	put(t, filepath.Join(dir, "sub", "a.txt"), "a")
	wantErr(t, "copy into itself", m.Copy(dir, filepath.Join(dir, "sub", "again")), ErrIntoSelf)
	wantErr(t, "move into itself", m.Move(dir, filepath.Join(dir, "sub", "again")), ErrIntoSelf)
	wantErr(t, "copy onto itself", m.Copy(dir, dir), ErrExists)
	if err := m.Copy(dir, filepath.Join(root, "Copy")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "Copy", "sub", "a.txt")); string(got) != "a" {
		t.Fatal("the copy is missing a file")
	}
	wantErr(t, "move onto something", m.Move(dir, filepath.Join(root, "Copy")), ErrExists)
	if err := m.Move(dir, filepath.Join(root, "photos")); err != nil {
		t.Fatalf("changing only upper/lower case: %v", err)
	}
	if err := m.Move(filepath.Join(root, "photos"), filepath.Join(root, "Pictures")); err != nil {
		t.Fatal(err)
	}
}

func TestBin(t *testing.T) {
	m, root := setup(t, nil)
	p := put(t, filepath.Join(root, "deep", "a.txt"), "a")
	b, err := m.Trash(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("the file is still there")
	}
	os.Remove(filepath.Dir(p))
	if _, err := m.Restore(b.ID); err != nil {
		t.Fatalf("restoring after its folder was removed: %v", err)
	}
	if got, _ := os.ReadFile(p); string(got) != "a" {
		t.Fatal("restored file is wrong")
	}
	b, _ = m.Trash(p)
	put(t, p, "newer")
	_, err = m.Restore(b.ID)
	wantErr(t, "restore over a newer file", err, ErrExists)
	for _, bad := range []string{"..", "../..", "info.json", "zz"} {
		_, err := m.Restore(bad)
		wantErr(t, "restore "+bad, err, ErrNotInBin)
		wantErr(t, "purge "+bad, m.Purge(bad), ErrNotInBin)
	}
	if err := m.Purge(""); err != nil {
		t.Fatal(err)
	}
	if list, _ := m.Bin(); len(list) != 0 {
		t.Fatal("the bin isn't empty")
	}
	if _, err := m.Trash(root); err == nil {
		t.Fatal("trashed the folder that holds vmit's own data")
	}
}

func TestShares(t *testing.T) {
	m, root := setup(t, nil)
	p := put(t, filepath.Join(root, "song.mp3"), "la")
	s, err := m.Share(p, time.Hour, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Shared(s.Key, false); err != nil {
		t.Fatalf("looking at a link: %v", err)
	}
	for range 2 {
		if _, err := m.Shared(s.Key, true); err != nil {
			t.Fatal(err)
		}
	}
	_, err = m.Shared(s.Key, true)
	wantErr(t, "third download of two", err, ErrNoShare)

	s, _ = m.Share(p, time.Nanosecond, 0)
	time.Sleep(time.Millisecond)
	_, err = m.Shared(s.Key, false)
	wantErr(t, "expired link", err, ErrNoShare)

	s, _ = m.Share(p, 0, 0)
	m.Unshare(s.ID)
	_, err = m.Shared(s.Key, false)
	wantErr(t, "link that was turned off", err, ErrNoShare)
	_, err = m.Shared("", false)
	wantErr(t, "empty key", err, ErrNoShare)
	for _, bad := range []string{filepath.Join(root, "vmit-data"), filepath.Join(root, "vmit-data", "config.json"), root} {
		if _, err := m.Share(bad, 0, 0); err == nil {
			t.Errorf("shared %s, which holds vmit's keys", bad)
		}
	}
}

func TestZipLeavesLinksOut(t *testing.T) {
	m, root := setup(t, nil)
	dir := filepath.Join(root, "album")
	put(t, filepath.Join(dir, "sub", "a.txt"), "aaa")
	secret := put(t, filepath.Join(root, "secret.txt"), "secret")
	linked := os.Symlink(secret, filepath.Join(dir, "link.txt")) == nil
	var buf bytes.Buffer
	if err := m.Zip(&buf, []string{dir, dir}); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range z.File {
		names[f.Name] = true
	}
	if !names["album/sub/a.txt"] || !names["album (2)/sub/a.txt"] {
		t.Fatalf("missing entries: %v", names)
	}
	if linked && names["album/link.txt"] {
		t.Fatal("the zip followed a link")
	}
}
