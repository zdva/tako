package ui_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/zdva/tako/internal/model"
	tui "github.com/zdva/tako/internal/ui"
)

const sampleGo = "package main\n\nimport \"fmt\"\n\n// greet prints a line.\nfunc greet(name string) string {\n\treturn fmt.Sprintf(\"hi %s\", name)\n}\n\nfunc main() {\n\tfmt.Println(greet(\"tako\"))\n}\n"

func TestFiles_EditorShowsLanguageFindAndStatus(t *testing.T) {
	dir := t.TempDir()
	writeText(t, filepath.Join(dir, "main.go"), sampleGo)
	writeText(t, filepath.Join(dir, "app.py"), "def main():\n    print('hi')\n")
	writeText(t, filepath.Join(dir, "data.json"), "{\n  \"a\": 1\n}\n")
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("hello\r\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	h := openFiles(t, dir)
	h.waitText("main.go")

	h.doubleClick("main.go")
	h.waitEditor("main.go")
	if !h.gutterInk("main.go") {
		t.Fatal("the editor gutter does not show line numbers")
	}
	h.waitText("Go")
	h.waitText("Tabs: 4")
	if !h.hasExact("LF") {
		t.Fatalf("line ending missing; screen: %q", h.tt.Texts())
	}
	h.waitText("1:1")
	h.waitText("Wrap off")
	h.shot("editor-code")

	h.click("Go")
	h.waitText("Plain text")
	var item ui.AccessInfo
	found := false
	for _, n := range h.tt.AccessAll() {
		if n.Role == ui.RoleMenuItemRadio && n.Name == "JSON" {
			item = n
			found = true
		}
	}
	if !found {
		t.Fatal("the language menu has no JSON item")
	}
	h.tt.ClickAt(item.Bounds.X+item.Bounds.W/2, item.Bounds.Y+item.Bounds.H/2)
	h.tt.Frame()
	btn, ok := h.tt.AccessByRole(ui.RoleMenuButton, "JSON")
	if !ok {
		t.Fatalf("language button = missing JSON; screen: %q", h.tt.Texts())
	}
	_ = btn

	h.click("Wrap off")
	h.waitText("Wrap on")
	h.click("Wrap on")
	h.waitText("Wrap off")

	h.press("close-tab")
	h.tt.Frame()
	h.doubleClick("app.py")
	h.waitEditor("app.py")
	h.waitText("Python")
	h.waitText("Spaces: 4")
	h.press("close-tab")
	h.tt.Frame()
	h.doubleClick("data.json")
	h.waitEditor("data.json")
	h.waitText("JSON")
	h.waitText("Spaces: 2")
	h.press("close-tab")
	h.tt.Frame()
	h.doubleClick("note.txt")
	h.waitEditor("note.txt")
	if !h.hasExact("CRLF") {
		t.Fatalf("CRLF missing; screen: %q", h.tt.Texts())
	}
	h.waitText("Read-only")
	ro, ok := h.tt.AccessByRole(ui.RoleTextField, "note.txt")
	if !ok || !ro.ReadOnly {
		t.Fatal("a mode 0444 file is editable")
	}
	h.press("close-tab")
	h.tt.Frame()
	h.doubleClick("main.go")
	h.waitEditor("main.go")

	h.focusEditor("main.go")
	h.tt.Key(ui.Cmd, ui.KeySlash)
	h.tt.Frame()
	info, ok := h.tt.AccessByRole(ui.RoleTextField, "main.go")
	if !ok || !strings.Contains(info.Value, "//") {
		t.Fatalf("toggle comment did not comment the line: %q", info.Value)
	}

	mods := ui.Ctrl | ui.Alt
	if runtime.GOOS == "darwin" {
		mods = ui.Super | ui.Alt
	}
	h.focusEditor("main.go")
	h.tt.Key(mods, ui.KeyDown)
	h.tt.Frame()
	h.waitText("2 selections")
	h.tt.Key(0, ui.KeyEscape)
	h.tt.Frame()

	h.focusEditor("main.go")
	h.tt.Key(ui.Ctrl, ui.KeyG)
	h.waitText("Go to line")
	h.tt.Type("10")
	h.tt.Key(0, ui.KeyEnter)
	h.waitText("10:1")

	// The docked editor is narrower than the old dialog. Maximize gives the
	// find bar the width it uses for the match count and the option toggles.
	h.click("Maximize")
	h.tt.Frame()
	h.focusEditor("main.go")
	h.tt.Key(ui.Cmd, ui.KeyF)
	h.waitFor("editor find", func() bool {
		_, ok := h.tt.AccessByRole(ui.RoleToolbar, "Find")
		return ok
	})
	// Opening find copies the word under the caret into the query, so replace
	// the field rather than typing into it.
	h.replaceField("Find", "fmt")
	h.waitText("of 3")
	if !h.tt.HasText("Aa") || !h.tt.HasText(".*") {
		t.Fatalf("find options missing; screen: %q", h.tt.Texts())
	}
	h.click("Replace")
	h.shot("editor-find")
	h.typeInto("Replace", "FMT")
	h.click("Replace All")
	h.waitFor("replaced", func() bool {
		got, ok := h.tt.AccessByRole(ui.RoleTextField, "main.go")
		return ok && strings.Contains(got.Value, "FMT") && !strings.Contains(got.Value, "fmt")
	})
}

func TestFiles_EditorOpensImagesAndBinary(t *testing.T) {
	dir := t.TempDir()
	writePNG(t, filepath.Join(dir, "dot.png"), 480, 200)
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20" viewBox="0 0 40 20"><rect width="40" height="20" fill="#3366cc"/></svg>`
	writeText(t, filepath.Join(dir, "mark.svg"), svg)
	if err := os.WriteFile(filepath.Join(dir, "bad.bin"), []byte{'a', 0, 'b'}, 0o644); err != nil {
		t.Fatal(err)
	}
	h := openFiles(t, dir)
	h.waitText("dot.png")

	h.doubleClick("dot.png")
	h.waitText("480×200")
	h.waitText("image/png")
	h.waitText("View only")
	if _, ok := h.tt.AccessByRole(ui.RoleTextField, "dot.png"); ok {
		t.Fatal("a png opened in the text editor")
	}
	if _, ok := h.tt.AccessByRole(ui.RoleImage, "dot.png"); !ok {
		t.Fatal("a png did not show an image")
	}
	h.click("Zoom in")
	h.waitText("125%")
	h.click("Actual size")
	h.waitText("100%")
	h.click("Fit")
	h.waitGone("100%")
	h.shot("editor-image")

	h.doubleClick("mark.svg")
	h.waitText("40×20")
	h.waitText("image/svg+xml")
	if _, ok := h.tt.AccessByRole(ui.RoleTextField, "mark.svg"); ok {
		t.Fatal("an svg opened in the text editor")
	}
	if _, ok := h.tt.AccessByRole(ui.RoleImage, "mark.svg"); !ok {
		t.Fatal("an svg did not show an image")
	}

	h.doubleClick("bad.bin")
	h.waitText("Binary file")
	h.waitText("not UTF-8")
	h.waitText("Size")
	if _, ok := h.tt.AccessByRole(ui.RoleTextField, "bad.bin"); ok {
		t.Fatal("a binary file was given an editor")
	}
	h.shot("editor-binary")
}

func TestFiles_EditorShortcutsLeaveTheAppChords(t *testing.T) {
	dir := t.TempDir()
	writeText(t, filepath.Join(dir, "main.go"), sampleGo)
	h := openFiles(t, dir)
	h.waitText("main.go")
	h.doubleClick("main.go")
	h.waitEditor("main.go")

	h.focusEditor("main.go")
	h.press("palette")
	h.waitText("Commands")
	h.tt.Key(0, ui.KeyEscape)
	h.waitGone("Commands")

	hidden := h.app.Model.MinimapPrefs().Hidden
	h.focusEditor("main.go")
	h.press("minimap")
	h.tt.Frame()
	if h.app.Model.MinimapPrefs().Hidden == hidden {
		t.Fatal("the minimap shortcut did nothing while the editor was focused")
	}
	synced := h.app.Model.Focused().Synced
	h.focusEditor("main.go")
	h.press("sync-block")
	h.tt.Frame()
	if h.app.Model.Focused().Synced == synced {
		t.Fatal("sync did nothing while the editor was focused")
	}

	// The macOS table uses ⌘. Super+F must not open terminal search, and
	// Super+P must still open the palette, including on a Linux runner.
	t.Cleanup(tui.SetGOOS("linux"))
	tui.SetGOOS("darwin")
	h.tt.Frame()
	h.focusEditor("main.go")
	h.tt.Key(ui.Super, ui.KeyF)
	h.tt.Frame()
	if h.tt.HasText("Find in terminal") {
		t.Fatal("⌘F opened terminal search while a text file was open")
	}
	h.tt.Key(ui.Super, ui.KeyP)
	h.waitText("Commands")
}

func openFiles(t *testing.T, dir string) *harness {
	t.Helper()
	h := newHarness(t, harnessOpts{files: homes{local: dir, byHost: map[model.ID]string{}}})
	if _, err := h.app.Model.OpenLocal(dir); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	h.clickFolder(dir)
	return h
}

func (h *harness) waitEditor(name string) {
	h.t.Helper()
	h.waitFor("editor "+name, func() bool {
		_, ok := h.tt.AccessByRole(ui.RoleTextField, name)
		return ok
	})
}

func (h *harness) hasExact(s string) bool {
	h.t.Helper()
	return slices.Contains(h.tt.Texts(), s)
}

// gutterInk reports a dark current-line number in the gutter. Other numbers
// are muted; the line with the caret is painted in the text color.
func (h *harness) gutterInk(name string) bool {
	h.t.Helper()
	info, ok := h.tt.AccessByRole(ui.RoleTextField, name)
	if !ok {
		return false
	}
	// The current line's number is only a few pixels tall, so the step is
	// one DIP. It sits inset from the field's left edge.
	for x := float32(24); x <= 36; x++ {
		for y := float32(0); y < 28 && y < info.Bounds.H; y++ {
			p := h.pixel(info.Bounds.X+x, info.Bounds.Y+y)
			if p[0] < 60 && p[1] < 60 && p[2] < 60 {
				return true
			}
		}
	}
	return false
}

func writeText(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{R: uint8(40 + x*180/max(w, 1)), G: uint8(80 + y*120/max(h, 1)), B: 180, A: 255})
		}
	}
	// A solid mark so the preview reads as a picture, not a single pixel.
	for y := h / 4; y < h*3/4; y++ {
		for x := w / 4; x < w/2; x++ {
			img.Set(x, y, color.NRGBA{R: 220, G: 48, B: 48, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
