package ui_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/zdva/tako/internal/model"
)

// TestFiles_PanelKeepsTheTerminal is the docked file manager: the terminal
// stays on screen and takes keys, and a nearly empty folder still gives the
// editor a full-height pane.
func TestFiles_PanelKeepsTheTerminal(t *testing.T) {
	dir := t.TempDir()
	writeText(t, filepath.Join(dir, "only.txt"), "hello\n")
	h := newHarness(t, harnessOpts{files: homes{local: dir, byHost: map[model.ID]string{}}})
	if _, err := h.app.Model.OpenLocal(dir); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.hideMinimap()
	h.tt.Advance(time.Second)
	h.tt.Frame()
	tab := h.app.Model.Focused().ActiveTab()
	cols, _ := tab.Term.Size()
	if cols < 20 {
		t.Fatalf("terminal cols = %d before the panel opened", cols)
	}

	h.press("files")
	h.waitText("only.txt")
	if _, ok := h.tt.AccessByRole(ui.RoleDialog, "Files"); ok {
		t.Fatal("the file manager opened as a dialog")
	}
	if _, ok := h.tt.AccessByRole(ui.RoleGroup, "Footer of local"); !ok {
		t.Fatal("the terminal footer is gone while the file panel is open")
	}
	list := h.group("Directory")
	editor := h.group("Editor")
	if editor.H < 450 || list.H < 450 {
		t.Fatalf("near-empty folder shrank the panes: directory %v editor %v", list, editor)
	}
	if n := h.countText("Double-click a file to edit it"); n != 1 {
		t.Fatalf("empty-editor hint shown %d times", n)
	}
	h.assertFooterReadings()
	h.assertPathClear(filepath.Base(dir))
	if abs32(editor.H-list.H) > 8 {
		t.Fatalf("directory and editor heights differ: %v vs %v", list.H, editor.H)
	}
	narrow, _ := tab.Term.Size()
	if narrow >= cols {
		t.Fatalf("terminal cols stayed %d with the panel open (was %d)", narrow, cols)
	}
	h.tt.Move(8, 8)
	h.tt.Frame()
	h.shot("files-panel-side")

	h.press("files")
	h.waitGone("only.txt")
	h.press("files")
	h.waitText("only.txt")

	h.clickTerminal()
	if !h.tt.Focused("Terminal") {
		t.Fatal("clicking the terminal did not give it the keyboard")
	}
	h.tt.Type("panelok")
	h.waitFor("terminal echo", func() bool {
		return strings.Contains(tab.Term.Text(), "panelok")
	})

	h.doubleClick("only.txt")
	h.waitEditor("only.txt")
	h.clickTerminal()
	h.tt.Frame()
	if !h.tt.Focused("Terminal") {
		t.Fatal("the terminal lost the keyboard")
	}
	before, _ := h.tt.AccessByRole(ui.RoleTextField, "only.txt")
	h.tt.Type("TERMMARK")
	h.tt.Frame()
	after, ok := h.tt.AccessByRole(ui.RoleTextField, "only.txt")
	if !ok || after.Value != before.Value {
		t.Fatalf("terminal keys reached the editor: %q -> %q", before.Value, after.Value)
	}
	h.waitFor("terminal mark", func() bool {
		return strings.Contains(tab.Term.Text(), "TERMMARK")
	})

	h.focusEditor("only.txt")
	if !h.tt.Focused("only.txt") {
		t.Fatal("clicking the editor did not focus it")
	}
	h.tt.Type("EDITONLY")
	h.tt.Frame()
	got, ok := h.tt.AccessByRole(ui.RoleTextField, "only.txt")
	if !ok || !strings.Contains(got.Value, "EDITONLY") {
		t.Fatalf("the editor did not take the key: %q", got.Value)
	}
	if strings.Contains(tab.Term.Text(), "EDITONLY") {
		t.Fatal("the editor's key was typed into the terminal")
	}
	h.press("find")
	h.tt.Frame()
	if h.tt.HasText("Find in terminal") {
		t.Fatal("terminal search opened while the editor had the keyboard")
	}
	h.clickTerminal()
	h.press("find")
	h.waitText("Find in terminal")
}

