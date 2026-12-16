//go:build !windows

package vitals

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/process"
)

func cpuName() string {
	if info, err := cpu.Info(); err == nil && len(info) > 0 {
		return info[0].ModelName
	}
	return ""
}

func systemName() string {
	if raw, err := os.ReadFile("/etc/os-release"); err == nil {
		for line := range strings.Lines(string(raw)) {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "PRETTY_NAME="); ok {
				return strings.Trim(v, `"`)
			}
		}
	}
	name, _, version, err := host.PlatformInformation()
	if err != nil {
		return runtime.GOOS
	}
	if name == "darwin" {
		name = "macOS"
	}
	return strings.TrimSpace(name + " " + version)
}

func read(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func battery() *Battery {
	if runtime.GOOS == "darwin" {
		return macBattery()
	}
	dirs, _ := filepath.Glob("/sys/class/power_supply/*")
	var b *Battery
	plugged := false
	for _, d := range dirs {
		switch read(d + "/type") {
		case "Mains", "USB":
			plugged = plugged || read(d+"/online") == "1"
		case "Battery":
			// Wireless mice show up here too; only count the machine's own.
			pct, err := strconv.Atoi(read(d + "/capacity"))
			if err != nil || read(d+"/scope") == "Device" || b != nil {
				continue
			}
			st := read(d + "/status")
			b = &Battery{Percent: pct, Charging: st == "Charging", Plugged: st != "Discharging"}
		}
	}
	if b != nil && plugged {
		b.Plugged = true
	}
	return b
}

// macOS has no file to read, so ask pmset, but at most once a minute.
var mac struct {
	sync.Mutex
	at  time.Time
	val *Battery
}

var pmsetLine = regexp.MustCompile(`(\d+)%; ([a-zA-Z ]+);`)

func macBattery() *Battery {
	mac.Lock()
	defer mac.Unlock()
	if time.Since(mac.at) < time.Minute {
		return mac.val
	}
	mac.at, mac.val = time.Now(), nil
	out, err := exec.Command("pmset", "-g", "batt").Output()
	if err != nil {
		return nil
	}
	if m := pmsetLine.FindStringSubmatch(string(out)); m != nil {
		pct, _ := strconv.Atoi(m[1])
		mac.val = &Battery{Percent: pct, Charging: m[2] == "charging", Plugged: strings.Contains(string(out), "AC Power")}
	}
	return mac.val
}

// temperature is the hottest CPU-like sensor Linux reports, in Celsius.
func temperature() float64 {
	hottest := 0.0
	names, _ := filepath.Glob("/sys/class/hwmon/hwmon*/name")
	for _, n := range names {
		switch read(n) {
		case "coretemp", "k10temp", "zenpower", "cpu_thermal", "acpitz", "soc_thermal":
		default:
			continue
		}
		inputs, _ := filepath.Glob(filepath.Dir(n) + "/temp*_input")
		for _, i := range inputs {
			if v, err := strconv.ParseFloat(read(i), 64); err == nil && v/1000 < 130 {
				hottest = max(hottest, v/1000)
			}
		}
	}
	if hottest == 0 {
		if v, err := strconv.ParseFloat(read("/sys/class/thermal/thermal_zone0/temp"), 64); err == nil && v/1000 < 130 {
			hottest = v / 1000
		}
	}
	return hottest
}

func listProcesses() ([]rawProc, error) {
	ps, err := process.Processes()
	if err != nil {
		return nil, err
	}
	out := make([]rawProc, 0, len(ps))
	for _, p := range ps {
		name, err := p.Name()
		if err != nil {
			continue
		}
		r := rawProc{pid: p.Pid, name: name}
		r.started, _ = p.CreateTime()
		if m, err := p.MemoryInfo(); err == nil && m != nil {
			r.memory = m.RSS
		}
		if t, err := p.Times(); err == nil && t != nil {
			r.cpu = time.Duration((t.User + t.System) * float64(time.Second))
		}
		out = append(out, r)
	}
	return out, nil
}
