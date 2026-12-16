package files

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
)

// Windows lets a program that's reading a file stop everyone else from renaming
// or deleting it. A machine with a job mustn't trip over someone downloading
// the files it's working on.
func TestReadingNeverGetsInTheOwnersWay(t *testing.T) {
	m, root := setup(t, nil)
	live := filepath.Join(root, "work", "today.open")
	noise := make([]byte, 1<<20)
	rand.Read(noise)
	put(t, live, string(noise))
	done := filepath.Join(root, "work", "today.done")

	f, _, err := m.Open(live)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(live, done); err != nil {
		t.Error("while it's downloading:", err)
		os.Rename(live, done)
	}
	f.Close()
	os.Rename(done, live)

	// A zip that's halfway through the same file.
	tried := false
	err = m.Zip(write(func(p []byte) (int, error) {
		if _, err := os.Stat(live); err == nil && !tried && len(p) > 1000 {
			tried = true
			if err := os.Rename(live, done); err != nil {
				t.Error("while it's being zipped:", err)
			}
		}
		return len(p), nil
	}), []string{filepath.Join(root, "work")})
	if err != nil || !tried {
		t.Fatal(tried, err)
	}
}

type write func([]byte) (int, error)

func (w write) Write(p []byte) (int, error) { return w(p) }

// Windows' old 260-character limit.
func TestVeryLongPathsOpen(t *testing.T) {
	m, root := setup(t, nil)
	p := root
	for range 12 {
		p = filepath.Join(p, "a folder with quite a long name")
	}
	put(t, filepath.Join(p, "deep.txt"), "hello")
	f, _, err := m.Open(filepath.Join(p, "deep.txt"))
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
}