// TestFiles_PanelSplittersAndMaximize drags both dividers, stops at the
// minimums, and maximizes the panel.
func TestFiles_PanelSplittersAndMaximize(t *testing.T) {
	dir := t.TempDir()
	writeText(t, filepath.Join(dir, "only.txt"), "hello\n")
	h := newHarness(t, harnessOpts{files: homes{local: dir, byHost: map[model.ID]string{}}})
	if _, err := h.app.Model.OpenLocal(dir); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.hideMinimap()
	h.press("files")
	h.waitText("only.txt")

	list := h.group("Directory")
	listSplit := h.groupRole(ui.RoleSplitter, "Resize the directory list")
	h.drag(listSplit.X+listSplit.W/2, listSplit.Y+listSplit.H/2, listSplit.X+listSplit.W/2+70, listSplit.Y+listSplit.H/2)
	h.tt.Frame()
	if wider := h.group("Directory"); wider.W < list.W+30 {
		t.Fatalf("directory width %v -> %v, want it wider", list.W, wider.W)
	}
	listSplit = h.groupRole(ui.RoleSplitter, "Resize the directory list")
	h.drag(listSplit.X+listSplit.W/2, listSplit.Y+20, listSplit.X+listSplit.W/2-400, listSplit.Y+20)
	h.tt.Frame()
	editor := h.group("Editor")
	if editor.W < list.W {
		t.Fatalf("editor width %v did not grow when the list shrank", editor.W)
	}
	listSplit = h.groupRole(ui.RoleSplitter, "Resize the directory list")
	h.drag(listSplit.X+listSplit.W/2, listSplit.Y+20, listSplit.X+listSplit.W/2+800, listSplit.Y+20)
	h.tt.Frame()
	if editor = h.group("Editor"); editor.W < 200 {
		t.Fatalf("editor width %v, the list divider passed its minimum", editor.W)
	}

	panel := h.group("Files")
	blockW, _ := h.blockSize("local")
	split := h.groupRole(ui.RoleSplitter, "Resize the file panel")
	// The default already favors the editor, so the drag gives the terminal
	// back some width.
	h.drag(split.X+split.W/2, split.Y+split.H/2, split.X+split.W/2+70, split.Y+split.H/2)
	h.tt.Frame()
	shrunkPanel := h.group("Files")
	grownTerm, _ := h.blockSize("local")
	if shrunkPanel.W > panel.W-40 {
		t.Fatalf("panel width %v -> %v, want it narrower", panel.W, shrunkPanel.W)
	}
	if grownTerm < blockW+30 {
		t.Fatalf("terminal width %v -> %v, want it wider", blockW, grownTerm)
	}
	h.tt.Move(8, 8)
	h.tt.Frame()
	h.shot("files-panel-resized")

	split = h.groupRole(ui.RoleSplitter, "Resize the file panel")
	h.drag(split.X+split.W/2, split.Y+40, split.X+split.W/2-900, split.Y+40)
	h.tt.Frame()
	blocked, _ := h.blockSize("local")
	if blocked < 230 {
		t.Fatalf("terminal squeezed to %v, the minimum is about 240", blocked)
	}
	split = h.groupRole(ui.RoleSplitter, "Resize the file panel")
	h.drag(split.X+split.W/2, split.Y+40, split.X+split.W/2+900, split.Y+40)
	h.tt.Frame()
	narrowPanel := h.group("Files")
	if narrowPanel.W < 460 {
		t.Fatalf("panel width %v, want at least the minimum card", narrowPanel.W)
	}

	h.tt.Frame()
	if lay := h.app.Settings.Values().Files; lay.Panel <= 0 || lay.List <= 0 {
		t.Fatalf("the split was not remembered: %+v", lay)
	}
	remembered := h.group("Files").W

	h.click("Maximize")
	h.tt.Frame()
	if _, ok := h.tt.AccessByRole(ui.RoleGroup, "Footer of local"); ok {
		t.Fatal("maximize left the terminal block on screen")
	}
	full := h.group("Files")
	if full.W < 900 || full.H < 600 {
		t.Fatalf("maximized panel = %v", full)
	}
	h.tt.Move(8, 8)
	h.tt.Frame()
	h.shot("files-panel-max")
	h.click("Restore")
	h.tt.Frame()
	if _, ok := h.tt.AccessByRole(ui.RoleGroup, "Footer of local"); !ok {
		t.Fatal("restore did not bring the terminal back")
	}
	if got := h.group("Files").W; abs32(got-remembered) > 20 {
		t.Fatalf("restored width %v, want about %v", got, remembered)
	}

	h.restart()
	if len(h.app.Model.Blocks()) == 0 {
		if _, err := h.app.Model.OpenLocal(dir); err != nil {
			t.Fatal(err)
		}
		h.tt.Frame()
	}
	h.press("files")
	h.waitText("only.txt")
	if got := h.group("Files").W; abs32(got-remembered) > 30 {
		t.Fatalf("reopened width %v, remembered %v", got, remembered)
	}
}

