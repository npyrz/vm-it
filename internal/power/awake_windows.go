package power

import (
	"runtime"

	"golang.org/x/sys/windows"
)

// KeepAwake stops the machine going to sleep by itself while vmit runs. It
// changes no power settings, so everything is back to normal when vmit stops.
func KeepAwake() (stop func()) {
	const continuous, system = 0x80000000, 0x00000001
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")
	done := make(chan struct{})
	go func() {
		// The request belongs to the thread that made it.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		proc.Call(uintptr(continuous | system))
		<-done
		proc.Call(uintptr(continuous))
	}()
	return func() { close(done) }
}
