package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFirstRunWritesSafeDefaults(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range s.Get().Listen {
		if l == ListenLAN || l == "0.0.0.0" || l == "::" {
			t.Fatalf("default config listens on %q; a fresh install must not face the network", l)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateRejectsBadConfigAndKeepsTheOldOne(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	if err := s.Update(func(c *Config) { c.Port = 0 }); err == nil {
		t.Fatal("port 0 was accepted")
	}
	if err := s.Update(func(c *Config) { c.SSH.Port = c.Port }); err == nil {
		t.Fatal("the same port for web and SSH was accepted")
	}
	if got := s.Get().Port; got != DefaultPort {
		t.Fatalf("port = %d after a rejected update", got)
	}
	if err := s.Update(func(c *Config) { c.Name = "attic" }); err != nil {
		t.Fatal(err)
	}
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Get().DisplayName(); got != "attic" {
		t.Fatalf("name = %q after reopening", got)
	}
}

func TestGetReturnsACopy(t *testing.T) {
	s, _ := Open(t.TempDir())
	c := s.Get()
	c.Listen[0] = "0.0.0.0"
	if s.Get().Listen[0] == "0.0.0.0" {
		t.Fatal("changing a returned config changed the stored one")
	}
}
