//go:build !windows

package power

import (
	"context"
	"os/exec"
	"runtime"
)

// KeepAwake stops the machine going to sleep by itself while vmit runs. It
// changes no power settings, so everything is back to normal when vmit stops.
func KeepAwake() (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.CommandContext(ctx, "caffeinate", "-is")
	} else {
		cmd = exec.CommandContext(ctx, "systemd-inhibit", "--what=idle:sleep:handle-lid-switch",
			"--who=vmit", "--why=This machine is used remotely", "sleep", "infinity")
	}
	if cmd.Start() == nil {
		go cmd.Wait()
	}
	return cancel
}