// TestFiles_PanelFitsANarrowWindow stacks the panel under the terminal
// when the two cannot sit side by side.
func TestFiles_PanelFitsANarrowWindow(t *testing.T) {
	dir := t.TempDir()
	writeText(t, filepath.Join(dir, "only.txt"), "hello\n")
	h := newHarness(t, harnessOpts{files: homes{local: dir, byHost: map[model.ID]string{}}})
	if _, err := h.app.Model.OpenLocal(dir); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.hideMinimap()
	h.tt.SetSize(760, 640)
	h.press("files")
	h.waitText("only.txt")
	panel := h.group("Files")
	foot, ok := h.tt.AccessByRole(ui.RoleGroup, "Footer of local")
	if !ok {
		t.Fatal("the narrow window hid the terminal footer")
	}
	if overlaps(panel, foot.Bounds) {
		t.Fatalf("panel %v overlaps the footer %v", panel, foot.Bounds)
	}
	if panel.Y < foot.Bounds.Y {
		t.Fatalf("panel at y %v is not below the footer at y %v", panel.Y, foot.Bounds.Y)
	}
	editor := h.group("Editor")
	if editor.H < 80 || editor.W < 200 {
		t.Fatalf("editor collapsed in the narrow window: %v", editor)
	}
	if n := h.countText("Double-click a file to edit it"); n != 1 {
		t.Fatalf("empty-editor hint shown %d times", n)
	}
	h.assertFooterReadings()
	h.assertPathClear(filepath.Base(dir))
	h.tt.Move(8, 8)
	h.tt.Frame()
	h.shot("files-panel-narrow")
	winW, winH := float32(760), float32(640)
	for _, r := range []ui.Rect{panel, foot.Bounds, editor} {
		if r.X < -1 || r.Y < -1 || r.X+r.W > winW+1 || r.Y+r.H > winH+1 {
			t.Fatalf("rect %v leaves the %vx%v window", r, winW, winH)
		}
	}
}

// TestFiles_PanelEditorFitsBesideTheTerminal opens a code file at the
// default split and checks the status line and the find bar stay inside
// the editor.
func TestFiles_PanelEditorFitsBesideTheTerminal(t *testing.T) {
	dir := t.TempDir()
	writeText(t, filepath.Join(dir, "main.go"), sampleGo)
	h := newHarness(t, harnessOpts{files: homes{local: dir, byHost: map[model.ID]string{}}})
	if _, err := h.app.Model.OpenLocal(dir); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.hideMinimap()
	h.press("files")
	h.waitText("main.go")
	h.doubleClick("main.go")
	h.waitEditor("main.go")
	h.waitText("Go")
	h.waitText("Wrap off")
	h.waitText("Tabs: 4")
	if !h.hasExact("LF") {
		t.Fatal("the status line has no line ending")
	}
	if !h.gutterInk("main.go") {
		t.Fatal("the editor gutter does not show line numbers")
	}
	h.assertStatusFits()
	h.tt.Move(8, 8)
	h.tt.Frame()
	h.shot("files-panel-editor")

	h.focusEditor("main.go")
	h.tt.Key(ui.Cmd, ui.KeyF)
	h.waitFor("editor find", func() bool {
		_, ok := h.tt.AccessByRole(ui.RoleToolbar, "Find")
		return ok
	})
	find, ok := h.tt.AccessByRole(ui.RoleToolbar, "Find")
	if !ok {
		t.Fatal("find bar missing")
	}
	editor := h.group("Editor")
	list := h.group("Directory")
	if overlaps(find.Bounds, list) {
		t.Fatalf("find bar %v overlaps the directory %v", find.Bounds, list)
	}
	if find.Bounds.X < editor.X-2 || find.Bounds.X+find.Bounds.W > editor.X+editor.W+2 {
		t.Fatalf("find bar %v is outside the editor %v", find.Bounds, editor)
	}
	h.tt.Move(8, 8)
	h.tt.Frame()
	h.shot("files-panel-find")
}

