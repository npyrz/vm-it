//go:build !windows

package term

import (
	"os/exec"
	"syscall"
)

func prepare(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// tree is a command and everything it starts, which share a process group.
type tree int

func family(cmd *exec.Cmd) tree { return tree(cmd.Process.Pid) }

func (t tree) kill()  { _ = syscall.Kill(-int(t), syscall.SIGKILL) }
func (t tree) letGo() {}
