package ui_test

import (
	"strings"
	"testing"
	"time"

	"github.com/zdva/tako/internal/workspace"
)

func TestMenus_NewTabAndDuplicateTab(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.openAll(1)
	b := h.app.Model.Blocks()[0]
	feedTab(t, b.Tabs[0], "/var/one")

	hx, hy := h.headerPoint("web-01")
	h.tt.RightClickAt(hx, hy)
	h.tt.Frame()
	assertTabActions(t, h.tt.Menu())
	h.tt.CloseMenu()

	clickNamed(h, "More actions")
	assertTabActions(t, h.tt.Menu())
	before := len(h.srv.Typed())
	if err := h.tt.ChooseMenuItem("New tab"); err != nil {
		t.Fatal(err)
	}
	h.waitFor("second tab", func() bool {
		return len(b.Tabs) == 2 && b.Tabs[1].Pane != nil && b.Tabs[1].Pane.Connected()
	})
	time.Sleep(200 * time.Millisecond)
	h.tt.Frame()
	if got := string(h.srv.Typed()[before:]); strings.Contains(got, "cd ") {
		t.Fatalf("New tab from the ⋯ menu followed the folder: %q", got)
	}

	// The shortcut is New tab as well, still not a cd into the reported folder.
	before = len(h.srv.Typed())
	h.press("new-tab")
	h.waitFor("third tab", func() bool {
		return len(b.Tabs) == 3 && b.Tabs[2].Pane != nil && b.Tabs[2].Pane.Connected()
	})
	time.Sleep(200 * time.Millisecond)
	h.tt.Frame()
	if got := string(h.srv.Typed()[before:]); strings.Contains(got, "cd ") {
		t.Fatalf("the new-tab shortcut followed the folder: %q", got)
	}

	feedTab(t, b.Tabs[2], "/var/two")
	if b.Active != 2 {
		t.Fatalf("active = %d, want the newest tab", b.Active)
	}
	// The minimap floats over the first block's tab chips.
	h.press("minimap")
	h.tt.Frame()
	rightClickTab(h, "shell 1")
	assertTabActions(t, h.tt.Menu())
	if err := h.tt.ChooseMenuItem("Duplicate tab"); err != nil {
		t.Fatalf("%v; menu %q", err, h.tt.Menu())
	}
	h.waitFor("cd into the clicked tab", func() bool {
		return strings.Contains(string(h.srv.Typed()), "cd '/var/one'\n")
	})
	if strings.Contains(string(h.srv.Typed()), "cd '/var/two'\n") {
		t.Fatal("duplicated the active tab instead of the clicked one")
	}
	if len(b.Tabs) != 4 {
		t.Fatalf("tabs = %d, want 4", len(b.Tabs))
	}

	var tx, ty float32
	var foundTerm bool
	for _, info := range h.tt.AccessAll() {
		if info.Name == "Terminal" {
			// The minimap sits on the top-left of the first block. The
			// right side of the grid is the terminal itself.
			tx = float32(info.Bounds.X + info.Bounds.W - 80)
			ty = float32(info.Bounds.Y + info.Bounds.H/2)
			foundTerm = true
			break
		}
	}
	if !foundTerm {
		t.Fatal("no terminal")
	}
	// MyGo draws the terminal menu itself (Copy, Paste, Select All, Clear)
	// and does not let the app add items. Right-click the grid anyway:
	// the retired "open this directory in a new tab" label must not show
	// there or anywhere else. New tab and Duplicate tab are the block and
	// tab menus above, one entry each.
	h.tt.RightClickAt(tx, ty)
	h.tt.Frame()
	shown := strings.Join(h.tt.Menu(), "|") + "|" + strings.Join(h.tt.Texts(), "|")
	for _, gone := range []string{
		"Open this directory in a new tab",
		"Open the current directory in a new tab",
		"在新标签页打开当前目录",
	} {
		if strings.Contains(shown, gone) {
			t.Errorf("terminal still offers %q: %q", gone, shown)
		}
	}
	if menu := strings.Join(h.tt.Menu(), "|"); strings.Contains(menu, "Duplicate tab") &&
		strings.Contains(menu, "Open this directory") {
		t.Fatalf("terminal menu lists the directory action twice: %q", menu)
	}
}

