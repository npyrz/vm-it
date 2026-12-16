package term

import (
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

// tree is a command and everything it starts. A job object holds most families
// together, even when a program in the middle has ended. But whatever the
// Microsoft Store's PowerShell starts isn't put in the job, so kill also looks
// for children by who started them.
type tree struct {
	job  windows.Handle
	root relative
}

type relative struct {
	pid  uint32
	h    windows.Handle
	born int64
}

// open gets hold of a process, so its number can't be given to another one.
func open(pid uint32) (relative, bool) {
	const want = windows.PROCESS_SET_QUOTA | windows.PROCESS_TERMINATE | windows.PROCESS_QUERY_LIMITED_INFORMATION
	h, err := windows.OpenProcess(want, false, pid)
	if err != nil {
		return relative{}, false
	}
	var born, ended, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &born, &ended, &kernel, &user); err != nil {
		windows.CloseHandle(h)
		return relative{}, false
	}
	return relative{pid, h, born.Nanoseconds()}, true
}

func family(cmd *exec.Cmd) *tree {
	t := &tree{}
	t.root, _ = open(uint32(cmd.Process.Pid))
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return t
	}
	if err := windows.AssignProcessToJobObject(job, t.root.h); err != nil {
		windows.CloseHandle(job)
		return t
	}
	t.job = job
	// If vmit itself ends, nothing is left to enforce the time limit.
	t.limit(windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE)
	return t
}

func (t *tree) limit(flags uint32) {
	var l windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	l.BasicLimitInformation.LimitFlags = flags
	_, _ = windows.SetInformationJobObject(t.job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&l)), uint32(unsafe.Sizeof(l)))
}

func (t *tree) kill() {
	if t.root.h == 0 { // it ended before anyone could get hold of it
		return
	}
	// More than once, as one may start another while this is looking.
	for range 5 {
		found := descendants(t.root)
		if t.job != 0 {
			_ = windows.TerminateJobObject(t.job, 1)
		}
		_ = windows.TerminateProcess(t.root.h, 1)
		alive := false
		for _, r := range found {
			if windows.TerminateProcess(r.h, 1) == nil {
				alive = true
			}
			windows.CloseHandle(r.h)
		}
		if !alive {
			return
		}
	}
}

// descendants finds the children of root, their children, and so on. The
// caller closes the handles.
func descendants(root relative) (out []relative) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	children := map[uint32][]uint32{}
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err := windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		children[e.ParentProcessID] = append(children[e.ParentProcessID], e.ProcessID)
	}
	seen := map[uint32]bool{root.pid: true}
	for next := []relative{root}; len(next) > 0; next = next[1:] {
		for _, pid := range children[next[0].pid] {
			if seen[pid] {
				continue
			}
			r, found := open(pid)
			if !found {
				continue
			}
			if r.born < next[0].born { // its real parent had the same number, long ago
				windows.CloseHandle(r.h)
				continue
			}
			seen[pid] = true
			out, next = append(out, r), append(next, r)
		}
	}
	return out
}

// letGo leaves anything still running alone from here on.
func (t *tree) letGo() {
	if t.job != 0 {
		t.limit(0)
		windows.CloseHandle(t.job)
	}
	if t.root.h != 0 {
		windows.CloseHandle(t.root.h)
	}
}
