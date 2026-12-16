package server

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/guard"
	"github.com/npyrz/vm-it/internal/power"
	"github.com/npyrz/vm-it/internal/vitals"
)

func account() string {
	for _, k := range []string{"USER", "USERNAME", "LOGNAME"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

// macs are the network cards that could be woken over the home network.
func macs() []string {
	out := []string{}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		virtual := strings.HasPrefix(i.Name, "vEthernet") || strings.HasPrefix(i.Name, "docker") || strings.HasPrefix(i.Name, "br-")
		if virtual || i.Flags&net.FlagUp == 0 || len(i.HardwareAddr) != 6 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, isNet := a.(*net.IPNet); isNet && n.IP.To4() != nil && n.IP.IsPrivate() {
				out = append(out, i.HardwareAddr.String())
				break
			}
		}
	}
	return out
}

// systemSSH reports whether something already answers on the usual SSH port.
func systemSSH() bool {
	c, err := net.DialTimeout("tcp", "127.0.0.1:22", 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func (s *Server) me(w http.ResponseWriter, _ *http.Request) {
	c := s.Cfg.Get()
	listening := []string{}
	if s.Listening != nil {
		for _, a := range s.Listening() {
			listening = append(listening, a.String())
		}
	}
	send(w, map[string]any{
		"name": c.DisplayName(), "version": s.Version, "account": account(), "os": runtime.GOOS,
		"machine": s.Vitals.Machine(), "macs": macs(), "listening": listening, "dryRun": s.DryRun,
		"config": c, "configPath": s.Cfg.Path(),
		"ssh": map[string]any{"fingerprint": s.SSHFingerprint, "system": systemSSH()},
	})
}

func (s *Server) vitals(w http.ResponseWriter, _ *http.Request) { send(w, s.Vitals.Read()) }

func (s *Server) log(w http.ResponseWriter, _ *http.Request) { send(w, s.Log.Recent(500)) }

func (s *Server) processes(w http.ResponseWriter, _ *http.Request) {
	ps, err := s.Vitals.Processes()
	if err != nil {
		failed(w, err)
		return
	}
	g := s.Cfg.Get().Guard
	for i := range ps {
		ps[i].Guarded = protected(g, ps[i].PID, ps[i].Name)
	}
	send(w, ps)
}

// protected covers the guard list, vmit itself and the system's own first
// processes.
func protected(g config.Guard, pid int32, name string) bool {
	return pid <= 4 || int(pid) == os.Getpid() || int(pid) == os.Getppid() || guard.Process(g, name)
}

func (s *Server) endProcess(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PID     int32
		Started int64
	}
	if !take(w, r, &in) {
		return
	}
	name, found := vitals.Find(in.PID, in.Started)
	if !found {
		fail(w, http.StatusNotFound, errors.New("that process has already ended"))
		return
	}
	if protected(s.Cfg.Get().Guard, in.PID, name) {
		s.noteBad(r, "tried to end a guarded process", name)
		failed(w, guard.ErrProcess)
		return
	}
	p, err := os.FindProcess(int(in.PID))
	if err == nil {
		err = p.Kill()
	}
	if err != nil {
		failed(w, err)
		return
	}
	s.note(r, "ended a process", fmt.Sprintf("%s (%d)", name, in.PID))
	send(w, ok)
}

func (s *Server) power(w http.ResponseWriter, r *http.Request) {
	var in struct{ Action, Name string }
	if !take(w, r, &in) {
		return
	}
	c := s.Cfg.Get()
	if _, err := power.Command(runtime.GOOS, in.Action); err != nil {
		failed(w, err)
		return
	}
	if c.Guard.Power {
		s.noteBad(r, "tried a guarded power action", in.Action)
		failed(w, guard.ErrPower)
		return
	}
	// The name proves the person knows which machine is about to go dark.
	if !strings.EqualFold(strings.TrimSpace(in.Name), c.DisplayName()) {
		fail(w, http.StatusBadRequest, errors.New("type this machine's name to confirm"))
		return
	}
	run := s.Run
	if s.DryRun || run == nil {
		run = func(name string, args ...string) error {
			slog.Info("dry run, so not doing this", "command", strings.Join(append([]string{name}, args...), " "))
			return nil
		}
	}
	if in.Action == power.Sleep {
		// Sleeping can freeze this request halfway, so answer first.
		go func() {
			time.Sleep(time.Second)
			if err := power.Do(run, runtime.GOOS, in.Action); err != nil {
				slog.Error("couldn't sleep", "error", err)
			}
		}()
	} else if err := power.Do(run, runtime.GOOS, in.Action); err != nil {
		failed(w, err)
		return
	}
	s.note(r, "power", in.Action)
	send(w, map[string]bool{"ok": true, "dryRun": s.DryRun})
}

func (s *Server) wake(w http.ResponseWriter, r *http.Request) {
	var in struct{ MAC string }
	if !take(w, r, &in) {
		return
	}
	if _, err := power.MagicPacket(in.MAC); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := power.Wake(in.MAC); err != nil {
		failed(w, err)
		return
	}
	s.note(r, "sent a wake-up call", in.MAC)
	send(w, ok)
}