func TestMenus_ChineseNamesNewAndDuplicate(t *testing.T) {
	h := newHarness(t, harnessOpts{locale: "zh_CN.UTF-8"})
	if _, err := h.app.Model.OpenLocal(""); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	hx, hy := h.headerPoint("local")
	h.tt.RightClickAt(hx, hy)
	h.tt.Frame()
	assertChineseTabActions(t, h.tt.Menu())
	h.tt.CloseMenu()

	clickNamed(h, "更多操作")
	assertChineseTabActions(t, h.tt.Menu())
	h.tt.CloseMenu()
	h.press("minimap")
	h.tt.Frame()

	// A local shell may set its own title (Windows PowerShell does). The
	// chip's accessible name is that title, not the "shell 1" fallback.
	tab := h.app.Model.Focused().ActiveTab()
	if tab == nil {
		t.Fatal("no tab")
	}
	rightClickTab(h, tab.Title())
	assertChineseTabActions(t, h.tt.Menu())
}

func assertTabActions(t *testing.T, items []string) {
	t.Helper()
	menu := strings.Join(items, "|")
	newAt, dupAt := -1, -1
	for i, item := range items {
		switch item {
		case "New tab":
			newAt = i
		case "Duplicate tab":
			if dupAt < 0 {
				dupAt = i
			}
		}
	}
	if newAt < 0 || dupAt < 0 || newAt > dupAt {
		t.Fatalf("menu %q should list New tab before Duplicate tab", menu)
	}
	for _, gone := range []string{
		"Open this directory in a new tab",
		"Open the current directory in a new tab",
		"在新标签页打开当前目录",
		"复制会话",
	} {
		if strings.Contains(menu, gone) {
			t.Errorf("menu still has %q: %q", gone, menu)
		}
	}
}

func assertChineseTabActions(t *testing.T, items []string) {
	t.Helper()
	menu := strings.Join(items, "|")
	newAt, dupAt := -1, -1
	for i, item := range items {
		switch item {
		case "新建标签页":
			newAt = i
		case "复制标签页":
			if dupAt < 0 {
				dupAt = i
			}
		}
	}
	if newAt < 0 || dupAt < 0 || newAt > dupAt {
		t.Fatalf("menu %q should list 新建标签页 before 复制标签页", menu)
	}
	for _, gone := range []string{"在新标签页打开当前目录", "复制会话", "在新标签页复制会话"} {
		if strings.Contains(menu, gone) {
			t.Errorf("menu still has %q: %q", gone, menu)
		}
	}
}

func rightClickTab(h *harness, title string) {
	h.t.Helper()
	h.tt.Frame()
	for _, info := range h.tt.AccessAll() {
		if info.Name == title {
			// Left of the chip: the × sits on the right and is a different control.
			h.tt.RightClickAt(float32(info.Bounds.X+12), float32(info.Bounds.Y+info.Bounds.H/2))
			h.tt.Frame()
			return
		}
	}
	h.t.Fatalf("no tab %q", title)
}

func clickNamed(h *harness, name string) {
	h.t.Helper()
	h.tt.Frame()
	for _, info := range h.tt.AccessAll() {
		if info.Name == name {
			h.tt.ClickAt(float32(info.Bounds.X+info.Bounds.W/2), float32(info.Bounds.Y+info.Bounds.H/2))
			h.tt.Frame()
			return
		}
	}
	h.t.Fatalf("no control %q", name)
}

func feedTab(t *testing.T, tab *workspace.Tab, dir string) {
	t.Helper()
	tab.Term.Feed([]byte("\x1b]7;file://localhost" + dir + "\x07"))
	if got := tab.Dir(); got != dir {
		t.Fatalf("Dir() = %q, want %q", got, dir)
	}
}
