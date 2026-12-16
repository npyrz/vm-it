package vitals

import (
	"errors"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	kernel32      = windows.NewLazySystemDLL("kernel32.dll")
	getPower      = kernel32.NewProc("GetSystemPowerStatus")
	getProcMemory = kernel32.NewProc("K32GetProcessMemoryInfo")
)

func regString(path, name string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue(name)
	return v
}

func cpuName() string {
	return regString(`HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "ProcessorNameString")
}

func systemName() string {
	v := windows.RtlGetVersion()
	// Windows 11 still calls itself 10 in the registry; the build tells.
	name := "Windows 10"
	if v.BuildNumber >= 22000 {
		name = "Windows 11"
	}
	if v.ProductType != 1 {
		name = "Windows Server"
	}
	if d := regString(`SOFTWARE\Microsoft\Windows NT\CurrentVersion`, "DisplayVersion"); d != "" {
		name += " " + d
	}
	return fmt.Sprintf("%s (build %d)", name, v.BuildNumber)
}

func battery() *Battery {
	var st struct {
		ACLine, Flag, Percent, Saver byte
		Life, Full                   uint32
	}
	if r, _, _ := getPower.Call(uintptr(unsafe.Pointer(&st))); r == 0 {
		return nil
	}
	if st.Flag&128 != 0 || st.Percent == 255 { // no battery, or unknown
		return nil
	}
	return &Battery{Percent: int(st.Percent), Charging: st.Flag&8 != 0, Plugged: st.ACLine == 1}
}

// Windows only gives temperatures to administrators, through slow queries.
func temperature() float64 { return 0 }

type memCounters struct {
	cb, faults                       uint32
	peakWorking, working             uintptr
	peakPaged, paged, peakNon, nonPg uintptr
	pagefile, peakPagefile           uintptr
}

// listProcesses takes one snapshot of everything, then asks each process for
// its times and memory. Processes of other accounts may not answer.
func listProcesses() ([]rawProc, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	var out []rawProc
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID == 0 {
			continue
		}
		p := rawProc{pid: int32(e.ProcessID), name: windows.UTF16ToString(e.ExeFile[:])}
		if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, e.ProcessID); err == nil {
			var created, exited, kernel, user windows.Filetime
			if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) == nil {
				p.started = created.Nanoseconds() / 1e6
				p.cpu = span(kernel) + span(user)
			}
			var mc memCounters
			mc.cb = uint32(unsafe.Sizeof(mc))
			if r, _, _ := getProcMemory.Call(uintptr(h), uintptr(unsafe.Pointer(&mc)), uintptr(mc.cb)); r != 0 {
				p.memory = uint64(mc.working)
			}
			windows.CloseHandle(h)
		}
		out = append(out, p)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return out, nil
}

// span reads a FILETIME that holds a length of time, in 100 ns steps.
func span(f windows.Filetime) time.Duration {
	return time.Duration(uint64(f.HighDateTime)<<32|uint64(f.LowDateTime)) * 100
}
