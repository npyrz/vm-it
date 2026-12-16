package main

import (
	"path/filepath"
	"testing"

	"github.com/npyrz/vm-it/internal/auth"
)

func TestAgentCommand(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "data")
	keys, err := auth.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := agent([]string{"add", "early", "--all-folders", "--data", dir}); err == nil {
		t.Error("an agent got in before there was a password")
	}
	keys.SetPassword("a password for the test")
	for _, bad := range [][]string{
		{"add", "x", "--data", dir},
		{"add", "x", "--all-folders", "--folder", root, "--data", dir},
		{"add", "x", "--folder", dir, "--data", dir},
		{"add", "two", "words", "--all-folders", "--data", dir},
		{"add", "--all-folders", "--data", dir},
		{"remove", "nobody", "--data", dir},
		{"frobnicate", "--data", dir},
	} {
		if err := agent(bad); err == nil {
			t.Errorf("%q worked", bad)
		}
	}
	work := filepath.Dir(dir)
	if err := agent([]string{"add", "a helper", "--folder", work, "--change", "--data", dir}); err != nil {
		t.Fatal(err)
	}
	if l := keys.Agents(); len(l) != 1 || l[0].Label != "a helper" || !l[0].Change || l[0].Run || l[0].All || len(l[0].Folders) != 1 {
		t.Fatalf("made %+v", l)
	}
	if err := agent([]string{"--data", dir}); err != nil {
		t.Error(err)
	}
	if err := agent([]string{"remove", "A Helper", "--data", dir}); err != nil || len(keys.Agents()) != 0 {
		t.Errorf("remove: %v, left %+v", err, keys.Agents())
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{"old-thinkpad": "old-thinkpad", "Sam's PC": "sam-s-pc", "日本": "vmit", "": "vmit"} {
		if got := slug(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
