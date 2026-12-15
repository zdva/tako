package ui_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/zdva/tako/internal/files"
	"github.com/zdva/tako/internal/model"
	"github.com/zdva/tako/internal/transfer"
	"github.com/zdva/tako/internal/transport"
	tui "github.com/zdva/tako/internal/ui"
)

func TestFiles_HostMenuOpensHomeNotStartDir(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	start := filepath.Join(root, "start")
	local := filepath.Join(root, "me")
	for _, d := range []string{home, start, local} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(home, "from-home.txt"), 4)
	write(t, filepath.Join(start, "from-start.txt"), 4)
	prov := homes{byHost: map[model.ID]string{}, local: local}
	h := newHarness(t, harnessOpts{files: prov})
	saved := h.addHost("web-01")
	saved.StartDir = start
	if err := h.app.Library.Update(saved); err != nil {
		t.Fatal(err)
	}
	prov.byHost[saved.ID] = home
	if n := len(h.app.Model.Blocks()); n != 0 {
		t.Fatalf("blocks = %d before the menu", n)
	}
	if err := h.tt.RightClick("web-01"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	menu := h.tt.Menu()
	filesAt, xferAt := menuIndex(menu, "Files"), menuIndex(menu, "Transfer files…")
	if filesAt < 0 || xferAt < 0 || filesAt > xferAt {
		t.Fatalf("menu = %v; Files should be above Transfer files…", menu)
	}
	if err := h.tt.ChooseMenuItem("Files"); err != nil {
		t.Fatal(err)
	}
	h.waitText("from-home.txt")
	if h.tt.HasText("from-start.txt") {
		t.Fatal("the host menu opened StartDir")
	}
	if n := len(h.app.Model.Blocks()); n != 0 {
		t.Fatalf("opening files dialed %d terminal blocks", n)
	}
	if _, ok := h.tt.AccessByRole(ui.RoleDialog, "Files"); ok {
		t.Fatal("the file manager is a dialog over the terminal")
	}
	panel, ok := h.tt.AccessByRole(ui.RoleGroup, "Files")
	if !ok {
		t.Fatal("the file panel is missing")
	}
	// No terminal is open, so the panel fills the stage instead of covering it.
	if panel.Bounds.H < 600 || panel.Bounds.W < 900 {
		t.Fatalf("panel = %v, want it to fill the stage", panel.Bounds)
	}
	for _, absent := range []string{"Source", "Target", "Start transfer", "Via this computer"} {
		if h.tt.HasText(absent) {
			t.Fatalf("the file sheet shows transfer layout %q", absent)
		}
	}
}

