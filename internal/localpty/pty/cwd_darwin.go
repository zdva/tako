//go:build !ios

package pty

import (
	"bytes"
	"syscall"
	"unsafe"
)

// proc_info call numbers (bsd/sys/proc_info.h). The libc wrapper
// proc_pidinfo is this syscall with PROC_INFO_CALL_PIDINFO.
const (
	procInfoCallPIDInfo  = 2
	procPidVnodePathInfo = 9
	// vnodeInfoSize is sizeof(struct vnode_info) on current macOS: the
	// current-directory path in struct proc_vnodepathinfo starts after it.
	// A newer kernel that moves the path fails the check below and Cwd
	// reports nothing, rather than a garbage directory.
	vnodeInfoSize = 152
	maxPathLen    = 1024
)

// Cwd returns the working directory of the process, from proc_pidinfo.
// ok is false when it cannot be known.
func (p *PTY) Cwd() (string, bool) {
	if p.cmd == nil || p.cmd.Process == nil {
		return "", false
	}
	var buf [vnodeInfoSize + maxPathLen + vnodeInfoSize + maxPathLen]byte
	r1, _, errno := syscall.Syscall6( //nolint:gosec // proc_info writes the vnode path into buf
		syscall.SYS_PROC_INFO,
		procInfoCallPIDInfo,
		uintptr(p.Pid()),
		procPidVnodePathInfo,
		0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if errno != 0 {
		return "", false
	}
	n := int(r1)
	if n <= vnodeInfoSize {
		return "", false
	}
	end := vnodeInfoSize + maxPathLen
	if end > n {
		end = n
	}
	raw := buf[vnodeInfoSize:end]
	if i := bytes.IndexByte(raw, 0); i >= 0 {
		raw = raw[:i]
	}
	if len(raw) == 0 || raw[0] != '/' {
		return "", false
	}
	return string(raw), true
}
