package ui_test

import (
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/zdva/tako/internal/model"
	"github.com/zdva/tako/internal/monitor"
	"github.com/zdva/tako/internal/settings"
)

// TestMonitor_LocalFooterShowsThisComputer is the regression for a local
// terminal whose footer stayed on em dashes. Sampling was wired only to SSH
// blocks, so CPU, memory and disk never arrived. The readings are this
// computer's, and an SSH block in the same window still uses its own session.
func TestMonitor_LocalFooterShowsThisComputer(t *testing.T) {
	localFix := monitorFixture(t, false)
	sshFix := monitorFixture(t, false)
	var localN, sshN atomic.Int32
	h := newHarness(t, harnessOpts{
		exec: func(cmd string) (string, int) {
			sshN.Add(1)
			return sshFix(cmd)
		},
		localExec: func(cmd string) (string, int) {
			localN.Add(1)
			return localFix(cmd)
		},
	})
	h.fastMonitor()
	if _, err := h.app.Model.OpenLocal(""); err != nil {
		t.Fatal(err)
	}
	h.waitFor("local footer percentages", func() bool {
		return readingsOnFooters(h, monitor.LocalID, 1)
	})
	if sshN.Load() != 0 {
		t.Fatalf("the local terminal ran %d commands on the SSH session", sshN.Load())
	}
	if localN.Load() == 0 {
		t.Fatal("the local terminal never sampled this computer")
	}
	for _, text := range h.tt.Texts() {
		if strings.HasSuffix(text, " ms") {
			t.Fatalf("a local footer shows a connection latency %q", text)
		}
	}
	if _, ok := h.tt.Find("Open the monitor of local"); !ok {
		t.Fatal("the local footer is not a monitor button")
	}

	hx, hy := h.headerPoint("local")
	h.tt.RightClickAt(hx, hy)
	h.tt.Frame()
	if menu := strings.Join(h.tt.Menu(), "|"); !strings.Contains(menu, "Open monitor") {
		t.Fatalf("block menu %q lacks Open monitor", menu)
	}
	h.tt.CloseMenu()

	r, ok := h.tt.Find("Open the monitor of local")
	if !ok {
		t.Fatal("local footer disappeared")
	}
	h.tt.ClickAt(r.X+r.W-8, r.Y+r.H/2)
	h.waitText("Back to terminals")
	if h.app.UI.MonitorOpen() != monitor.LocalID {
		t.Fatalf("monitor open on %q, want this computer", h.app.UI.MonitorOpen())
	}
	for _, want := range []string{"This computer", "Debian", "Disks", "About"} {
		if !h.tt.HasText(want) {
			t.Errorf("monitor page lacks %q; screen: %q", want, h.tt.Texts())
		}
	}
	h.click("Back to terminals")
	if h.app.UI.MonitorOpen() != "" {
		t.Fatal("the back button did not close the page")
	}

	h.press("monitor")
	h.waitText("This computer")
	if h.app.UI.MonitorOpen() != monitor.LocalID {
		t.Fatalf("shortcut opened %q", h.app.UI.MonitorOpen())
	}
	h.press("monitor")
	h.tt.Frame()
	if h.app.UI.MonitorOpen() != "" {
		t.Fatal("the shortcut did not close the page")
	}

	h.press("palette")
	h.waitText("Commands")
	h.tt.Type("This computer")
	h.tt.Frame()
	if !h.tt.HasText("Monitor This computer") {
		t.Fatalf("palette lacks the local monitor; screen: %q", h.tt.Texts())
	}
	h.tt.Key(0, ui.KeyEscape)
	h.waitGone("Commands")

	h.openAll(1)
	sshID := blockByName(h, "web-01").HostID
	h.waitFor("ssh footer percentages", func() bool {
		s := h.app.Monitor.Series(sshID)
		if s == nil {
			return false
		}
		for _, p := range s.Window(time.Minute, time.Now()) {
			if p.Rates && p.CPU > 0 && p.MemTotal > 0 && p.DiskMax() > 0 {
				return true
			}
		}
		return false
	})
	if sshN.Load() == 0 {
		t.Fatal("the SSH block did not sample")
	}
	if !h.app.Monitor.Watching(monitor.LocalID) {
		t.Fatal("opening an SSH block forgot this computer")
	}
	if _, ok := h.tt.Find("Open the monitor of web-01"); !ok {
		t.Fatal("the SSH footer is not a monitor button")
	}
	if _, ok := h.tt.Find("Open the monitor of local"); !ok {
		t.Fatal("the local footer disappeared beside the SSH block")
	}
}