func TestFiles_FooterPaletteAndShortcutOpenTheSessionDir(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	session := filepath.Join(root, "session")
	osc := filepath.Join(root, "osc")
	start := filepath.Join(root, "start")
	for _, d := range []string{home, session, osc, start} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(home, "home-only.txt"), 4)
	write(t, filepath.Join(session, "session-only.txt"), 4)
	write(t, filepath.Join(osc, "osc-only.txt"), 4)
	write(t, filepath.Join(start, "start-only.txt"), 4)
	prov := homes{byHost: map[model.ID]string{}, local: home}
	h := newHarness(t, harnessOpts{files: prov})

	if _, err := h.app.Model.OpenLocal(""); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.assertFooterGeometry("local")
	h.clickFolder("~")
	h.waitText("home-only.txt")
	if h.tt.HasText("session-only.txt") {
		t.Fatal("an empty local directory did not fall back to home")
	}
	h.press("files")
	h.waitGone("home-only.txt")

	h.app.Model.CloseBlock(h.app.Model.Blocks()[0])
	if _, err := h.app.Model.OpenLocal(session); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	if got := h.app.Model.Focused().ActiveTab().Dir(); got != session {
		t.Fatalf("tab dir = %q", got)
	}
	h.clickFolder(session)
	h.waitText("session-only.txt")
	if h.tt.HasText("home-only.txt") {
		t.Fatal("the footer opened home instead of the session directory")
	}
	h.closeFiles()

	hx, hy := h.headerPoint("local")
	h.tt.RightClickAt(hx, hy)
	h.tt.Frame()
	if menu := strings.Join(h.tt.Menu(), "|"); !strings.Contains(menu, "Files") {
		t.Fatalf("block menu %q lacks Files", menu)
	}
	if err := h.tt.ChooseMenuItem("Files"); err != nil {
		t.Fatal(err)
	}
	h.waitText("session-only.txt")
	h.closeFiles()

	h.press("palette")
	h.waitText("Commands")
	h.tt.Type("Files")
	h.tt.Frame()
	h.tt.Key(0, ui.KeyEnter)
	h.waitText("session-only.txt")
	h.closeFiles()

	h.press("files")
	h.waitText("session-only.txt")
	// The panel has the keyboard, so close-tab must not close the shell.
	h.click("Double-click a file to edit it")
	shells := len(h.app.Model.Focused().Tabs)
	h.press("close-tab")
	h.tt.Frame()
	if n := len(h.app.Model.Focused().Tabs); n != shells {
		t.Fatalf("close-tab closed a shell tab: %d to %d", shells, n)
	}
	h.press("files")
	h.waitGone("session-only.txt")

	// No focused block: the shortcut tells the user, and does not open home.
	h.app.Model.CloseBlock(h.app.Model.Blocks()[0])
	h.tt.Frame()
	h.press("files")
	h.waitText("Focus a block")
	if h.tt.HasText("home-only.txt") {
		t.Fatal("the shortcut opened files with no block")
	}

	saved := h.addHost("web-01")
	saved.StartDir = start
	if err := h.app.Library.Update(saved); err != nil {
		t.Fatal(err)
	}
	prov.byHost[saved.ID] = home
	if _, err := h.app.Model.OpenHost(saved, true); err != nil {
		t.Fatal(err)
	}
	h.waitText("Trust and connect")
	h.click("Trust and connect")
	h.waitFor("ssh block", func() bool { return blockByName(h, "web-01") != nil && h.connected(1) })
	if dir := blockByName(h, "web-01").ActiveTab().Dir(); dir != "" {
		t.Fatalf("ssh tab dir = %q without OSC 7", dir)
	}
	h.clickFolder("~")
	h.waitText("home-only.txt")
	if h.tt.HasText("start-only.txt") {
		t.Fatal("a block without OSC 7 opened StartDir")
	}
	h.closeFiles()

	h.report("web-01", osc)
	h.clickFolder(osc)
	h.waitText("osc-only.txt")
	if h.tt.HasText("home-only.txt") || h.tt.HasText("start-only.txt") {
		t.Fatal("OSC 7 did not choose the folder")
	}
}

func TestFiles_MonitorAndPathAreSeparateHits(t *testing.T) {
	h := newHarness(t, harnessOpts{files: homes{local: t.TempDir(), byHost: map[model.ID]string{}}})
	if _, err := h.app.Model.OpenLocal(""); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.assertFooterGeometry("local")
	mon, ok := h.tt.AccessByRole(ui.RoleButton, "Open the monitor of local")
	if !ok {
		t.Fatal("the resource bar is not a monitor button")
	}
	h.tt.ClickAt(mon.Bounds.X+mon.Bounds.W/2, mon.Bounds.Y+mon.Bounds.H/2)
	h.waitText("Back to terminals")
	if h.app.UI.MonitorOpen() == "" {
		t.Fatal("the resource bar did not open the monitor")
	}
	if h.tt.HasText("Double-click a file") {
		t.Fatal("the resource bar opened the file manager")
	}
	h.click("Back to terminals")
	if h.app.UI.MonitorOpen() != "" {
		t.Fatal("the monitor stayed open")
	}
	for _, label := range []string{"CPU", "Mem", "Disk"} {
		if !h.tt.HasText(label) {
			t.Errorf("footer lacks %q", label)
		}
	}
}

