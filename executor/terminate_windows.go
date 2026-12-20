//go:build windows

package executor

import (
	"os/exec"
	"strconv"
)

// configureTermination needs no process attributes: Windows has no job object
// here, so forceStop ends the tree explicitly.
func configureTermination(cmd *exec.Cmd) {}

// gracefulStop reports false: Windows has no SIGTERM, so the tree is killed.
func gracefulStop(cmd *exec.Cmd) bool { return false }

// forceStop ends the suite and any children taskkill can see.
func forceStop(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	pid := strconv.Itoa(cmd.Process.Pid)
	_ = exec.Command("taskkill", "/T", "/F", "/PID", pid).Run()
	_ = cmd.Process.Kill()
}
