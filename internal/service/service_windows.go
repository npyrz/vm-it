package service

import (
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const needAdmin = "this needs an administrator: right-click Terminal, choose \"Run as administrator\", and try again"

// BinaryPath is where the installed copy lives.
func BinaryPath() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "vmit", "vmit.exe")
}

func admin() bool { return windows.GetCurrentProcessToken().IsElevated() }

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func esc(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// taskXML describes a task that starts at boot as an ordinary user, without
// storing that user's password (S4U) and without administrator rights.
func taskXML(sid, exe, data string) string {
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>vmit: files, shell and vitals for this machine, in a browser. https://github.com/npyrz/vm-it</Description>
  </RegistrationInfo>
  <Triggers><BootTrigger><Enabled>true</Enabled></BootTrigger></Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>` + esc(sid) + `</UserId>
      <LogonType>S4U</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <StartWhenAvailable>true</StartWhenAvailable>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>7</Priority>
    <RestartOnFailure><Interval>PT1M</Interval><Count>999</Count></RestartOnFailure>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>` + esc(exe) + `</Command>
      <Arguments>` + esc(`serve --data "`+data+`" --log`) + `</Arguments>
    </Exec>
  </Actions>
</Task>`
}

// Install copies vmit into place and registers the task, replacing both if
// they exist. It touches nothing else on the machine.
func Install(o Options) error {
	if !admin() {
		return ErrNeedAdmin
	}
	if o.User != "" {
		return errors.New("--user is for Linux and macOS; on Windows, install from the account vmit should run as")
	}
	u, err := user.Current()
	if err != nil {
		return err
	}
	exe := BinaryPath()
	_ = os.Remove(PreviousPath())
	if Installed() {
		_ = Stop()
		if _, err := os.Stat(exe); err == nil {
			if err := copyFile(exe, PreviousPath()); err != nil {
				return err
			}
		}
	}
	if err := copyBinary(exe); err != nil {
		return err
	}
	f, err := os.CreateTemp("", "vmit-task-*.xml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	// schtasks wants UTF-16 with a byte order mark.
	raw := []byte{0xff, 0xfe}
	for _, c := range utf16.Encode([]rune(taskXML(u.Uid, exe, o.Data))) {
		raw = append(raw, byte(c), byte(c>>8))
	}
	if _, err := f.Write(raw); err != nil {
		f.Close()
		return err
	}
	f.Close()
	if err := run("schtasks", "/Create", "/TN", Name, "/XML", f.Name(), "/F"); err != nil {
		return err
	}
	if o.Firewall {
		if err := firewall(o, exe); err != nil {
			return fmt.Errorf("vmit is installed, but the firewall rule failed: %w", err)
		}
	}
	return Start()
}

// firewall lets in Tailscale addresses, plus the home network when asked.
func firewall(o Options, exe string) error {
	_ = run("netsh", "advfirewall", "firewall", "delete", "rule", "name="+Name)
	ports := fmt.Sprint(o.Port)
	if o.SSH != 0 {
		ports += fmt.Sprintf(",%d", o.SSH)
	}
	from := "100.64.0.0/10,fd7a:115c:a1e0::/48"
	if o.LAN {
		from += ",LocalSubnet"
	}
	return run("netsh", "advfirewall", "firewall", "add", "rule", "name="+Name, "dir=in", "action=allow",
		"protocol=TCP", "program="+exe, "localport="+ports, "remoteip="+from)
}

func Uninstall() error {
	if !admin() {
		return ErrNeedAdmin
	}
	if Installed() {
		_ = Stop()
		if err := run("schtasks", "/Delete", "/TN", Name, "/F"); err != nil {
			return err
		}
	}
	_ = run("netsh", "advfirewall", "firewall", "delete", "rule", "name="+Name)
	return nil
}

func Installed() bool { return exec.Command("schtasks", "/Query", "/TN", Name).Run() == nil }

// Blocked says what stopped the task from starting vmit, or "" if nothing did.
//
// Windows can let someone run vmit by hand and still refuse to start the same
// program in the background. The task then fails without a word, and the only
// trace outside the event log is the code it ended with.
func Blocked() string {
	out, err := exec.Command("schtasks", "/Query", "/TN", Name, "/V", "/FO", "CSV", "/NH").Output()
	if err != nil {
		return ""
	}
	switch lastResult(out) {
	case windows.ERROR_SYSTEM_INTEGRITY_POLICY_VIOLATION:
		if smartAppControl() {
			return "Smart App Control"
		}
		return "a Windows policy on this machine"
	case windows.ERROR_ACCESS_DISABLED_BY_POLICY:
		return "a Windows policy on this machine"
	case windows.ERROR_VIRUS_INFECTED:
		return "the antivirus on this machine"
	}
	return ""
}

// lastResult reads how a task last ended from schtasks' details. The headings
// are translated, so go by position: the seventh column is the result.
func lastResult(details []byte) windows.Errno {
	r := csv.NewReader(bytes.NewReader(details))
	r.LazyQuotes = true // schtasks doesn't escape the quotes in our command line
	row, err := r.Read()
	if err != nil || len(row) < 7 {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(row[6]), 0, 64)
	if err != nil || uint32(n)>>16 != 0x8007 { // only errors that came from Windows itself
		return 0
	}
	return windows.Errno(uint32(n) & 0xffff)
}

func smartAppControl() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\CI\Policy`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("VerifiedAndReputablePolicyState")
	return err == nil && v == 1 // 0 is off, 2 is only watching
}

func Start() error { return run("schtasks", "/Run", "/TN", Name) }
func Stop() error  { return run("schtasks", "/End", "/TN", Name) }