func TestFiles_EditorRejectsBinaryAndOverLimitAndIsNotAShellTab(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "note.txt"), 8)
	if err := os.WriteFile(filepath.Join(dir, "bad.bin"), []byte{'a', 0, 'b'}, 0o644); err != nil {
		t.Fatal(err)
	}
	big := filepath.Join(dir, "big.txt")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(files.MaxOpenBytes + 1); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	h := newHarness(t, harnessOpts{files: homes{local: dir, byHost: map[model.ID]string{}}})
	if _, err := h.app.Model.OpenLocal(dir); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	shells := len(h.app.Model.Focused().Tabs)
	h.clickFolder(dir)
	h.waitText("note.txt")
	h.doubleClick("bad.bin")
	h.waitText("not UTF-8")
	if _, ok := h.tt.AccessByRole(ui.RoleTextField, "bad.bin"); ok {
		t.Fatal("a binary file was given an editor buffer")
	}
	h.doubleClick("big.txt")
	h.waitText("8 MiB")
	h.doubleClick("note.txt")
	h.waitFor("editor", func() bool {
		_, ok := h.tt.AccessByRole(ui.RoleTextField, "note.txt")
		return ok
	})
	if n := len(h.app.Model.Focused().Tabs); n != shells {
		t.Fatalf("shell tabs = %d, want %d", n, shells)
	}
	if _, ok := h.tt.AccessByRole(ui.RoleButton, "Edit note.txt"); !ok {
		t.Fatal("the editor tab is missing")
	}
	// ⌘W / Ctrl+Shift+W closes the editor tab, not the shell.
	h.press("close-tab")
	h.tt.Frame()
	if _, ok := h.tt.AccessByRole(ui.RoleButton, "Edit note.txt"); ok {
		t.Fatal("close-tab left the editor tab open")
	}
	if n := len(h.app.Model.Focused().Tabs); n != shells {
		t.Fatalf("close-tab closed a shell: %d to %d", shells, n)
	}
}

