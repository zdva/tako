package ui_test

import (
	"context"
	"fmt"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/zdva/tako/internal/model"
	"github.com/zdva/tako/internal/monitor"
	"github.com/zdva/tako/internal/settings"
	"github.com/zdva/tako/internal/transfer"
	"github.com/zdva/tako/internal/transport"
)

// monitorFixture answers the collector's commands with recorded Linux output
// and, for the GPU machine, the NVIDIA section.
func monitorFixture(t *testing.T, gpu bool, steady ...bool) func(string) (string, int) {
	t.Helper()
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join("..", "monitor", "testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	one, two, info, nv := read("linux-1.txt"), read("linux-2.txt"), read("linux-info.txt"), read("nvidia-8.txt")
	var n atomic.Int32
	return func(cmd string) (string, int) {
		switch cmd {
		case monitor.ProbeCommand:
			return "Linux\n", 0
		case monitor.Linux{}.InfoCommand():
			return info, 0
		case monitor.Linux{}.Command():
			out := one
			if n.Add(1)%2 == 0 && len(steady) == 0 {
				out = two
			}
			if gpu {
				out += "##NVIDIA\n" + nv
			}
			return out, 0
		}
		return "ran: " + cmd + "\n", 0
	}
}

// fastMonitor samples every second.
func (h *harness) fastMonitor() {
	h.t.Helper()
	err := h.app.Settings.Update(func(v *settings.Values) { v.Monitor.IntervalSec = 1 })
	if err != nil {
		h.t.Fatal(err)
	}
}

// seedHistory fills a host's series with a day-in-the-life of the last
// minutes, so charts have something to show.
func (h *harness) seedHistory(id model.ID, n int, gpu bool) {
	h.t.Helper()
	s := h.app.Monitor.Series(id)
	if s == nil {
		h.t.Fatal("host is not watched")
	}
	now := time.Now()
	for i := range n {
		f := float64(i)
		p := monitor.Sample{
			At:      now.Add(-time.Duration(n-i) * time.Second),
			Rates:   true,
			CPU:     55 + 25*sin(f/9) + 6*sin(f/2.3),
			MemUsed: 58 << 30, MemTotal: 128 << 30, MemCached: 20 << 30,
			DiskRead: 40e6 + 20e6*sin(f/7), DiskWrite: 25e6 + 10e6*sin(f/5), DiskSplit: true,
			NetRx: 300e6 + 120e6*sin(f/11), NetTx: 80e6 + 30e6*sin(f/6),
			Disks: []monitor.Disk{{Mount: "/", Total: 500 << 30, Used: 220 << 30}, {Mount: "/data", Total: 7 << 40, Used: 6 << 40}},
		}
		p.CPUUser, p.CPUSystem = p.CPU*0.7, p.CPU*0.3
		if gpu {
			for g := range 8 {
				p.GPUs = append(p.GPUs, monitor.GPU{
					Index: g, Name: "NVIDIA A100-SXM4-80GB",
					Util: min(max(78+18*sin(f/8+float64(g)), 5), 100), MemUsed: uint64(52+g) << 30, MemTotal: 80 << 30, TempC: 60 + float64(g),
				})
			}
		}
		s.Add(p)
	}
}

func TestMonitor_FooterBarsFollowTheMachine(t *testing.T) {
	h := newHarness(t, harnessOpts{exec: monitorFixture(t, false)})
	h.fastMonitor()
	h.openAll(1)
	id := blockByName(h, "web-01").HostID
	h.waitFor("two samples", func() bool {
		s := h.app.Monitor.Series(id)
		if s == nil {
			return false
		}
		for _, p := range s.Window(time.Minute, time.Now()) {
			if p.Rates && p.CPU > 0 {
				return true
			}
		}
		return false
	})
	h.app.Monitor.SetPaused(true)
	h.seedHistory(id, 60, true)
	h.waitFor("footer shows percentages", func() bool { return h.tt.HasText("GPU") && h.tt.HasText("%") })
	h.shot("footer-bars")
}

func TestMonitor_PageOpensFromFooterAndCloses(t *testing.T) {
	h := newHarness(t, harnessOpts{exec: monitorFixture(t, true)})
	h.fastMonitor()
	h.openAll(2)
	id := blockByName(h, "web-01").HostID
	h.waitFor("info", func() bool {
		s := h.app.Monitor.Series(id)
		if s == nil {
			return false
		}
		_, ok := s.Info()
		return ok
	})
	h.seedHistory(id, 280, true)
	h.app.Monitor.SetPaused(true)
	h.tt.Advance(600 * time.Millisecond) // blocks settle into place
	h.tt.Frame()
	r, ok := h.tt.Find("Open the monitor of web-01")
	if !ok {
		t.Fatal("no footer on web-01")
	}
	h.tt.ClickAt(r.X+r.W-8, r.Y+r.H/2)
	h.waitText("Back to terminals")
	if h.app.UI.MonitorOpen() != id {
		t.Fatalf("monitor open on %q, want %q", h.app.UI.MonitorOpen(), id)
	}
	for _, want := range []string{"web-01", "GPU", "Disks", "About", "5 min", "nothing is installed on the server"} {
		if !h.tt.HasText(want) {
			t.Errorf("monitor page lacks %q; screen: %q", want, h.tt.Texts())
		}
	}
	h.shot("monitor-page")
	h.click("1 h")
	h.shot("monitor-page-1h")
	h.click("Back to terminals")
	if h.app.UI.MonitorOpen() != "" || h.tt.HasText("Back to terminals") {
		t.Fatal("the back button did not close the page")
	}
}

func TestMonitor_ThresholdColors(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	for p, want := range map[float64]string{10: "green", 69.9: "green", 70: "amber", 89: "amber", 90: "red", 100: "red"} {
		if got := h.app.UI.Level(p); got != want {
			t.Errorf("level(%v) = %s, want %s", p, got, want)
		}
	}
	if err := h.app.Settings.Update(func(v *settings.Values) { v.Monitor.WarnPct, v.Monitor.CritPct = 40, 60 }); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[float64]string{39: "green", 40: "amber", 60: "red"} {
		if got := h.app.UI.Level(p); got != want {
			t.Errorf("custom level(%v) = %s, want %s", p, got, want)
		}
	}
}

func TestMonitor_OffStopsSampling(t *testing.T) {
	var calls atomic.Int32
	base := monitorFixture(t, false)
	h := newHarness(t, harnessOpts{exec: func(cmd string) (string, int) {
		if cmd == (monitor.Linux{}).Command() {
			calls.Add(1)
		}
		return base(cmd)
	}})
	if err := h.app.Settings.Update(func(v *settings.Values) { v.Monitor.Off, v.Monitor.IntervalSec = true, 1 }); err != nil {
		t.Fatal(err)
	}
	h.openAll(1)
	for range 6 {
		time.Sleep(300 * time.Millisecond)
		h.tt.Frame()
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("a switched-off monitor still sampled %d times", n)
	}
}

// homes gives every host (and this computer) its own folder on this
// computer, so the transfer sheet can be driven without SFTP.
type homes struct {
	byHost map[model.ID]string
	local  string
}

func (p homes) Endpoint(_ context.Context, l transfer.Location) (transfer.Endpoint, error) {
	home := p.local
	if l.Host != "" {
		home = p.byHost[l.Host]
	}
	return homeEndpoint{Endpoint: transfer.Local(), home: home}, nil
}

func (p homes) Reset(transfer.Location) {}

// countingFiles counts directory listings and can hold the first read of a
// file whose name starts with "hold-", so a test can watch the queue tick
// without the job finishing.
type countingFiles struct {
	inner homes
	reads *atomic.Int32
	hold  <-chan struct{}
}

var _ transfer.Provider = (*countingFiles)(nil)

func (c *countingFiles) Endpoint(ctx context.Context, l transfer.Location) (transfer.Endpoint, error) {
	ep, err := c.inner.Endpoint(ctx, l)
	if err != nil {
		return nil, err
	}
	return countingEndpoint{Endpoint: ep, reads: c.reads, hold: c.hold}, nil
}

func (c *countingFiles) Reset(l transfer.Location) { c.inner.Reset(l) }

type countingEndpoint struct {
	transfer.Endpoint
	reads *atomic.Int32
	hold  <-chan struct{}
}

func (e countingEndpoint) FS() transport.FS {
	return countingFS{FS: e.Endpoint.FS(), reads: e.reads, hold: e.hold}
}

type countingFS struct {
	transport.FS
	reads *atomic.Int32
	hold  <-chan struct{}
}

func (f countingFS) ReadDir(name string) ([]fs.FileInfo, error) {
	if f.reads != nil {
		f.reads.Add(1)
	}
	return f.FS.ReadDir(name)
}

func (f countingFS) Open(name string) (transport.File, error) {
	file, err := f.FS.Open(name)
	if err != nil || f.hold == nil || !strings.HasPrefix(filepath.Base(name), "hold-") {
		return file, err
	}
	return &holdFile{File: file, hold: f.hold}, nil
}

// holdFile blocks its first read until hold is closed.
type holdFile struct {
	transport.File
	hold <-chan struct{}
	once sync.Once
}

func (f *holdFile) Read(p []byte) (int, error) {
	f.once.Do(func() { <-f.hold })
	return f.File.Read(p)
}

type homeEndpoint struct {
	transfer.Endpoint
	home string
}

func (e homeEndpoint) FS() transport.FS { return homeFS{FS: e.Endpoint.FS(), home: e.home} }

type homeFS struct {
	transport.FS
	home string
}

func (f homeFS) Home() (string, error) { return f.home, nil }

// Open slows down files whose name starts with "slow", so a job stays
// running long enough to be seen and paused.
func (f homeFS) Open(name string) (transport.File, error) {
	file, err := f.FS.Open(name)
	if err != nil || !strings.HasPrefix(filepath.Base(name), "slow") {
		return file, err
	}
	return slowFile{File: file}, nil
}

type slowFile struct{ transport.File }

func (f slowFile) Read(p []byte) (int, error) {
	time.Sleep(4 * time.Millisecond)
	return f.File.Read(p[:min(len(p), 64<<10)])
}

func write(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", size)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// transferHarness has two hosts with a folder each.
func transferHarness(t *testing.T) (h *harness, src, dst, local string) {
	t.Helper()
	root := t.TempDir()
	src, dst, local = filepath.Join(root, "web-01"), filepath.Join(root, "web-02"), filepath.Join(root, "me")
	for _, d := range []string{src, dst, local} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := homes{byHost: map[model.ID]string{}, local: local}
	h = newHarness(t, harnessOpts{files: files})
	h.openAll(2)
	files.byHost[blockByName(h, "web-01").HostID] = src
	files.byHost[blockByName(h, "web-02").HostID] = dst
	return h, src, dst, local
}

func (h *harness) openSheetFrom(name string) {
	h.t.Helper()
	h.app.UI.OpenTransfer(blockByName(h, name).HostID)
	h.waitText("File transfer")
}

func TestTransfer_SheetCopiesBetweenServers(t *testing.T) {
	h, src, dst, _ := transferHarness(t)
	write(t, filepath.Join(src, "backup.tar"), 3<<20)
	write(t, filepath.Join(src, "logs", "a.log"), 1000)
	h.openSheetFrom("web-01")
	h.waitText("backup.tar")
	for _, want := range []string{"Source", "Target", "Via this computer", "Direct scp / rsync", "Transfer queue", "Select files on the left"} {
		if !h.tt.HasText(want) {
			t.Errorf("the sheet lacks %q; screen: %q", want, h.tt.Texts())
		}
	}
	h.click("backup.tar")
	h.waitText("Selected 1")
	h.shot("transfer-select")
	h.click("Start transfer  ↵")
	h.waitFor("the job to finish", func() bool { return h.tt.HasText("Size matches") })
	got, err := os.ReadFile(filepath.Join(dst, "backup.tar"))
	if err != nil || len(got) != 3<<20 {
		t.Fatalf("the copy: %d bytes, %v", len(got), err)
	}
	if !h.tt.HasText("Server to server") {
		t.Fatal("the job has no server-to-server tag")
	}
	h.shot("transfer-done")
	h.click("Clear finished")
	h.waitFor("an empty queue", func() bool { return h.tt.HasText("Nothing is being transferred") })
}

func TestTransfer_ConflictAsksAndOverwrite(t *testing.T) {
	h, src, dst, _ := transferHarness(t)
	write(t, filepath.Join(src, "same.bin"), 2000)
	write(t, filepath.Join(dst, "same.bin"), 10)
	h.openSheetFrom("web-01")
	h.waitText("same.bin")
	h.click("same.bin")
	h.click("Start transfer  ↵")
	h.waitText("already exists")
	h.shot("transfer-conflict")
	h.click("Overwrite")
	h.waitFor("the job to finish", func() bool { return h.tt.HasText("Size matches") })
	if fi, err := os.Stat(filepath.Join(dst, "same.bin")); err != nil || fi.Size() != 2000 {
		t.Fatalf("after overwrite: %v, %v", fi, err)
	}
}

func TestTransfer_DropUploadsAndDirectIsOffByDefault(t *testing.T) {
	h, _, dst, local := transferHarness(t)
	write(t, filepath.Join(local, "notes.txt"), 500)
	h.openSheetFrom("web-01")
	h.waitText("Target")

	// Direct mode refuses until the setting allows it.
	h.click("Direct scp / rsync")
	h.waitText("Direct mode is off")
	if h.tt.HasText("Direct mode needs") {
		t.Fatal("the wrong reason for refusing direct mode")
	}

	r, ok := h.tt.Find("Target")
	if !ok {
		t.Fatal("no target pane")
	}
	if !h.tt.DropFiles(r.X+100, r.Y+120, filepath.Join(local, "notes.txt")) {
		t.Fatal("the target pane took no dropped files")
	}
	h.waitFor("the upload", func() bool {
		_, err := os.Stat(filepath.Join(dst, "notes.txt"))
		return err == nil
	})
	h.waitFor("the upload tag", func() bool { return h.tt.HasText("Upload") })
}

func TestTransfer_SettingsReachTheQueue(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.app.UI.OpenTransfer("")
	h.waitText("File transfer")
	h.tt.Key(0, ui.KeyEscape)
	h.tt.Frame()
	if h.tt.HasText("File transfer") {
		t.Fatal("Escape did not close the sheet")
	}
}

func sin(x float64) float64 { return math.Sin(x) }

func TestTransfer_QueueShowsRunningPausedAndDone(t *testing.T) {
	h, src, dst, local := transferHarness(t)
	write(t, filepath.Join(src, "slow-a.dump"), 60<<20)
	write(t, filepath.Join(src, "slow-b.dump"), 60<<20)
	write(t, filepath.Join(src, "small.cfg"), 2000)
	write(t, filepath.Join(local, "notes.txt"), 500)
	h.openSheetFrom("web-01")
	h.waitText("slow-a.dump")
	for _, name := range []string{"slow-a.dump", "slow-b.dump", "small.cfg"} {
		h.click(name)
	}
	h.click("Start transfer  ↵")
	h.waitFor("progress text", func() bool { return h.tt.HasText("Running 2") || h.tt.HasText("Running 3") })
	h.waitFor("small file done", func() bool { _, err := os.Stat(filepath.Join(dst, "small.cfg")); return err == nil })

	jobs := h.app.Transfers.Snapshot()
	var paused int
	for _, j := range jobs {
		if j.Name == "slow-b.dump" {
			paused = j.ID
		}
	}
	if err := h.app.Transfers.Pause(paused); err != nil {
		t.Fatal(err)
	}
	h.waitFor("a paused row", func() bool { return h.tt.HasText("Paused 1") })
	if !h.tt.HasText("Paused · can resume from") && !h.tt.HasText("Network lost") {
		t.Fatalf("the paused row does not say how far it got; screen: %q", h.tt.Texts())
	}
	h.shot("transfer-queue")
	h.click(fmt.Sprintf("Resume %d", paused))
	h.waitFor("running again", func() bool { return h.tt.HasText("Running 2") })
	for _, j := range h.app.Transfers.Snapshot() {
		_ = h.app.Transfers.Cancel(j.ID)
	}
	h.waitFor("canceled rows", func() bool { return h.tt.HasText("Canceled") })
}

// report makes the shell of a block announce its folder with OSC 7, as a
// shell with the hook does (the test server echoes what it is sent).
func (h *harness) report(name, dir string) {
	h.t.Helper()
	b := blockByName(h, name)
	// MyGo keeps the URL path. A Windows directory needs a leading slash
	// (file://host/C:/...) or the path is not a drive.
	p := filepath.ToSlash(dir)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := (&url.URL{Scheme: "file", Host: "localhost", Path: p}).String()
	if _, err := b.Write([]byte("\x1b]7;" + u + "\x07")); err != nil {
		h.t.Fatal(err)
	}
	h.waitFor("the folder of "+name, func() bool { return b.ActiveTab().Dir() == dir })
}

func TestTransfer_DefaultFoldersFollowOSC7(t *testing.T) {
	h, src, dst, _ := transferHarness(t)
	srcDir, dstDir := filepath.Join(src, "my backups"), filepath.Join(dst, "restore")
	for _, d := range []string{srcDir, dstDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	h.report("web-01", srcDir)
	h.report("web-02", dstDir)
	h.openSheetFrom("web-01")
	h.waitFor("the folders", func() bool { return !h.tt.HasText("Loading…") })
	gotSrc, gotDst := h.app.UI.PaneFolders()
	if gotSrc != srcDir || gotDst != dstDir {
		t.Fatalf("folders = %q, %q; want %q, %q", gotSrc, gotDst, srcDir, dstDir)
	}
	h.shot("transfer-osc7-folders")
}

func (h *harness) countText(s string) int {
	h.t.Helper()
	n := 0
	for _, text := range h.tt.Texts() {
		if text == s {
			n++
		}
	}
	return n
}

func TestTransfer_FinishedCopyRefreshesVisibleDestinations(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "web-01")
	dst := filepath.Join(root, "web-02")
	local := filepath.Join(root, "me")
	elsewhere := filepath.Join(root, "elsewhere")
	for _, d := range []string{src, dst, local, elsewhere} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(src, "old.txt"), 8)
	write(t, filepath.Join(local, "hold-note.txt"), 32)
	write(t, filepath.Join(local, "extra.txt"), 16)
	write(t, filepath.Join(local, "side.txt"), 16)
	hold := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(hold) }) }
	reads := &atomic.Int32{}
	byHost := map[model.ID]string{}
	h := newHarness(t, harnessOpts{files: &countingFiles{
		inner: homes{byHost: byHost, local: local}, reads: reads, hold: hold,
	}})
	t.Cleanup(release)
	h.openAll(2)
	srcID := blockByName(h, "web-01").HostID
	dstID := blockByName(h, "web-02").HostID
	byHost[srcID], byHost[dstID] = src, dst

	h.openSheetFrom("web-01")
	h.waitText("old.txt")
	h.waitText("This folder is empty")
	h.waitFor("listings settled", func() bool { return !h.tt.HasText("Loading…") })
	gotSrc, gotDst := h.app.UI.PaneFolders()
	if gotSrc != src || gotDst != dst {
		t.Fatalf("panes = %q, %q; want %q, %q", gotSrc, gotDst, src, dst)
	}
	base := reads.Load()
	if base == 0 {
		t.Fatal("neither pane was listed")
	}
	h.app.Transfers.SetConcurrency(1)
	id := h.addJob(transfer.Location{Path: filepath.Join(local, "hold-note.txt")}, transfer.Location{Host: dstID, Path: dst})
	h.waitJob(id, transfer.StateRunning)
	// The sheet is open, so progress ticks wake the window. They must not read the folder.
	deadline := time.Now().Add(700 * time.Millisecond)
	for time.Now().Before(deadline) {
		if got := reads.Load(); got != base {
			t.Fatalf("ReadDir while the copy was still running: %d, want %d", got, base)
		}
		info, ok := h.app.Transfers.Job(id)
		if !ok || info.State != transfer.StateRunning {
			t.Fatalf("job left running before the tick window ended: %+v", info)
		}
		if h.tt.HasText("hold-note.txt.tako-part") {
			t.Fatal("a progress tick listed the part file")
		}
		h.tt.Frame()
		time.Sleep(20 * time.Millisecond)
	}

	canceled := h.addJob(transfer.Location{Path: filepath.Join(local, "nope.txt")}, transfer.Location{Host: dstID, Path: dst})
	if err := h.app.Transfers.Cancel(canceled); err != nil {
		t.Fatal(err)
	}
	h.waitJob(canceled, transfer.StateCanceled)
	h.expectNoRelist(reads, base, 400*time.Millisecond)
	if h.countText("nope.txt") != 1 {
		t.Fatalf("canceled job shown %d times; screen: %q", h.countText("nope.txt"), h.tt.Texts())
	}

	release()
	h.waitFor("the target lists hold-note.txt", func() bool {
		return !h.tt.HasText("This folder is empty") && h.countText("hold-note.txt") >= 2
	})
	if n := h.countText("hold-note.txt"); n != 2 {
		t.Fatalf("hold-note.txt shown %d times, want the queue and the target pane", n)
	}
	if got := reads.Load(); got != base+1 {
		t.Fatalf("ReadDir calls = %d, want %d after the target refresh", got, base+1)
	}
	if s, d := h.app.UI.PaneFolders(); s != src || d != dst {
		t.Fatalf("completion moved the panes to %q, %q", s, d)
	}

	// The source pane is showing this destination, so it has to gain the file too.
	base = reads.Load()
	extra := h.addJob(transfer.Location{Path: filepath.Join(local, "extra.txt")}, transfer.Location{Host: srcID, Path: src})
	h.waitJob(extra, transfer.StateDone)
	// A source row draws the name twice (the checkbox and the text). The queue adds one more.
	h.waitFor("the source pane lists extra.txt", func() bool { return h.countText("extra.txt") >= 3 })
	if got := reads.Load(); got != base+1 {
		t.Fatalf("source ReadDir calls = %d, want %d", got, base+1)
	}
	if n := h.countText("extra.txt"); n != 3 {
		t.Fatalf("extra.txt shown %d times, want the queue and the source pane", n)
	}

	base = reads.Load()
	side := h.addJob(transfer.Location{Path: filepath.Join(local, "side.txt")}, transfer.Location{Host: dstID, Path: elsewhere})
	h.waitJob(side, transfer.StateDone)
	h.expectNoRelist(reads, base, 400*time.Millisecond)
	if s, d := h.app.UI.PaneFolders(); s != src || d != dst {
		t.Fatalf("a transfer elsewhere moved the panes to %q, %q", s, d)
	}
	if h.countText("side.txt") != 1 {
		t.Fatalf("side.txt shown %d times; a pane listed a folder it is not showing", h.countText("side.txt"))
	}
}

