//go:build !(darwin && !ios) && !(linux && !android) && !windows

package pty

// Cwd reports nothing on systems whose pseudo-terminal does not expose the
// child's working directory.
func (*PTY) Cwd() (string, bool) { return "", false }
