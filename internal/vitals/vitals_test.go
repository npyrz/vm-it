package vitals

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestReadingLooksLikeAMachine(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := Start(ctx)
	m := s.Machine()
	if m.CPU == "" || m.System == "" || m.Threads < 1 || m.Memory < 64<<20 || m.Booted.After(time.Now()) {
		t.Errorf("incomplete machine: %+v", m)
	}
	s.Read() // wakes the sampler
	time.Sleep(700 * time.Millisecond)
	r := s.Read()
	if len(r.History) < 2 {
		t.Fatalf("opening the page didn't trigger a fresh sample: %d in history", len(r.History))
	}
	if r.Now.CPU < 0 || r.Now.CPU > 100 || r.Now.Mem <= 0 || r.Now.Mem > 100 {
		t.Errorf("odd numbers: %+v", r.Now)
	}
	if len(r.Disks) == 0 || r.Disks[0].Used > r.Disks[0].Total {
		t.Errorf("odd disks: %+v", r.Disks)
	}
}

func TestTrafficIsCountedOnce(t *testing.T) {
	for name, want := range map[string]bool{
		"eth0": true, "wlp3s0": true, "en0": true, "Wi-Fi": true, "Ethernet 2": true,
		"lo": false, "lo0": false, "Loopback Pseudo-Interface 1": false, "tailscale0": false, "Tailscale": false,
		"utun4": false, "docker0": false, "vEthernet (WSL)": false,
	} {
		if leaves(name) != want {
			t.Errorf("%s: want %v", name, want)
		}
	}
}

func TestProcessesIncludeThisOne(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := Start(ctx)
	go func() { // keep busy, so even the very first list has CPU use to show
		for ctx.Err() == nil {
		}
	}()
	ps, err := s.Processes()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.PID != int32(os.Getpid()) {
			continue
		}
		if p.Name == "" || p.Memory == 0 || p.Started == 0 || p.CPU <= 0 {
			t.Fatalf("incomplete: %+v", p)
		}
		if _, ok := Find(p.PID, p.Started); !ok {
			t.Fatal("can't find this process again")
		}
		if _, ok := Find(p.PID, p.Started+1); ok {
			t.Fatal("a reused PID would be mistaken for the old process")
		}
		return
	}
	t.Fatal("this process isn't listed")
}

func BenchmarkSample(b *testing.B) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := Start(ctx)
	for b.Loop() {
		s.sample()
	}
}

func BenchmarkProcesses(b *testing.B) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := Start(ctx)
	for b.Loop() {
		s.Processes()
	}
}
