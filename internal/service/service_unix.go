//go:build !windows

package service

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	needAdmin = "this needs root: run it again with sudo"
	unitPath  = "/etc/systemd/system/vmit.service"
	plistPath = "/Library/LaunchDaemons/io.github.npyrz.vmit.plist"
	label     = "io.github.npyrz.vmit"
)

// BinaryPath is where the installed copy lives.
func BinaryPath() string { return "/usr/local/bin/vmit" }

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// owner is the account vmit should run as: --user, or whoever ran sudo.
func owner(want string) (*user.User, error) {
	if want == "" {
		want = os.Getenv("SUDO_USER")
	}
	if want == "" || want == "root" && os.Getenv("SUDO_USER") == "" {
		return nil, errors.New("say which account vmit should run as, for example: vmit install --user pi")
	}
	return user.Lookup(want)
}

// DataFor is the settings folder of the account vmit will run as, which isn't
// root's even though root does the installing.
func DataFor(want string) (string, error) {
	u, err := owner(want)
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(u.HomeDir, "Library", "Application Support", "vmit"), nil
	}
	return filepath.Join(u.HomeDir, ".config", "vmit"), nil
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`).Replace(s) + `"`
}

func unit(u *user.User, data string) string {
	return `[Unit]
Description=vmit: files, shell and vitals for this machine, in a browser
Documentation=https://github.com/npyrz/vm-it
After=network.target

[Service]
User=` + u.Username + `
WorkingDirectory=` + strings.ReplaceAll(u.HomeDir, "%", "%%") + `
ExecStart=` + BinaryPath() + ` serve --data ` + quote(data) + `
Restart=always
RestartSec=5
Nice=5

[Install]
WantedBy=multi-user.target
`
}

func plist(u *user.User, data string) string {
	esc := func(s string) string {
		var b strings.Builder
		xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	args := ""
	for _, a := range []string{BinaryPath(), "serve", "--data", data, "--log"} {
		args += "    <string>" + esc(a) + "</string>\n"
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>` + label + `</string>
  <key>UserName</key><string>` + esc(u.Username) + `</string>
  <key>EnvironmentVariables</key><dict><key>HOME</key><string>` + esc(u.HomeDir) + `</string><key>USER</key><string>` + esc(u.Username) + `</string></dict>
  <key>ProgramArguments</key>
  <array>
` + args + `  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>Nice</key><integer>5</integer>
</dict>
</plist>
`
}

// Install copies vmit into place and registers the service, replacing both if
// they exist. It touches nothing else on the machine, firewall included.
func Install(o Options) error {
	if os.Geteuid() != 0 {
		return ErrNeedAdmin
	}
	u, err := owner(o.User)
	if err != nil {
		return err
	}
	if runtime.GOOS == "linux" {
		if _, err := os.Stat("/run/systemd/system"); err != nil {
			return errors.New("this Linux doesn't use systemd, so vmit can't set itself up to start at boot; run `vmit serve` from your own init system instead")
		}
	}
	if Installed() {
		_ = Stop()
	}
	if err := copyBinary(BinaryPath()); err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		return os.WriteFile(plistPath, []byte(plist(u, o.Data)), 0o644)
	}
	if err := os.WriteFile(unitPath, []byte(unit(u, o.Data)), 0o644); err != nil {
		return err
	}
	if err := run("systemctl", "daemon-reload"); err != nil {
		return err
	}
	return run("systemctl", "enable", Name)
}

func Uninstall() error {
	if os.Geteuid() != 0 {
		return ErrNeedAdmin
	}
	if !Installed() {
		return nil
	}
	_ = Stop()
	if runtime.GOOS == "darwin" {
		return os.Remove(plistPath)
	}
	_ = run("systemctl", "disable", Name)
	if err := os.Remove(unitPath); err != nil {
		return err
	}
	return run("systemctl", "daemon-reload")
}

func Installed() bool {
	path := unitPath
	if runtime.GOOS == "darwin" {
		path = plistPath
	}
	_, err := os.Stat(path)
	return err == nil
}

func Running() bool {
	if runtime.GOOS == "darwin" {
		return exec.Command("launchctl", "print", "system/"+label).Run() == nil
	}
	return exec.Command("systemctl", "is-active", "--quiet", Name).Run() == nil
}

func Start() error {
	if runtime.GOOS == "darwin" {
		return run("launchctl", "bootstrap", "system", plistPath)
	}
	return run("systemctl", "restart", Name)
}

func Stop() error {
	if runtime.GOOS == "darwin" {
		return run("launchctl", "bootout", "system/"+label)
	}
	return run("systemctl", "stop", Name)
}
