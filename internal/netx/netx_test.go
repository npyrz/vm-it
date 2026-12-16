package netx

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/netip"
	"testing"
	"time"
)

func ip(s string) netip.Addr { return netip.MustParseAddr(s) }

func TestPick(t *testing.T) {
	ifs := []Interface{
		{"lo", []netip.Addr{ip("127.0.0.1"), ip("::1")}},
		{"wlan0", []netip.Addr{ip("192.168.1.20"), ip("fe80::1")}},
		{"utun7", []netip.Addr{ip("100.101.102.103"), ip("fd7a:115c:a1e0::1")}}, // Tailscale on a Mac
		{"wwan0", []netip.Addr{ip("100.70.1.1")}},                               // a phone carrier using the same range
		{"eth1", []netip.Addr{ip("203.0.113.9")}},                               // a public address
	}
	check := func(listen []string, want ...Addr) {
		t.Helper()
		got := Pick(listen, ifs)
		if len(got) != len(want) {
			t.Fatalf("%v: got %v, want %v", listen, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%v: got %v, want %v", listen, got[i], want[i])
			}
		}
	}
	check([]string{"local"}, Addr{ip("127.0.0.1"), Local})
	check([]string{"local", "tailscale"}, Addr{ip("127.0.0.1"), Local},
		Addr{ip("100.101.102.103"), Tailscale}, Addr{ip("fd7a:115c:a1e0::1"), Tailscale})
	check([]string{"lan"}, Addr{ip("192.168.1.20"), LAN})
	check([]string{"100.101.102.103"}, Addr{ip("100.101.102.103"), Tailscale})
	check([]string{"0.0.0.0"}, Addr{ip("0.0.0.0"), LAN}) // allowed on purpose, but always with TLS
	check([]string{"nonsense"})
}

func TestKeeperFollowsTheNetwork(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	probe, _ := net.Listen("tcp", "127.0.0.1:0")
	port := probe.Addr().(*net.TCPAddr).Port
	probe.Close()
	want := make(chan []Addr, 1)
	cur := []Addr{}
	k := &Keeper{Name: "test", Port: func() int { return port }, Serve: func(l net.Listener, _ Addr) error {
		return http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "hi") }))
	}, Want: func() []Addr {
		select {
		case cur = <-want:
		default:
		}
		return cur
	}}
	go k.Run(ctx)
	waitOpen := func(n int) {
		t.Helper()
		for range 100 {
			if len(k.Open()) == n {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("%d listeners open, want %d", len(k.Open()), n)
	}
	waitOpen(0)
	want <- []Addr{{ip("127.0.0.1"), Local}} // Tailscale comes up late
	k.Refresh()
	waitOpen(1)
	want <- nil // and goes away
	k.Refresh()
	waitOpen(0)
}

func TestUpgradeServesTLSAndRedirectsPlainHTTP(t *testing.T) {
	dir := t.TempDir()
	cert, err := Cert(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := Cert(dir)
	if Fingerprint(cert.Certificate[0]) != Fingerprint(again.Certificate[0]) {
		t.Fatal("a new certificate every start would break pinning")
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	go http.Serve(Upgrade(l, &tls.Config{Certificates: []tls.Certificate{cert}}),
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.TLS == nil {
				t.Error("the handler doesn't know this is TLS, so cookies would lose their Secure flag")
			}
			io.WriteString(w, "hello")
		}))
	c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	res, err := c.Get("http://" + l.Addr().String() + "/x?y=1")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	if string(body) != "hello" || res.Request.URL.Scheme != "https" || res.Request.URL.RequestURI() != "/x?y=1" {
		t.Fatalf("got %q from %v", body, res.Request.URL)
	}
}