func TestTransfer_FolderOfAnotherHostIsNotUsed(t *testing.T) {
	h, src, dst, _ := transferHarness(t)
	h.report("web-02", filepath.Join(dst, "elsewhere"))
	h.openSheetFrom("web-01")
	h.waitFor("the folders", func() bool { return !h.tt.HasText("Loading…") })
	gotSrc, _ := h.app.UI.PaneFolders()
	if gotSrc != src {
		t.Fatalf("source folder = %q, want the home of web-01 (%q)", gotSrc, src)
	}
}

func TestMonitor_IdleFleetDoesNotWakeTheWindow(t *testing.T) {
	h := newHarness(t, harnessOpts{exec: monitorFixture(t, false, true)})
	h.fastMonitor()
	h.openAll(6)
	ids := make([]model.ID, 0, 6)
	for _, b := range h.app.Model.Blocks() {
		ids = append(ids, b.HostID)
	}
	h.waitFor("every host sampled twice", func() bool {
		for _, id := range ids {
			if s := h.app.Monitor.Series(id); s == nil || s.Len() < 2 {
				return false
			}
		}
		return true
	})
	var wakes atomic.Int32
	h.app.SetWake(func() { wakes.Add(1) })
	before := h.app.Monitor.Series(ids[0]).Len()
	time.Sleep(3500 * time.Millisecond)
	if grew := h.app.Monitor.Series(ids[0]).Len() - before; grew < 2 {
		t.Fatalf("only %d samples in 3.5 s: the test measured nothing", grew)
	}
	// Six hosts sampled for 3.5 s on a steady machine: nothing on screen
	// changed, so nothing should have asked for a frame.
	if n := wakes.Load(); n > 2 {
		t.Fatalf("%d wake-ups from monitoring an idle fleet", n)
	}
}