func TestFiles_SaveConflictPreservesLineEndings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("hello\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, harnessOpts{files: homes{local: dir, byHost: map[model.ID]string{}}})
	if _, err := h.app.Model.OpenLocal(dir); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.clickFolder(dir)
	h.waitText("note.txt")
	h.doubleClick("note.txt")
	h.waitFor("editor", func() bool {
		_, ok := h.tt.AccessByRole(ui.RoleTextField, "note.txt")
		return ok
	})
	if err := os.WriteFile(path, []byte("other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.focusEditor("note.txt")
	h.tt.Key(ui.Cmd, ui.KeyS)
	h.waitText("changed on disk")
	h.click("Overwrite")
	h.waitFor("overwrite", func() bool {
		got, err := os.ReadFile(path)
		return err == nil && string(got) == "hello\r\n"
	})
	if h.tt.HasText("changed on disk") {
		t.Fatal("the conflict dialog stayed after overwrite")
	}

	if err := os.WriteFile(path, []byte("disk\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.focusEditor("note.txt")
	h.tt.Key(ui.Cmd, ui.KeyS)
	h.waitText("changed on disk")
	h.click("Reload")
	h.waitGone("changed on disk")
	h.focusEditor("note.txt")
	h.tt.Type("Q")
	h.tt.Frame()
	edited, ok := h.tt.AccessByRole(ui.RoleTextField, "note.txt")
	if !ok || !strings.Contains(edited.Value, "Q") {
		t.Fatalf("the editor did not take Q: %q", edited.Value)
	}
	h.tt.Key(ui.Cmd, ui.KeyS)
	h.waitFor("reload saved", func() bool {
		got, err := os.ReadFile(path)
		return err == nil && strings.Contains(string(got), "Q") && strings.Contains(string(got), "disk")
	})
	if h.tt.HasText("changed on disk") {
		t.Fatal("reload did not take the disk version")
	}
}

func TestFiles_FindStaysWithTheEditor(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "note.txt"), 8)
	h := newHarness(t, harnessOpts{files: homes{local: dir, byHost: map[model.ID]string{}}})
	if _, err := h.app.Model.OpenLocal(dir); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.clickFolder(dir)
	h.waitText("note.txt")
	h.doubleClick("note.txt")
	h.waitFor("editor", func() bool {
		_, ok := h.tt.AccessByRole(ui.RoleTextField, "note.txt")
		return ok
	})
	h.focusEditor("note.txt")
	// The editor's find is ⌘F on macOS and Ctrl+F elsewhere. ui.Cmd is that
	// modifier. Ctrl+F on macOS moves the caret.
	h.tt.Key(ui.Cmd, ui.KeyF)
	h.waitFor("editor find", func() bool {
		_, ok := h.tt.AccessByRole(ui.RoleToolbar, "Find")
		return ok
	})
	if h.tt.HasText("Find in terminal") {
		t.Fatal("terminal search took the editor's find key")
	}
	t.Cleanup(tui.SetGOOS("linux"))
	tui.SetGOOS("darwin")
	h.tt.Frame()
	h.focusEditor("note.txt")
	h.tt.Key(ui.Super, ui.KeyF)
	h.tt.Frame()
	if h.tt.HasText("Find in terminal") {
		t.Fatal("⌘F opened terminal search while the editor was focused")
	}
}

func TestFiles_UploadAndDownloadUseTheTransferQueue(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "work")
	down := filepath.Join(root, "down")
	for _, d := range []string{dir, down} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	src := filepath.Join(root, "upload.txt")
	write(t, src, 20)
	write(t, filepath.Join(dir, "there.txt"), 12)
	h := newHarness(t, harnessOpts{
		files:    homes{local: dir, byHost: map[model.ID]string{}},
		pickFile: func(string) (string, error) { return src, nil },
		pickSave: func(_, _ string) (string, error) { return filepath.Join(down, "there.txt"), nil },
	})
	if _, err := h.app.Model.OpenLocal(dir); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.clickFolder(dir)
	h.waitText("there.txt")
	if !h.tt.HasText("Transfers 0") {
		t.Fatalf("queue count missing; screen: %q", h.tt.Texts())
	}
	h.click("Upload")
	h.waitFor("upload job", func() bool { return len(h.app.Transfers.Snapshot()) >= 1 })
	job := h.app.Transfers.Snapshot()[0]
	if job.Spec.Src.Path != src || job.Spec.Dst.Path != dir || job.Spec.Src.Host != "" {
		t.Fatalf("upload = %+v", job.Spec)
	}
	n := h.app.Transfers.ActiveCount()
	if !h.tt.HasText(fmt.Sprintf("Transfers %d", n)) {
		t.Fatalf("bar does not show ActiveCount %d; screen: %q", n, h.tt.Texts())
	}
	h.click("there.txt")
	h.click("Download")
	h.waitFor("download job", func() bool { return len(h.app.Transfers.Snapshot()) >= 2 })
	var downJob transfer.JobInfo
	for _, j := range h.app.Transfers.Snapshot() {
		if strings.HasSuffix(j.Spec.Src.Path, "there.txt") {
			downJob = j
		}
	}
	if downJob.Spec.Dst.Path != down {
		t.Fatalf("download = %+v", downJob.Spec)
	}
	if h.tt.HasText("Start transfer") || h.tt.HasText("Via this computer") {
		t.Fatal("the file sheet grew a transfer queue")
	}
	h.click("Open queue")
	h.waitText("File transfer")
	for _, want := range []string{"Source", "Target", "Transfer queue", "Via this computer"} {
		if !h.tt.HasText(want) {
			t.Errorf("transfer sheet lacks %q", want)
		}
	}
}

func TestFiles_DeleteEmptyOnlyAndConfirmsUnsaved(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "full"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "full", "inside.txt"), 4)
	write(t, filepath.Join(dir, "note.txt"), 4)
	if err := os.MkdirAll(filepath.Join(dir, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, harnessOpts{files: homes{local: dir, byHost: map[model.ID]string{}}})
	if _, err := h.app.Model.OpenLocal(dir); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.clickFolder(dir)
	h.waitText("full")
	h.click("full")
	h.click("Delete")
	h.waitText("Delete full?")
	h.clickLowest("Delete")
	h.waitText("not empty")
	if _, err := os.Stat(filepath.Join(dir, "full", "inside.txt")); err != nil {
		t.Fatal(err)
	}
	h.click("empty")
	h.click("Delete")
	h.waitText("Delete empty?")
	h.clickLowest("Delete")
	h.waitFor("empty dir gone", func() bool {
		_, err := os.Stat(filepath.Join(dir, "empty"))
		return os.IsNotExist(err)
	})

	h.doubleClick("note.txt")
	h.waitFor("editor", func() bool {
		_, ok := h.tt.AccessByRole(ui.RoleTextField, "note.txt")
		return ok
	})
	h.focusEditor("note.txt")
	h.tt.Type("Z")
	h.tt.Frame()
	h.press("files")
	h.waitText("Unsaved changes")
	h.click("Cancel")
	h.waitGone("Discard the unsaved changes?")
	if !h.tt.HasText("note.txt") {
		t.Fatal("cancel closed the sheet")
	}
	h.click("note.txt")
	h.click("Delete")
	h.waitText("unsaved changes")
	h.click("Cancel")
	if _, err := os.Stat(filepath.Join(dir, "note.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestFiles_DialFailureIsShownAndListingRetries(t *testing.T) {
	h := newHarness(t, harnessOpts{files: errFiles{err: fmt.Errorf("connecting to web-01: %w", transport.ErrCanceled)}})
	saved := h.addHost("web-01")
	if err := h.tt.RightClick("web-01"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	if err := h.tt.ChooseMenuItem("Files"); err != nil {
		t.Fatal(err)
	}
	h.waitText("cancelled by the user")
	_ = saved

	inner := homes{local: t.TempDir(), byHost: map[model.ID]string{}}
	if err := os.MkdirAll(inner.local, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(inner.local, "after-retry.txt"), 4)
	flaky := &flakyFiles{inner: inner}
	h2 := newHarness(t, harnessOpts{files: flaky})
	if _, err := h2.app.Model.OpenLocal(""); err != nil {
		t.Fatal(err)
	}
	h2.tt.Frame()
	h2.clickFolder("~")
	h2.waitText("after-retry.txt")
	if flaky.resets < 1 {
		t.Fatalf("resets = %d, want a retry after failure", flaky.resets)
	}
}

func (h *harness) clickLowest(label string) {
	h.t.Helper()
	h.tt.Frame()
	var best ui.AccessInfo
	found := false
	for _, info := range h.tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == label && (!found || info.Bounds.Y > best.Bounds.Y) {
			best, found = info, true
		}
	}
	if !found {
		h.t.Fatalf("no button %q; screen: %q", label, h.tt.Texts())
	}
	h.tt.ClickAt(best.Bounds.X+best.Bounds.W/2, best.Bounds.Y+best.Bounds.H/2)
	h.tt.Frame()
}

func (h *harness) clickFolder(dir string) {
	h.t.Helper()
	// The minimap floats over the bottom-right corner, which is where the
	// path chip sits. Hide it so the click lands on the chip.
	if p := h.app.Model.MinimapPrefs(); !p.Hidden {
		p.Hidden = true
		h.app.Model.SetMinimap(p)
	}
	label := "Open the folder " + dir
	h.tt.Frame()
	if err := h.tt.Click(label); err != nil {
		h.shot("folder")
		h.t.Fatalf("clicking %q: %v; screen: %q", label, err, h.tt.Texts())
	}
}

func (h *harness) closeFiles() {
	h.t.Helper()
	h.press("files")
	h.waitGone("Double-click a file")
}

func (h *harness) doubleClick(s string) {
	h.t.Helper()
	if err := h.tt.Click(s); err != nil {
		h.t.Fatalf("click %q: %v", s, err)
	}
	if err := h.tt.Click(s); err != nil {
		h.t.Fatalf("second click %q: %v", s, err)
	}
}

func (h *harness) focusEditor(name string) {
	h.t.Helper()
	h.tt.Frame()
	info, ok := h.tt.AccessByRole(ui.RoleTextField, name)
	if !ok {
		h.t.Fatalf("no editor %q; screen: %q", name, h.tt.Texts())
	}
	// Past the line-number gutter and the top padding, on an early line. The
	// center of a tall editor is below a short file, which puts the caret on
	// the last line and breaks the extra-cursor chord. A click in the top
	// padding focuses the panel instead of the text, so the next keys never
	// reach the buffer.
	x := info.Bounds.X + 88
	y := info.Bounds.Y + 40
	if x > info.Bounds.X+info.Bounds.W-12 {
		x = info.Bounds.X + info.Bounds.W/2
	}
	if y > info.Bounds.Y+info.Bounds.H-12 {
		y = info.Bounds.Y + info.Bounds.H/2
	}
	h.tt.ClickAt(x, y)
	h.tt.Frame()
}

func (h *harness) assertFooterGeometry(name string) {
	h.t.Helper()
	h.tt.Frame()
	foot, ok := h.tt.AccessByRole(ui.RoleGroup, "Footer of "+name)
	if !ok {
		h.t.Fatal("no footer group")
	}
	if foot.Bounds.H < 31 || foot.Bounds.H > 33 {
		h.t.Fatalf("footer height = %v, want 32", foot.Bounds.H)
	}
	mon, ok := h.tt.AccessByRole(ui.RoleButton, "Open the monitor of "+name)
	if !ok {
		h.t.Fatal("resource bar is not its own button")
	}
	var path ui.AccessInfo
	found := false
	for _, info := range h.tt.AccessAll() {
		if info.Role == ui.RoleButton && strings.HasPrefix(info.Name, "Open the folder ") {
			path = info
			found = true
			break
		}
	}
	if !found {
		h.t.Fatal("the path chip is missing")
	}
	if overlaps(mon.Bounds, path.Bounds) {
		h.t.Fatalf("monitor %v overlaps path %v", mon.Bounds, path.Bounds)
	}
	if mon.Bounds.H > foot.Bounds.H+0.5 || path.Bounds.H > foot.Bounds.H+0.5 {
		h.t.Fatalf("hit targets taller than the footer: monitor %v path %v", mon.Bounds, path.Bounds)
	}
}

func overlaps(a, b ui.Rect) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

func menuIndex(items []string, label string) int {
	for i, it := range items {
		if it == label {
			return i
		}
	}
	return -1
}

type errFiles struct{ err error }

func (e errFiles) Endpoint(context.Context, transfer.Location) (transfer.Endpoint, error) {
	return nil, e.err
}

func (e errFiles) Reset(transfer.Location) {}

type flakyFiles struct {
	inner  transfer.Provider
	fails  int
	resets int
}

func (f *flakyFiles) Endpoint(ctx context.Context, loc transfer.Location) (transfer.Endpoint, error) {
	f.fails++
	if f.fails == 1 {
		return nil, errors.New("connection lost")
	}
	return f.inner.Endpoint(ctx, loc)
}

func (f *flakyFiles) Reset(loc transfer.Location) {
	f.resets++
	f.inner.Reset(loc)
}

func (h *harness) hasFileRow(name string) bool {
	h.t.Helper()
	_, ok := h.tt.AccessByRole(ui.RoleButton, name)
	return ok
}

func (h *harness) waitFileRow(name string) {
	h.t.Helper()
	h.waitFor("file "+name, func() bool { return h.hasFileRow(name) })
}

func (h *harness) addJob(src, dst transfer.Location) int {
	h.t.Helper()
	id, err := h.app.Transfers.Add(transfer.Spec{Src: src, Dst: dst, Policy: transfer.PolicyOverwrite})
	if err != nil {
		h.t.Fatal(err)
	}
	return id
}

func (h *harness) waitJob(id int, state transfer.State) {
	h.t.Helper()
	h.waitFor(state.String(), func() bool {
		info, ok := h.app.Transfers.Job(id)
		return ok && info.State == state
	})
}

// expectNoRelist frames until the deadline and fails if the folder is read again.
func (h *harness) expectNoRelist(reads *atomic.Int32, base int32, d time.Duration) {
	h.t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if got := reads.Load(); got != base {
			h.t.Fatalf("ReadDir calls = %d, want %d", got, base)
		}
		h.tt.Frame()
		time.Sleep(15 * time.Millisecond)
	}
}

func TestFiles_CompletedUploadRefreshesTheOpenFolder(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "work")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "there.txt"), 8)
	src := filepath.Join(root, "arrived.txt")
	write(t, src, 20)
	reads := &atomic.Int32{}
	h := newHarness(t, harnessOpts{
		files:    &countingFiles{inner: homes{local: dir, byHost: map[model.ID]string{}}, reads: reads},
		pickFile: func(string) (string, error) { return src, nil },
	})
	if _, err := h.app.Model.OpenLocal(dir); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.clickFolder(dir)
	h.waitFileRow("there.txt")
	base := reads.Load()
	if base == 0 {
		t.Fatal("the folder was never listed")
	}
	h.click("Upload")
	h.waitFileRow("arrived.txt")
	if !h.hasFileRow("there.txt") {
		t.Fatal("the folder lost the files it already showed")
	}
	if h.hasFileRow("arrived.txt.tako-part") {
		t.Fatal("the list shows the part file instead of the finished one")
	}
	if got := reads.Load(); got != base+1 {
		t.Fatalf("ReadDir calls = %d, want %d (one refresh when the upload finished)", got, base+1)
	}
	if !h.tt.HasText(dir) {
		t.Fatal("the file manager left the destination folder")
	}
}