func (h *harness) group(name string) ui.Rect {
	h.t.Helper()
	return h.groupRole(ui.RoleGroup, name)
}

func (h *harness) groupRole(role ui.Role, name string) ui.Rect {
	h.t.Helper()
	h.tt.Frame()
	info, ok := h.tt.AccessByRole(role, name)
	if !ok {
		h.t.Fatalf("no %v %q; screen: %q", role, name, h.tt.Texts())
	}
	return info.Bounds
}

func (h *harness) blockSize(name string) (w, height float32) {
	h.t.Helper()
	h.tt.Frame()
	b := blockByName(h, name)
	r, ok := h.app.Model.Placement().Rect(string(b.ID))
	if !ok {
		h.t.Fatalf("no placement for %s", name)
	}
	return r.W, r.H
}

func (h *harness) hideMinimap() {
	h.t.Helper()
	if p := h.app.Model.MinimapPrefs(); !p.Hidden {
		p.Hidden = true
		h.app.Model.SetMinimap(p)
	}
}

func (h *harness) clickTerminal() {
	h.t.Helper()
	r := h.group("Terminal")
	h.tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	h.tt.Frame()
}

// assertFooterReadings checks the resource labels do not paint on top of
// each other. The percentages sit in the same row, so a label that overlaps
// the next one is the narrow-footer bug.
func (h *harness) assertFooterReadings() {
	h.t.Helper()
	h.tt.Frame()
	var rects []ui.Rect
	for _, name := range []string{"CPU", "Mem", "Disk"} {
		r, ok := h.tt.Find(name)
		if !ok {
			h.t.Fatalf("footer lacks %q; screen: %q", name, h.tt.Texts())
		}
		if r.W < 8 || r.H < 6 {
			h.t.Fatalf("%q has no size %v", name, r)
		}
		rects = append(rects, r)
	}
	for i := range rects {
		for j := i + 1; j < len(rects); j++ {
			if overlaps(rects[i], rects[j]) {
				h.t.Fatalf("footer labels overlap %v and %v", rects[i], rects[j])
			}
		}
	}
	// Each label is to the left of the next, with a gap. Overlapping
	// percentages used to land inside the next label's box.
	for i := range rects[:len(rects)-1] {
		if rects[i].X+rects[i].W > rects[i+1].X-2 {
			h.t.Fatalf("%v runs into %v", rects[i], rects[i+1])
		}
	}
}

// assertPathClear checks the current folder is on screen and the file
// actions do not cover it.
func (h *harness) assertPathClear(current string) {
	h.t.Helper()
	h.tt.Frame()
	cur, ok := h.tt.Find(current)
	if !ok {
		h.t.Fatalf("current folder %q is not visible; screen: %q", current, h.tt.Texts())
	}
	for _, name := range []string{"New folder", "Rename", "Delete", "Upload", "Download"} {
		r, found := h.tt.Find(name)
		if !found {
			h.t.Fatalf("missing %s", name)
		}
		if overlaps(cur, r) {
			h.t.Fatalf("%q %v overlaps %s %v", current, cur, name, r)
		}
	}
}

// assertStatusFits checks the editor status texts do not cover each other
// and sit inside the editor.
func (h *harness) assertStatusFits() {
	h.t.Helper()
	h.tt.Frame()
	editor := h.group("Editor")
	var rects []ui.Rect
	for _, name := range []string{"Wrap off", "LF", "Go", "Tabs: 4"} {
		r, ok := h.tt.Find(name)
		if !ok {
			h.t.Fatalf("status lacks %q; screen: %q", name, h.tt.Texts())
		}
		if r.Y < editor.Y-1 || r.Y+r.H > editor.Y+editor.H+2 {
			h.t.Fatalf("%q %v is outside the editor %v", name, r, editor)
		}
		rects = append(rects, r)
	}
	for i := range rects {
		for j := i + 1; j < len(rects); j++ {
			if overlaps(rects[i], rects[j]) {
				h.t.Fatalf("status texts overlap %v and %v", rects[i], rects[j])
			}
		}
	}
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
