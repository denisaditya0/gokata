//go:build !windows

package executor

import (
	"os/exec"
	"syscall"
)

// configureTermination puts the suite in its own process group, so a stop
// reaches helpers it spawned.
func configureTermination(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// gracefulStop asks the whole group to exit and reports whether the signal was
// sent.
func gracefulStop(cmd *exec.Cmd) bool {
	if cmd.Process == nil {
		return false
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) == nil
}

// forceStop kills the whole group.
func forceStop(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Process.Kill()
}
