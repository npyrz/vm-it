// Package vitals measures the machine without getting in its way. Nothing here
// starts another program, and sampling slows right down when nobody's looking.
package vitals

import (
	"cmp"
	"context"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
)

const (
	busyEvery = 2 * time.Second
	idleEvery = 30 * time.Second
	watchFor  = 20 * time.Second // how long one request counts as "someone's looking"
	keep      = 150              // samples of history
)

// Machine is what doesn't change while vmit runs.
type Machine struct {
	Host    string    `json:"host"`
	OS      string    `json:"os"`     // windows, linux, darwin
	System  string    `json:"system"` // "Ubuntu 24.04"
	Arch    string    `json:"arch"`
	CPU     string    `json:"cpu"`
	Cores   int       `json:"cores"`
	Threads int       `json:"threads"`
	Memory  uint64    `json:"memory"`
	Booted  time.Time `json:"booted"`
}

type Disk struct {
	Path  string `json:"path"`
	Total uint64 `json:"total"`
	Used  uint64 `json:"used"`
}

type Battery struct {
	Percent  int  `json:"percent"`
	Charging bool `json:"charging"`
	Plugged  bool `json:"plugged"`
}

type Sample struct {
	At   time.Time `json:"at"`
	CPU  float64   `json:"cpu"`  // percent of the whole machine
	Mem  float64   `json:"mem"`  // percent
	Down float64   `json:"down"` // bytes per second
	Up   float64   `json:"up"`
}

type Reading struct {
	Machine Machine   `json:"machine"`
	Now     Sample    `json:"now"`
	MemUsed uint64    `json:"memUsed"`
	Cores   []float64 `json:"cores"`
	Disks   []Disk    `json:"disks"`
	Battery *Battery  `json:"battery,omitempty"`
	TempC   float64   `json:"tempC,omitempty"`
	Time    string    `json:"time"` // the machine's own clock, with its offset
	History []Sample  `json:"history"`
}

type Sampler struct {
	mu      sync.Mutex
	machine Machine
	last    Reading
	hist    []Sample
	watched time.Time
	poke    chan struct{}

	prevAt     time.Time
	prevDown   uint64
	prevUp     uint64
	prevDisk   time.Time
	prevCPU    []cpu.TimesStat
	procPrev   map[int32]procTime
	procPrevAt time.Time
	procMu     sync.Mutex
}

func Start(ctx context.Context) *Sampler {
	s := &Sampler{machine: describe(), poke: make(chan struct{}, 1), procPrev: map[int32]procTime{}}
	s.sample()
	go func() {
		for {
			s.mu.Lock()
			every := idleEvery
			if time.Since(s.watched) < watchFor {
				every = busyEvery
			}
			s.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-s.poke:
				// Someone just opened the page: take a short sample right away.
				time.Sleep(250 * time.Millisecond)
			case <-time.After(every):
			}
			s.sample()
		}
	}()
	return s
}

func describe() Machine {
	m := Machine{OS: runtime.GOOS, Arch: runtime.GOARCH, Threads: runtime.NumCPU(), CPU: cpuName()}
	m.Host, _ = os.Hostname()
	if n, err := cpu.Counts(false); err == nil {
		m.Cores = n
	}
	if v, err := mem.VirtualMemory(); err == nil {
		m.Memory = v.Total
	}
	if b, err := host.BootTime(); err == nil {
		m.Booted = time.Unix(int64(b), 0).UTC()
	}
	m.System = systemName()
	return m
}

func (s *Sampler) Machine() Machine { return s.machine }

// Read returns the latest reading and marks the page as being watched.
func (s *Sampler) Read() Reading {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.watched) > watchFor {
		select {
		case s.poke <- struct{}{}:
		default:
		}
	}
	s.watched = time.Now()
	r := s.last
	r.History = slices.Clone(s.hist)
	r.Time = time.Now().Format(time.RFC3339)
	return r
}

func (s *Sampler) sample() {
	now := time.Now()
	r := Reading{Machine: s.machine, Now: Sample{At: now.UTC()}}

	if times, err := cpu.Times(true); err == nil {
		r.Cores = make([]float64, len(times))
		var sum float64
		for i := range times {
			if i < len(s.prevCPU) {
				r.Cores[i] = busy(s.prevCPU[i], times[i])
			}
			sum += r.Cores[i]
		}
		if len(times) > 0 {
			r.Now.CPU = sum / float64(len(times))
		}
		s.prevCPU = times
	}
	if v, err := mem.VirtualMemory(); err == nil {
		r.Now.Mem, r.MemUsed = v.UsedPercent, v.Used
	}
	if n, err := net.IOCounters(true); err == nil && len(n) > 0 {
		var down, up uint64
		for _, i := range n {
			if leaves(i.Name) {
				down, up = down+i.BytesRecv, up+i.BytesSent
			}
		}
		if secs := now.Sub(s.prevAt).Seconds(); !s.prevAt.IsZero() && secs > 0 && down >= s.prevDown && up >= s.prevUp {
			r.Now.Down, r.Now.Up = float64(down-s.prevDown)/secs, float64(up-s.prevUp)/secs
		}
		s.prevDown, s.prevUp, s.prevAt = down, up, now
	}
	r.Battery = battery()
	r.TempC = temperature()

	s.mu.Lock()
	r.Disks = s.last.Disks
	s.mu.Unlock()
	if now.Sub(s.prevDisk) > idleEvery {
		r.Disks = disks()
		s.prevDisk = now
	}

	s.mu.Lock()
	s.last = r
	if s.hist = append(s.hist, r.Now); len(s.hist) > keep {
		s.hist = slices.Clone(s.hist[len(s.hist)-keep:])
	}
	s.mu.Unlock()
}

