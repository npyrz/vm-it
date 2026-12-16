package auth

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const good = "correct horse battery"

func open(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func TestSetupNeedsTheCodeFromTheDevice(t *testing.T) {
	s, _ := open(t)
	if !s.NeedsSetup() || len(s.SetupCode()) != 14 {
		t.Fatalf("fresh store: needs setup = %v, code = %q", s.NeedsSetup(), s.SetupCode())
	}
	if err := s.CheckPassword(""); !errors.Is(err, ErrNotSetUp) {
		t.Fatalf("empty password before setup: %v", err)
	}
	for _, code := range []string{"", "AAAA-AAAA-AAAA"} {
		if err := s.Setup(code, good); !errors.Is(err, ErrWrongCode) {
			t.Fatalf("code %q: %v", code, err)
		}
	}
	if err := s.Setup(s.SetupCode(), "short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("weak password: %v", err)
	}
	if err := s.Setup(" "+strings.ToLower(strings.ReplaceAll(s.SetupCode(), "-", " ")), good); err != nil {
		t.Fatalf("code typed in lower case with spaces: %v", err)
	}
	if err := s.Setup("", good); !errors.Is(err, ErrAlreadySetUp) {
		t.Fatalf("second setup: %v", err)
	}
	if s.SetupCode() != "" {
		t.Fatal("the setup code is still shown after setup")
	}
}

func TestSecretsAreNotStoredInTheClear(t *testing.T) {
	s, dir := open(t)
	s.Setup(s.SetupCode(), good)
	secret, _, err := s.Issue(KindApp, "desk")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if strings.Contains(string(raw), good) || strings.Contains(string(raw), secret) {
		t.Fatal("state.json contains a secret in the clear")
	}
	for _, tok := range s.Tokens() {
		if tok.Hash != "" {
			t.Fatal("Tokens() leaks hashes")
		}
	}
}

func TestTokensExpireAndCanBeRevoked(t *testing.T) {
	s, _ := open(t)
	s.Setup(s.SetupCode(), good)
	session, _, _ := s.Issue(KindSession, "browser")
	app, appTok, _ := s.Issue(KindApp, "desk")
	for _, sec := range []string{session, app} {
		if _, ok := s.Check(sec); !ok {
			t.Fatal("fresh token refused")
		}
	}
	for _, sec := range []string{"", "nope", session + "x"} {
		if _, ok := s.Check(sec); ok {
			t.Fatalf("token %q accepted", sec)
		}
	}
	s.now = func() time.Time { return time.Now().Add(sessionLife + time.Minute) }
	if _, ok := s.Check(session); ok {
		t.Fatal("expired session accepted")
	}
	if _, ok := s.Check(app); !ok {
		t.Fatal("app token expired; it should last until revoked")
	}
	s.Revoke(appTok.ID)
	if _, ok := s.Check(app); ok {
		t.Fatal("revoked token accepted")
	}
}

func TestPasswordChangeFromAnotherProcessSignsEveryoneOut(t *testing.T) {
	server, dir := open(t)
	server.Setup(server.SetupCode(), good)
	session, _, _ := server.Issue(KindSession, "browser")

	cli, err := Open(dir) // what `vmit passwd` does
	if err != nil {
		t.Fatal(err)
	}
	if err := cli.SetPassword("a whole new password"); err != nil {
		t.Fatal(err)
	}
	if _, ok := server.Check(session); ok {
		t.Fatal("the old session survived a password change")
	}
	if err := server.CheckPassword(good); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("old password: %v", err)
	}
	if err := server.CheckPassword("a whole new password"); err != nil {
		t.Fatalf("new password: %v", err)
	}
}

func TestThrottle(t *testing.T) {
	th := NewThrottle()
	now := time.Now()
	th.now = func() time.Time { return now }
	for range freeTries - 1 {
		th.Miss("a")
	}
	if w := th.Wait("a"); w != 0 {
		t.Fatalf("waiting %v within the free tries", w)
	}
	th.Miss("a")
	first := th.Wait("a")
	th.Miss("a")
	if second := th.Wait("a"); first <= 0 || second <= first {
		t.Fatalf("waits should grow: %v then %v", first, second)
	}
	if w := th.Wait("b"); w != 0 {
		t.Fatalf("another address waits %v", w)
	}
	for i := range freeTriesAll {
		th.Miss(string(rune('A' + i)))
	}
	if w := th.Wait("brand new"); w <= 0 {
		t.Fatal("guessing from many addresses is not slowed down")
	}
	now = now.Add(2 * time.Hour)
	if w := th.Wait("a"); w != 0 {
		t.Fatalf("still waiting %v two hours later", w)
	}
}
