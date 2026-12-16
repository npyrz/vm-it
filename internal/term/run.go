package term

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"runtime"
	"time"
)

// Run runs one command without a terminal, in the shell a person gets here,
// and sends everything it prints to out. When ctx ends, so does the command,
// along with whatever it started.
//
// left means the command is done but something it started is still going.
func Run(ctx context.Context, line, dir string, out io.Writer) (code int, left bool, err error) {
	path, _ := Shell()
	args := []string{"-l", "-c", line}
	if runtime.GOOS == "windows" {
		// Programs would otherwise write in whatever alphabet DOS used here.
		const utf8 = "try { [Console]::OutputEncoding = New-Object Text.UTF8Encoding $false } catch {}; "
		args = []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", utf8 + line}
	}
	cmd := exec.Command(path, args...)
	cmd.Dir, cmd.Env = dir, Env()
	cmd.Stdout, cmd.Stderr = out, out
	// Something left in the background can hold on to the output for ever.
	cmd.WaitDelay = 2 * time.Second
	prepare(cmd)
	if err := cmd.Start(); err != nil {
		return -1, false, err
	}
	all := family(cmd)
	killed := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { all.kill(); close(killed) })
	err = cmd.Wait()
	if !stop() {
		<-killed // it may still be looking for the last of them
	}
	all.letGo()
	var exit *exec.ExitError
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) && !errors.As(err, &exit) {
		return -1, false, err
	}
	return cmd.ProcessState.ExitCode(), errors.Is(err, exec.ErrWaitDelay), nil
}
