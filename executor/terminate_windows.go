//go:build windows

package executor

import (
	"context"
	"os/exec"
	"strconv"
	"time"
)

// configureTermination needs no process attributes: Windows has no job object
// here, so forceStop ends the tree explicitly.
func configureTermination(cmd *exec.Cmd) {}

// gracefulStop reports false: Windows has no SIGTERM, so the tree is killed.
func gracefulStop(cmd *exec.Cmd) bool { return false }

// forceStop ends the suite and any children taskkill can see. taskkill is
// bounded so a slow process table cannot delay a deadline; the direct child is
// always killed.
func forceStop(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	tree := exec.CommandContext(ctx, "taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	_ = tree.Run()
	cancel()
	_ = cmd.Process.Kill()
}
