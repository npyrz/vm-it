package power

import (
	"bytes"
	"testing"
)

func TestEveryActionHasACommandEverywhere(t *testing.T) {
	for _, goos := range []string{"windows", "linux", "darwin"} {
		for _, action := range []string{Restart, Shutdown, Sleep} {
			var ran string
			err := Do(func(name string, _ ...string) error { ran = name; return nil }, goos, action)
			if err != nil || ran == "" {
				t.Errorf("%s on %s: ran %q, %v", action, goos, ran, err)
			}
		}
	}
	for _, bad := range []string{"", "format", "Restart; rm -rf /"} {
		if _, err := Command("linux", bad); err != ErrAction {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestMagicPacket(t *testing.T) {
	p, err := MagicPacket("AA-BB-CC-DD-EE-FF")
	if err != nil {
		t.Fatal(err)
	}
	mac := []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}
	if len(p) != 102 || !bytes.Equal(p[:6], bytes.Repeat([]byte{0xff}, 6)) || !bytes.Equal(p[6:], bytes.Repeat(mac, 16)) {
		t.Fatalf("bad packet: %x", p)
	}
	if _, err := MagicPacket("nope"); err == nil {
		t.Fatal("accepted a bad address")
	}
}
