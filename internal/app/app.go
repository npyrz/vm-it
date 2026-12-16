// Package app wires the pieces of the agent together and runs them.
package app

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/npyrz/vm-it/internal/audit"
	"github.com/npyrz/vm-it/internal/auth"
	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/files"
	"github.com/npyrz/vm-it/internal/netx"
	"github.com/npyrz/vm-it/internal/power"
	"github.com/npyrz/vm-it/internal/server"
	"github.com/npyrz/vm-it/internal/sshd"
	"github.com/npyrz/vm-it/internal/term"
	"github.com/npyrz/vm-it/internal/vitals"
	"github.com/npyrz/vm-it/web"
)

// Version is set by the release build.
var Version = "dev"

// URLs lists where the web UI can be opened right now.
func URLs(c config.Config) (out []string) {
	for _, a := range netx.Pick(c.Listen, netx.Interfaces()) {
		scheme := "http"
		if a.Scope == netx.LAN {
			scheme = "https"
		}
		out = append(out, fmt.Sprintf("%s://%s", scheme, net.JoinHostPort(a.IP.String(), strconv.Itoa(c.Port))))
	}
	return out
}

// Run serves until ctx ends.
func Run(ctx context.Context, dir string) error {
	cfg, err := config.Open(dir)
	if err != nil {
		return err
	}
	secrets, err := auth.Open(dir)
	if err != nil {
		return err
	}
	log := audit.Open(dir)
	cert, err := netx.Cert(dir)
	if err != nil {
		return err
	}
	ssh, err := sshd.New(dir, secrets, log)
	if err != nil {
		return err
	}
	shells := term.NewManager()
	defer shells.CloseAll()

	srv := &server.Server{
		Version: Version, Cfg: cfg, Auth: secrets, Log: log,
		Files: files.New(cfg, dir), Term: shells, Vitals: vitals.Start(ctx), Assets: web.Assets(),
		Run: power.Exec, DryRun: os.Getenv("VMIT_DRY_RUN") == "1",
		SSHFingerprint: ssh.Fingerprint(),
	}
	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	tlsCfg := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	want := func() []netx.Addr { return netx.Pick(cfg.Get().Listen, netx.Interfaces()) }

	webUI := &netx.Keeper{
		Name: "web", Port: func() int { return cfg.Get().Port }, Want: want,
		Serve: func(l net.Listener, a netx.Addr) error {
			if a.Scope == netx.LAN {
				return hs.Serve(netx.Upgrade(l, tlsCfg))
			}
			return hs.Serve(l)
		},
	}
	sshKeeper := &netx.Keeper{
		Name: "ssh", Port: func() int { return cfg.Get().SSH.Port },
		Want: func() []netx.Addr {
			// With no keys there's nobody to let in, so don't open the port.
			if !cfg.Get().SSH.Enabled || len(secrets.SSHKeys()) == 0 {
				return nil
			}
			return want()
		},
		Serve: func(l net.Listener, _ netx.Addr) error { return ssh.Serve(l) },
	}
	srv.Listening = func() []netip.AddrPort { return append(webUI.Open(), sshKeeper.Open()...) }

	awake := awakeSwitch{}
	apply := func() {
		awake.set(cfg.Get().KeepAwake)
		webUI.Refresh()
		sshKeeper.Refresh()
	}
	srv.Changed = apply
	awake.set(cfg.Get().KeepAwake)
	defer awake.set(false)

	var wg sync.WaitGroup
	wg.Go(func() { webUI.Run(ctx) })
	wg.Go(func() { sshKeeper.Run(ctx) })
	slog.Info("vmit started", "version", Version, "data", dir)
	<-ctx.Done()
	stop, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = hs.Shutdown(stop)
	wg.Wait()
	return nil
}

type awakeSwitch struct {
	mu   sync.Mutex
	stop func()
}

func (a *awakeSwitch) set(on bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if on && a.stop == nil {
		a.stop = power.KeepAwake()
	} else if !on && a.stop != nil {
		a.stop()
		a.stop = nil
	}
}