func TestFiles_RemoteUploadAndDownloadRefreshTheFolderOnScreen(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	down := filepath.Join(root, "down")
	for _, d := range []string{home, down} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(home, "already.txt"), 4)
	write(t, filepath.Join(down, "stay.txt"), 4)
	upload := filepath.Join(root, "uploaded.txt")
	write(t, upload, 12)
	write(t, filepath.Join(home, "landed.txt"), 12)
	byHost := map[model.ID]string{}
	reads := &atomic.Int32{}
	h := newHarness(t, harnessOpts{files: &countingFiles{
		inner: homes{local: down, byHost: byHost}, reads: reads,
	}})
	saved := h.addHost("web-01")
	byHost[saved.ID] = home
	if err := h.tt.RightClick("web-01"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	if err := h.tt.ChooseMenuItem("Files"); err != nil {
		t.Fatal(err)
	}
	h.waitFileRow("already.txt")
	base := reads.Load()
	h.addJob(transfer.Location{Path: upload}, transfer.Location{Host: saved.ID, Path: home})
	h.waitFileRow("uploaded.txt")
	if !h.hasFileRow("already.txt") {
		t.Fatal("the host folder lost already.txt")
	}
	if got := reads.Load(); got != base+1 {
		t.Fatalf("host ReadDir calls = %d, want %d", got, base+1)
	}

	h.closeFiles()
	if _, err := h.app.Model.OpenLocal(down); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.clickFolder(down)
	h.waitFileRow("stay.txt")
	base = reads.Load()
	h.addJob(
		transfer.Location{Host: saved.ID, Path: filepath.Join(home, "landed.txt")},
		transfer.Location{Path: down},
	)
	h.waitFileRow("landed.txt")
	if !h.hasFileRow("stay.txt") {
		t.Fatal("the download folder lost stay.txt")
	}
	if got := reads.Load(); got != base+1 {
		t.Fatalf("download ReadDir calls = %d, want %d", got, base+1)
	}
	if !h.tt.HasText(down) {
		t.Fatal("the download switched away from the destination folder")
	}
}

