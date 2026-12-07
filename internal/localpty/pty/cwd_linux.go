//go:build !android

package pty

import (
	"os"
	"strconv"
)

// Cwd returns the working directory of the process, as Linux reports it
// through /proc. ok is false when the process has not started, has exited,
// or the kernel does not expose the directory.
func (p *PTY) Cwd() (string, bool) {
	if p.cmd == nil || p.cmd.Process == nil {
		return "", false
	}
	dir, err := os.Readlink("/proc/" + strconv.Itoa(p.Pid()) + "/cwd")
	if err != nil || dir == "" {
		return "", false
	}
	return dir, true
}
