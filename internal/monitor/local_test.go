package monitor

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/zdva/tako/internal/model"
)

func TestLocalShell_UsesThePlatformShell(t *testing.T) {
	name, args := localShell("windows", "echo hi")
	if name != "cmd" || len(args) != 2 || args[0] != "/c" || args[1] != "echo hi" {
		t.Fatalf("windows: %s %q", name, args)
	}
	name, args = localShell("linux", "uname -s")
	if name != "sh" || len(args) != 2 || args[0] != "-c" || args[1] != "uname -s" {
		t.Fatalf("linux: %s %q", name, args)
	}
	name, _ = localShell("darwin", "uname -s")
	if name != "sh" {
		t.Fatalf("darwin shell %s", name)
	}
}

func TestLocalExec_RunsAndReportsTheExitStatus(t *testing.T) {
	out, err := LocalExec(t.Context(), "echo tako-local-exec")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "tako-local-exec") {
		t.Fatalf("output %q", out)
	}

	_, err = LocalExec(t.Context(), "exit 3")
	if err == nil || !strings.Contains(err.Error(), "exited with status 3") {
		t.Fatalf("err = %v, want an exit status the probe can recognise", err)
	}
}

func TestLocalExec_CancelledContextDoesNotRun(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	start := time.Now()
	_, err := LocalExec(ctx, "sleep 30")
	if time.Since(start) > time.Second {
		t.Fatalf("a cancelled exec took %s", time.Since(start))
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestLocalExec_LinuxCollectorReadsThisComputer(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the Linux collector reads /proc")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	probed, err := LocalExec(ctx, ProbeCommand)
	if err != nil {
		t.Fatal(err)
	}
	if got := DetectOS(probed, nil); got != model.OSLinux {
		t.Fatalf("probe %q -> %s", probed, got)
	}

	c := Linux{}
	var prev Raw
	var sample Sample
	deadline := time.Now().Add(3 * time.Second)
	for {
		out, err := LocalExec(ctx, c.Command())
		if err != nil {
			t.Fatalf("collector: %v\n%s", err, out)
		}
		sample, prev, err = c.Parse(out, prev, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if sample.Rates && sample.MemTotal > 0 && diskBytes(sample) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("local samples never showed memory, disk and a CPU rate: mem %d, disks %d, rates %v",
				sample.MemTotal, len(sample.Disks), sample.Rates)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if sample.CPU < 0 || sample.CPU > 100 {
		t.Fatalf("cpu %v", sample.CPU)
	}
	t.Logf("this computer: cpu %.1f%% mem %.1f%% disk %.1f%%", sample.CPU, sample.MemPercent(), sample.DiskMax())
}

func diskBytes(s Sample) uint64 {
	var n uint64
	for _, d := range s.Disks {
		n += d.Total
	}
	return n
}