func TestFiles_FailedTransferAndOtherFolderDoNotRefresh(t *testing.T) {
	root := t.TempDir()
	view := filepath.Join(root, "view")
	other := filepath.Join(root, "other")
	for _, d := range []string{view, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(view, "stay.txt"), 4)
	secret := filepath.Join(root, "secret.txt")
	write(t, secret, 8)
	reads := &atomic.Int32{}
	h := newHarness(t, harnessOpts{files: &countingFiles{
		inner: homes{local: view, byHost: map[model.ID]string{}}, reads: reads,
	}})
	if _, err := h.app.Model.OpenLocal(view); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.clickFolder(view)
	h.waitFileRow("stay.txt")
	base := reads.Load()

	failed := h.addJob(transfer.Location{Path: filepath.Join(root, "missing.txt")}, transfer.Location{Path: view})
	h.waitJob(failed, transfer.StateFailed)
	h.expectNoRelist(reads, base, 400*time.Millisecond)
	if h.hasFileRow("missing.txt") {
		t.Fatal("a failed transfer appeared in the destination list")
	}
	if !h.hasFileRow("stay.txt") {
		t.Fatal("the open folder changed")
	}

	away := h.addJob(transfer.Location{Path: secret}, transfer.Location{Path: other})
	h.waitJob(away, transfer.StateDone)
	h.expectNoRelist(reads, base, 400*time.Millisecond)
	if _, err := os.Stat(filepath.Join(other, "secret.txt")); err != nil {
		t.Fatal(err)
	}
	if h.hasFileRow("secret.txt") {
		t.Fatal("a transfer into another folder was shown here, or the view moved there")
	}
	if !h.tt.HasText(view) || h.tt.HasText(other) {
		t.Fatalf("folder on screen changed; screen: %q", h.tt.Texts())
	}
}

