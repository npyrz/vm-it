// Package power restarts, shuts down and sleeps the machine, keeps it awake,
// and wakes other machines over the network.
package power

import (
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strings"
)

const (
	Restart  = "restart"
	Shutdown = "shutdown"
	Sleep    = "sleep"
)

var ErrAction = errors.New("that isn't a power action")

// Runner is how a command gets run. Tests and dry runs swap it out, so nothing
// in the test suite can ever turn a machine off.
type Runner func(name string, args ...string) error

func Exec(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return errors.New(msg)
		}
	}
	return err
}

// Command returns what an action runs on an operating system. Restart and
// shutdown leave a few seconds so the reply can still reach the browser.
func Command(goos, action string) ([]string, error) {
	var c map[string][]string
	switch goos {
	case "windows":
		c = map[string][]string{
			Restart:  {"shutdown.exe", "/r", "/t", "5", "/c", "Restart requested in vmit"},
			Shutdown: {"shutdown.exe", "/s", "/t", "5", "/c", "Shutdown requested in vmit"},
			Sleep:    {"rundll32.exe", "powrprof.dll,SetSuspendState", "0,1,0"},
		}
	case "darwin":
		c = map[string][]string{
			Restart:  {"osascript", "-e", `tell application "System Events" to restart`},
			Shutdown: {"osascript", "-e", `tell application "System Events" to shut down`},
			Sleep:    {"pmset", "sleepnow"},
		}
	default:
		c = map[string][]string{
			Restart:  {"systemctl", "reboot"},
			Shutdown: {"systemctl", "poweroff"},
			Sleep:    {"systemctl", "suspend"},
		}
	}
	if cmd := c[action]; cmd != nil {
		return cmd, nil
	}
	return nil, ErrAction
}

func Do(run Runner, goos, action string) error {
	cmd, err := Command(goos, action)
	if err != nil {
		return err
	}
	return run(cmd[0], cmd[1:]...)
}

// MagicPacket is the Wake-on-LAN message for a network card.
func MagicPacket(mac string) ([]byte, error) {
	hw, err := net.ParseMAC(strings.TrimSpace(mac))
	if err != nil || len(hw) != 6 {
		return nil, fmt.Errorf("%q isn't a network card address like aa:bb:cc:dd:ee:ff", mac)
	}
	p := make([]byte, 0, 102)
	for range 6 {
		p = append(p, 0xff)
	}
	for range 16 {
		p = append(p, hw...)
	}
	return p, nil
}

// Wake broadcasts a magic packet on every home network this machine is on.
func Wake(mac string) error {
	packet, err := MagicPacket(mac)
	if err != nil {
		return err
	}
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	sent := false
	for _, ip := range append(broadcasts(), net.IPv4bcast) {
		if _, err := conn.WriteToUDP(packet, &net.UDPAddr{IP: ip, Port: 9}); err == nil {
			sent = true
		}
	}
	if !sent {
		return errors.New("this machine has no network to send the wake-up call on")
	}
	return nil
}

func broadcasts() (out []net.IP) {
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil {
				continue
			}
			ip, mask := n.IP.To4(), net.IP(n.Mask).To4()
			if mask == nil {
				continue
			}
			b := make(net.IP, 4)
			for k := range b {
				b[k] = ip[k] | ^mask[k]
			}
			out = append(out, b)
		}
	}
	return out
}
