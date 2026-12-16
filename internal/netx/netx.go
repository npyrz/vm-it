// Package netx decides which addresses vmit answers on, and keeps listening as
// networks come and go. Tailscale often starts after vmit does, and laptops
// change Wi-Fi, so the list is checked again every few seconds.
package netx

import (
	"context"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/npyrz/vm-it/internal/config"
)

// Scope says how an address can be reached, which decides whether it needs TLS.
type Scope string

const (
	Local     Scope = "local"
	Tailscale Scope = "tailscale" // already encrypted end to end by WireGuard
	LAN       Scope = "lan"
)

type Addr struct {
	IP    netip.Addr
	Scope Scope
}

// tailscaleV6 is Tailscale's own range. Its IPv4 range, 100.64.0.0/10, is also
// used by internet providers, so IPv4 alone can't identify the interface.
var tailscaleV6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
var sharedV4 = netip.MustParsePrefix("100.64.0.0/10")

// Interface is the part of a network interface that matters here.
type Interface struct {
	Name  string
	Addrs []netip.Addr
}

func Interfaces() []Interface {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []Interface
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		x := Interface{Name: i.Name}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				if ip, ok := netip.AddrFromSlice(n.IP); ok {
					x.Addrs = append(x.Addrs, ip.Unmap())
				}
			}
		}
		out = append(out, x)
	}
	return out
}

func isTailscale(i Interface) bool {
	if strings.Contains(strings.ToLower(i.Name), "tailscale") {
		return true
	}
	return slices.ContainsFunc(i.Addrs, tailscaleV6.Contains)
}

// Private says whether a connection between these two addresses stays on this
// machine or inside Tailscale, where nobody in between can read it. It goes by
// the interface in use, since 100.64.0.0/10 can also lead to a provider's network.
func Private(local, remote netip.Addr) bool {
	local, remote = local.Unmap(), remote.Unmap()
	if remote.IsLoopback() {
		return true
	}
	return (sharedV4.Contains(remote) || tailscaleV6.Contains(remote)) &&
		slices.ContainsFunc(Interfaces(), func(i Interface) bool { return isTailscale(i) && slices.Contains(i.Addrs, local) })
}

// Pick turns the configured list into addresses to listen on right now.
func Pick(listen []string, ifs []Interface) []Addr {
	var out []Addr
	add := func(ip netip.Addr, s Scope) {
		if !slices.ContainsFunc(out, func(a Addr) bool { return a.IP == ip }) {
			out = append(out, Addr{ip, s})
		}
	}
	for _, l := range listen {
		switch l {
		case config.ListenLocal:
			add(netip.MustParseAddr("127.0.0.1"), Local)
		case config.ListenTailscale:
			for _, i := range ifs {
				if !isTailscale(i) {
					continue
				}
				for _, ip := range i.Addrs {
					if sharedV4.Contains(ip) || tailscaleV6.Contains(ip) {
						add(ip, Tailscale)
					}
				}
			}
		case config.ListenLAN:
			for _, i := range ifs {
				if isTailscale(i) {
					continue
				}
				for _, ip := range i.Addrs {
					if ip.Is4() && ip.IsPrivate() {
						add(ip, LAN)
					}
				}
			}
		default:
			ip, err := netip.ParseAddr(l)
			if err != nil {
				continue
			}
			ip = ip.Unmap()
			s := LAN
			if ip.IsLoopback() {
				s = Local
			} else if slices.ContainsFunc(ifs, func(i Interface) bool { return isTailscale(i) && slices.Contains(i.Addrs, ip) }) {
				s = Tailscale
			}
			add(ip, s)
		}
	}
	return out
}

// Server is something that can serve one listener until it's closed.
type Server func(net.Listener, Addr) error

// Keeper holds one listener per address and adds or drops them as needed.
type Keeper struct {
	Name  string
	Port  func() int
	Want  func() []Addr
	Serve Server

	mu   sync.Mutex
	open map[netip.AddrPort]net.Listener
	warn map[netip.AddrPort]string
	kick chan struct{}
}

func (k *Keeper) Run(ctx context.Context) {
	k.mu.Lock()
	k.open, k.warn = map[netip.AddrPort]net.Listener{}, map[netip.AddrPort]string{}
	if k.kick == nil {
		k.kick = make(chan struct{}, 1)
	}
	k.mu.Unlock()
	for {
		k.sync()
		select {
		case <-ctx.Done():
			k.mu.Lock()
			for _, l := range k.open {
				l.Close()
			}
			k.mu.Unlock()
			return
		case <-k.kick:
		case <-time.After(10 * time.Second):
		}
	}
}

// Refresh re-checks the list now, after a settings change.
func (k *Keeper) Refresh() {
	k.mu.Lock()
	if k.kick == nil {
		k.kick = make(chan struct{}, 1)
	}
	k.mu.Unlock()
	select {
	case k.kick <- struct{}{}:
	default:
	}
}

// Open lists the addresses being served.
func (k *Keeper) Open() (out []netip.AddrPort) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for a := range k.open {
		out = append(out, a)
	}
	slices.SortFunc(out, netip.AddrPort.Compare)
	return out
}

func (k *Keeper) sync() {
	want := map[netip.AddrPort]Addr{}
	for _, a := range k.Want() {
		want[netip.AddrPortFrom(a.IP, uint16(k.Port()))] = a
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	for ap, l := range k.open {
		if _, ok := want[ap]; !ok {
			slog.Info(k.Name+" stopped listening", "address", ap)
			l.Close()
			delete(k.open, ap)
		}
	}
	for ap, a := range want {
		if k.open[ap] != nil {
			continue
		}
		l, err := net.Listen("tcp", net.JoinHostPort(a.IP.String(), strconv.Itoa(int(ap.Port()))))
		if err != nil {
			if k.warn[ap] != err.Error() { // say it once, not every ten seconds
				slog.Warn(k.Name+" can't listen yet", "address", ap, "error", err)
				k.warn[ap] = err.Error()
			}
			continue
		}
		delete(k.warn, ap)
		k.open[ap] = l
		slog.Info(k.Name+" is listening", "address", ap, "scope", a.Scope)
		go func() {
			_ = k.Serve(l, a)
			l.Close()
			k.mu.Lock()
			if k.open[ap] == l {
				delete(k.open, ap)
			}
			k.mu.Unlock()
		}()
	}
}