// TestMonitor_LocalBlocksShareOneReading: two local terminals are one
// machine, and closing the last one stops sampling.
func TestMonitor_LocalBlocksShareOneReading(t *testing.T) {
	fix := monitorFixture(t, false)
	h := newHarness(t, harnessOpts{localExec: func(cmd string) (string, int) { return fix(cmd) }})
	h.fastMonitor()
	if _, err := h.app.Model.OpenLocal(""); err != nil {
		t.Fatal(err)
	}
	if _, err := h.app.Model.OpenLocal(""); err != nil {
		t.Fatal(err)
	}
	h.waitFor("both footers show the same reading", func() bool {
		return readingsOnFooters(h, monitor.LocalID, 2)
	})
	if n := countNamed(h, "Open the monitor of local"); n != 2 {
		t.Fatalf("%d local footers, want 2", n)
	}

	h.app.Model.CloseBlock(h.app.Model.Blocks()[0])
	h.waitFor("the remaining footer", func() bool {
		return h.app.Monitor.Watching(monitor.LocalID) && readingsOnFooters(h, monitor.LocalID, 1)
	})

	h.press("monitor")
	h.waitText("This computer")
	h.app.Model.CloseBlock(h.app.Model.Blocks()[0])
	h.tt.Frame()
	if h.app.Monitor.Watching(monitor.LocalID) {
		t.Fatal("closing the last local block kept the series")
	}
	if h.app.UI.MonitorOpen() != "" {
		t.Fatal("the monitor page stayed open after the last local block closed")
	}
}

// TestMonitor_LocalOffDoesNotSample: a switched-off monitor still draws the
// local footer, and does not run a collector command.
func TestMonitor_LocalOffDoesNotSample(t *testing.T) {
	fix := monitorFixture(t, false)
	var samples atomic.Int32
	h := newHarness(t, harnessOpts{localExec: func(cmd string) (string, int) {
		if cmd == (monitor.Linux{}).Command() {
			samples.Add(1)
		}
		return fix(cmd)
	}})
	if err := h.app.Settings.Update(func(v *settings.Values) {
		v.Monitor.Off = true
		v.Monitor.IntervalSec = 1
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.app.Model.OpenLocal(""); err != nil {
		t.Fatal(err)
	}
	h.waitFor("a local block", func() bool { return len(h.app.Model.Blocks()) == 1 })
	for range 6 {
		time.Sleep(300 * time.Millisecond)
		h.tt.Frame()
	}
	if n := samples.Load(); n != 0 {
		t.Fatalf("a switched-off monitor sampled this computer %d times", n)
	}
	for _, label := range []string{"CPU", "Mem", "Disk"} {
		if !h.tt.HasText(label) {
			t.Errorf("footer label %q missing", label)
		}
	}
	if !h.tt.HasText("—") {
		t.Fatal("an off monitor showed numbers instead of dashes")
	}
	if _, ok := h.tt.Find("Open the monitor of local"); !ok {
		t.Fatal("the footer is hidden while monitoring is off")
	}
}

// readingsOnFooters reports whether id's latest CPU, memory and disk
// percentages are each on screen once per footer. A dash is not a percentage.
func readingsOnFooters(h *harness, id model.ID, footers int) bool {
	s := h.app.Monitor.Series(id)
	if s == nil {
		return false
	}
	p, ok := s.Latest()
	if !ok || !p.Rates || p.CPU <= 0 || p.MemTotal == 0 || p.DiskMax() <= 0 {
		return false
	}
	want := map[string]int{}
	for _, v := range []float64{p.CPU, p.MemPercent(), p.DiskMax()} {
		want[fmt.Sprintf("%d%%", int(math.Round(v)))] += footers
	}
	for text, n := range want {
		if countExact(h, text) != n {
			return false
		}
	}
	return true
}

func countExact(h *harness, text string) int {
	n := 0
	for _, got := range h.tt.Texts() {
		if got == text {
			n++
		}
	}
	return n
}

func countNamed(h *harness, name string) int {
	n := 0
	for _, info := range h.tt.AccessAll() {
		if info.Name == name {
			n++
		}
	}
	return n
}