func TestFiles_NewFolderAppearsWhenViewingItsParent(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "parent")
	kept := filepath.Join(parent, "kept")
	if err := os.MkdirAll(kept, 0o755); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(root, "note.txt")
	write(t, note, 8)
	inside := filepath.Join(root, "inside.txt")
	write(t, inside, 8)
	reads := &atomic.Int32{}
	h := newHarness(t, harnessOpts{files: &countingFiles{
		inner: homes{local: parent, byHost: map[model.ID]string{}}, reads: reads,
	}})
	if _, err := h.app.Model.OpenLocal(parent); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.clickFolder(parent)
	h.waitFileRow("kept")

	fresh := filepath.Join(parent, "freshdir")
	made := h.addJob(transfer.Location{Path: note}, transfer.Location{Path: fresh})
	h.waitJob(made, transfer.StateDone)
	h.waitFileRow("freshdir")
	if h.hasFileRow("note.txt") {
		t.Fatal("the parent listed a file that landed inside the new folder")
	}
	if !h.tt.HasText(parent) || h.tt.HasText(fresh) {
		t.Fatal("viewing the parent jumped into the new folder")
	}

	// kept is already a row, so a file landing inside it must not re-list the parent.
	base := reads.Load()
	nested := h.addJob(transfer.Location{Path: inside}, transfer.Location{Path: kept})
	h.waitJob(nested, transfer.StateDone)
	h.expectNoRelist(reads, base, 400*time.Millisecond)
	if _, err := os.Stat(filepath.Join(kept, "inside.txt")); err != nil {
		t.Fatal(err)
	}
	if h.hasFileRow("inside.txt") {
		t.Fatal("the parent listed a file that landed in a folder it already showed")
	}
	if !h.hasFileRow("kept") || !h.hasFileRow("freshdir") {
		t.Fatal("the parent listing lost a folder")
	}
}

