// Package audit keeps a plain list of who did what: sign-ins, deletions, share
// links, ended processes, power actions, and what agents did. It never records
// passwords, file contents or what a person typed into a shell.
package audit

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

type Event struct {
	At   time.Time `json:"at"`
	What string    `json:"what"`           // e.g. "signed in"
	Note string    `json:"note,omitempty"` // e.g. a file name
	From string    `json:"from,omitempty"` // address it came from
	By   string    `json:"by,omitempty"`   // the agent that did it, if it wasn't a person
	Bad  bool      `json:"bad,omitempty"`  // refused or failed
}

const maxSize = 1 << 20

type Log struct {
	mu   sync.Mutex
	path string
}

func Open(dir string) *Log { return &Log{path: filepath.Join(dir, "log.jsonl")} }

func (l *Log) Add(e Event) {
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if info, err := os.Stat(l.path); err == nil && info.Size() > maxSize {
		os.Rename(l.path, l.path+".old")
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(raw, '\n'))
}

// Recent returns up to n events, newest first.
func (l *Log) Recent(n int) []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []Event{}
	for _, p := range []string{l.path + ".old", l.path} {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(bytes.NewReader(raw))
		for sc.Scan() {
			var e Event
			if json.Unmarshal(sc.Bytes(), &e) == nil {
				out = append(out, e)
			}
		}
	}
	slices.Reverse(out)
	return out[:min(n, len(out))]
}
