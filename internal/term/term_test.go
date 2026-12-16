package term

import (
	"bytes"
	"runtime"
	"sync"
	"testing"
	"time"
)

type recorder struct {
	mu   sync.Mutex
	out  bytes.Buffer
	code chan int
}

func newRecorder() *recorder { return &recorder{code: make(chan int, 1)} }

func (r *recorder) Output(b []byte) { r.mu.Lock(); r.out.Write(b); r.mu.Unlock() }
func (r *recorder) Ended(c int)     { r.code <- c }

func (r *recorder) waitFor(t *testing.T, s string) {
	t.Helper()
	for range 200 {
		r.mu.Lock()
		ok := bytes.Contains(r.out.Bytes(), []byte(s))
		r.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("never saw %q in:\n%s", s, r.out.String())
}

func TestShellSurvivesItsViewerLeaving(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	s, err := m.Start(100, 30)
	if err != nil {
		t.Fatal(err)
	}
	first := newRecorder()
	detach, err := s.Attach(first)
	if err != nil {
		t.Fatal(err)
	}
	// The sum shows the shell ran it, and didn't just echo what was typed.
	say := func(a, b string) string {
		if runtime.GOOS == "windows" {
			return "echo (\"n=\" + (" + a + "+" + b + "))\r"
		}
		return "echo n=$((" + a + "+" + b + "))\r"
	}
	s.Write([]byte(say("40", "2")))
	first.waitFor(t, "n=42")
	detach()

	s.Write([]byte(say("90", "9")))
	time.Sleep(300 * time.Millisecond)
	again, err := m.Get(s.ID)
	if err != nil {
		t.Fatal("the shell ended when its viewer left")
	}
	second := newRecorder()
	if _, err := again.Attach(second); err != nil {
		t.Fatal(err)
	}
	second.waitFor(t, "n=42")
	second.waitFor(t, "n=99")

	s.Write([]byte("exit 3\r"))
	select {
	case c := <-second.code:
		if c != 3 {
			t.Fatalf("exit code %d, want 3", c)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("never told that the shell ended")
	}
	if _, err := m.Get(s.ID); err == nil {
		t.Fatal("an ended shell is still listed")
	}
}

func TestShellLimit(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	for range MaxSessions {
		if _, err := m.Start(80, 24); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.Start(80, 24); err != ErrTooMany {
		t.Fatalf("shell %d: %v", MaxSessions+1, err)
	}
}
