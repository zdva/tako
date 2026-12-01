package monitor

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"

	"github.com/zdva/tako/internal/model"
)

// LocalID is the hub key for this computer. Saved host ids look like "h_"
// plus hex, so a local block does not share a series with an SSH host. It
// is not empty: an empty id means the monitor page is closed.
const LocalID model.ID = "local"

// LocalOS is the operating system this process is running on. The hub still
// probes the machine; this is only the hint a saved host would carry.
func LocalOS() model.OSKind {
	switch runtime.GOOS {
	case "darwin":
		return model.OSMacOS
	case "windows":
		return model.OSWindows
	default:
		return model.OSLinux
	}
}

// LocalExec runs a collector command on this computer, in its own process,
// not in a terminal. A non-zero exit is reported with the words "exited
// with status", as an SSH exec does, so the hub's probe can tell a machine
// without uname (Windows) from a command that never started.
func LocalExec(ctx context.Context, cmd string) ([]byte, error) {
	name, args := localShell(runtime.GOOS, cmd)
	// cmd is a collector script from this package, not something the user typed.
	c := exec.CommandContext(ctx, name, args...) //nolint:gosec // G204: collector script, not user input
	out, err := c.CombinedOutput()
	if err != nil {
		return out, localExecError(ctx, err)
	}
	return out, nil
}

// localShell is the shell that runs cmd the way an SSH exec would: sh on
// Unix, cmd on Windows. The collector commands are already written for that.
func localShell(goos, cmd string) (string, []string) {
	if goos == "windows" {
		return "cmd", []string{"/c", cmd}
	}
	return "sh", []string{"-c", cmd}
}

func localExecError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("running command: %w", context.Cause(ctx))
	}
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		return fmt.Errorf("running command: exited with status %d", ee.ExitCode())
	}
	return fmt.Errorf("running command: %w", err)
}
