package auth

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentKeys(t *testing.T) {
	s, dir := open(t)
	if _, _, err := s.AddAgent(Agent{Label: "early"}); !errors.Is(err, ErrNotSetUp) {
		t.Fatalf("agent before setup: %v", err)
	}
	s.Setup(s.SetupCode(), good)
	key, a, err := s.AddAgent(Agent{Label: " helper ", Folders: []string{"/srv"}, Change: true})
	if err != nil || a.Label != "helper" || a.Hash != "" || !strings.HasPrefix(key, agentPrefix) {
		t.Fatalf("add: %+v %v", a, err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "state.json")); strings.Contains(string(raw), key) {
		t.Fatal("state.json contains the key in the clear")
	}
	if _, _, err := s.AddAgent(Agent{Label: "HELPER"}); err == nil {
		t.Fatal("two agents may have the same name")
	}
	if _, _, err := s.AddAgent(Agent{}); err == nil {
		t.Fatal("an agent may go without a name")
	}

	got, found := s.CheckAgent(key)
	if !found || got.ID != a.ID || !got.Change || got.Run || got.All || len(got.Folders) != 1 || got.Hash != "" {
		t.Fatalf("check: %+v %v", got, found)
	}
	if _, found := s.CheckAgent(key + "x"); found {
		t.Fatal("a wrong key works")
	}
	if list := s.Agents(); len(list) != 1 || list[0].Hash != "" || list[0].Used.IsZero() {
		t.Fatalf("list: %+v", list)
	}

	// The two kinds of key must never be taken for each other.
	if _, found := s.Check(key); found {
		t.Fatal("an agent's key signs in like a person")
	}
	token, _, _ := s.Issue(KindApp, "desk")
	if _, found := s.CheckAgent(token); found {
		t.Fatal("the desktop app's key works as an agent's")
	}
	if len(s.Tokens()) != 1 {
		t.Fatal("agents are mixed in with sign-ins, where an older vmit would trust them fully")
	}

	if err := s.RemoveAgent(a.ID); err != nil || s.HasAgent(a.ID) {
		t.Fatalf("remove: %v", err)
	}
	if _, found := s.CheckAgent(key); found {
		t.Fatal("a removed agent's key still works")
	}
}

func TestNewPasswordEndsAgents(t *testing.T) {
	s, _ := open(t)
	s.Setup(s.SetupCode(), good)
	key, a, _ := s.AddAgent(Agent{Label: "helper"})
	if err := s.SetPassword(good + "!"); err != nil {
		t.Fatal(err)
	}
	if _, found := s.CheckAgent(key); found || s.HasAgent(a.ID) {
		t.Fatal("an agent's key outlives the password")
	}
}