func busy(a, b cpu.TimesStat) float64 {
	total := func(t cpu.TimesStat) float64 {
		return t.User + t.System + t.Idle + t.Nice + t.Iowait + t.Irq + t.Softirq + t.Steal
	}
	all, idle := total(b)-total(a), (b.Idle+b.Iowait)-(a.Idle+a.Iowait)
	if all <= 0 {
		return 0
	}
	return min(max((all-idle)/all*100, 0), 100)
}

func disks() []Disk {
	parts, err := disk.Partitions(false)
	if err != nil {
		return nil
	}
	out := []Disk{}
	seen := map[string]bool{}
	for _, p := range parts {
		// The same disk can be mounted in many places (containers, snaps).
		if seen[p.Device] || slices.Contains([]string{"squashfs", "iso9660", "tmpfs", "devtmpfs"}, p.Fstype) {
			continue
		}
		u, err := disk.Usage(p.Mountpoint)
		if err != nil || u.Total < 64<<20 {
			continue
		}
		seen[p.Device] = true
		out = append(out, Disk{Path: p.Mountpoint, Total: u.Total, Used: u.Used})
	}
	if len(out) == 0 { // inside a container there may be no "real" partition
		if u, err := disk.Usage("/"); err == nil {
			out = append(out, Disk{Path: "/", Total: u.Total, Used: u.Used})
		}
	}
	return out
}

// leaves says whether an interface's traffic leaves the machine by itself.
// Loopback doesn't, and what goes through a tunnel or a virtual switch is
// counted again on the real interface under it.
func leaves(name string) bool {
	name = strings.ToLower(name)
	if name == "lo" || name == "lo0" {
		return false
	}
	for _, p := range []string{"loopback", "docker", "br-", "bridge", "veth", "virbr", "utun", "tun", "tap", "wg", "tailscale", "zt"} {
		if strings.HasPrefix(name, p) {
			return false
		}
	}
	return true
}

// Process is one row of the task list.
type Process struct {
	PID     int32   `json:"pid"`
	Name    string  `json:"name"`
	CPU     float64 `json:"cpu"` // percent of the whole machine
	Memory  uint64  `json:"memory"`
	Started int64   `json:"started"` // ms since 1970; guards against reused PIDs
	Guarded bool    `json:"guarded"`
}

type procTime struct {
	started int64
	cpu     time.Duration
}

type rawProc struct {
	pid     int32
	name    string
	memory  uint64
	started int64
	cpu     time.Duration
}

// Processes lists what's running. CPU use is measured since the last call, or
// over a short moment when there wasn't one recently.
func (s *Sampler) Processes() ([]Process, error) {
	s.procMu.Lock()
	defer s.procMu.Unlock()
	if time.Since(s.procPrevAt) > time.Minute {
		raw, err := listProcesses()
		if err != nil {
			return nil, err
		}
		s.procPrev, s.procPrevAt = make(map[int32]procTime, len(raw)), time.Now()
		for _, r := range raw {
			s.procPrev[r.pid] = procTime{r.started, r.cpu}
		}
		time.Sleep(400 * time.Millisecond)
	}
	raw, err := listProcesses()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	span := now.Sub(s.procPrevAt)
	next := make(map[int32]procTime, len(raw))
	out := make([]Process, 0, len(raw))
	for _, r := range raw {
		p := Process{PID: r.pid, Name: r.name, Memory: r.memory, Started: r.started}
		if old, ok := s.procPrev[r.pid]; ok && old.started == r.started && span > 0 {
			p.CPU = max(float64(r.cpu-old.cpu)/float64(span)/float64(runtime.NumCPU())*100, 0)
		}
		next[r.pid] = procTime{r.started, r.cpu}
		out = append(out, p)
	}
	s.procPrev, s.procPrevAt = next, now
	slices.SortFunc(out, func(a, b Process) int {
		return cmp.Or(cmp.Compare(b.CPU, a.CPU), cmp.Compare(b.Memory, a.Memory), cmp.Compare(a.PID, b.PID))
	})
	return out, nil
}

// Find returns a running process, checking it's still the same one.
func Find(pid int32, started int64) (name string, ok bool) {
	raw, err := listProcesses()
	if err != nil {
		return "", false
	}
	for _, r := range raw {
		if r.pid == pid && r.started == started {
			return r.name, true
		}
	}
	return "", false
}
