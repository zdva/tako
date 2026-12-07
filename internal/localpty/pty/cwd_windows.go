package pty

// Cwd reports nothing: Windows does not expose another process's working
// directory without reading its address space. Callers fall back to the
// directory the shell reported, or where it started.
func (*PTY) Cwd() (string, bool) { return "", false }