// holdListing blocks the first ReadDir so a test can click Upload while the
// sheet has not applied its folder yet. Later reads proceed.
type holdListing struct {
	inner transfer.Provider
	gate  chan struct{}
	once  sync.Once
}

func (h *holdListing) Endpoint(ctx context.Context, l transfer.Location) (transfer.Endpoint, error) {
	ep, err := h.inner.Endpoint(ctx, l)
	if err != nil {
		return nil, err
	}
	return holdEndpoint{Endpoint: ep, hold: h}, nil
}

func (h *holdListing) Reset(l transfer.Location) { h.inner.Reset(l) }

type holdEndpoint struct {
	transfer.Endpoint
	hold *holdListing
}

func (e holdEndpoint) FS() transport.FS { return holdFS{FS: e.Endpoint.FS(), hold: e.hold} }

type holdFS struct {
	transport.FS
	hold *holdListing
}

func (f holdFS) ReadDir(name string) ([]fs.FileInfo, error) {
	var wait bool
	f.hold.once.Do(func() { wait = true })
	if wait {
		<-f.hold.gate
	}
	return f.FS.ReadDir(name)
}

// The Upload button is enabled while the first listing is still in flight.
// The system file dialog then blocks the UI thread, so that listing cannot be
// applied until the chosen path comes back. Queueing immediately used an empty
// destination, which the completion hook does not treat as the folder on
// screen, and the new file never appeared.
func TestFiles_UploadButtonWhileListingRefreshesTheFolder(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "there.txt"), 8)
	src := filepath.Join(t.TempDir(), "arrived.txt")
	write(t, src, 16)
	hold := &holdListing{
		inner: homes{local: root, byHost: map[model.ID]string{}},
		gate:  make(chan struct{}),
	}
	h := newHarness(t, harnessOpts{
		files:    hold,
		pickFile: func(string) (string, error) { return src, nil },
	})
	if _, err := h.app.Model.OpenLocal(""); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.clickFolder("~")
	h.tt.Frame()
	if !h.tt.HasText("Loading…") {
		t.Fatalf("the sheet should still be listing; screen: %q", h.tt.Texts())
	}
	h.click("Upload")
	close(hold.gate)
	h.waitFileRow("there.txt")
	h.waitFileRow("arrived.txt")
	if !h.hasFileRow("there.txt") {
		t.Fatal("the folder lost the files it already showed")
	}
	if h.tt.HasText("arrived.txt.tako-part") {
		t.Fatal("the list shows the part file instead of the finished one")
	}
}
