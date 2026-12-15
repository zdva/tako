package ui

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/zdva/tako/internal/files"
)

// installContent shows content in tab: a picture, a binary notice, or text.
func (a *App) installContent(tab *editTab, c files.Content) {
	tab.size = c.Size
	tab.mime = fileMIME(tab.base, c.Data)
	tab.hash = c.Hash
	tab.readOnly = !fileWritable(c.Mode)
	if files.IsImageName(tab.base) {
		if src, w, h, ok := decodePreview(c.Data); ok {
			a.installImage(tab, src, w, h)
			return
		}
		a.installBinary(tab)
		return
	}
	if files.IsBinary(c.Data) {
		a.installBinary(tab)
		return
	}
	a.installText(tab, string(c.Data))
}

func (a *App) installImage(tab *editTab, src ui.ImageSource, w, h int) {
	tab.kind = editImage
	tab.ed.Buffer = nil
	tab.image = src
	tab.imgW, tab.imgH = w, h
	tab.imgZoom = 0
	a.files.conflict = nil
}

func (a *App) installBinary(tab *editTab) {
	tab.kind = editBinary
	tab.ed.Buffer = nil
	tab.image = nil
	a.files.conflict = nil
}

func (a *App) installText(tab *editTab, data string) {
	tab.kind = editText
	tab.image = nil
	lang := editor.LanguageForText(tab.base, data)
	if tab.langPinned {
		lang = tab.pinned
	}
	tab.indent, tab.tabSize = detectIndent(data, lang)
	if tab.ed.Buffer == nil {
		buf := editor.NewBuffer(data)
		buf.SetLanguage(lang)
		tab.ed.Buffer = buf
		tab.ed.Label = tab.base
		tab.wantFocus = true
	} else {
		tab.ed.Buffer.SetLanguage(lang)
		tab.ed.Buffer.Reset(data)
	}
	a.files.conflict = nil
}

func (a *App) pinLanguage(tab *editTab, lang *editor.Language) {
	tab.langPinned = true
	tab.pinned = lang
	if tab.ed.Buffer != nil {
		tab.ed.Buffer.SetLanguage(lang)
	}
}

// applyEditor copies the tab's options onto the editor before it is built.
// Line numbers and the active line stay on. Soft wrap follows the tab, not
// a value forced every frame.
func (a *App) applyEditor(t *editTab) {
	t.ed.LineNumbers = editor.LineNumbersOn
	t.ed.NoActiveLine = false
	t.ed.NoFolding = false
	t.ed.SoftWrap = t.wrap
	t.ed.ReadOnly = t.readOnly
	t.ed.TabSize = t.tabSize
	t.ed.Indent = t.indent
	t.ed.Theme = a.codeTheme()
	if t.ed.Bindings == nil {
		t.ed.Bindings = editorWrapBindings()
	}
	if t.ed.OnInput == nil {
		t.ed.OnInput = t.takeInput
	}
}

// codeTheme is the editor's colors from the window theme, on the sheet's
// surface, so light and dark follow Tako's tokens.
func (a *App) codeTheme() *editor.Theme {
	th := editor.DefaultTheme(a.tk.UI())
	th.Background = a.tk.Surface
	th.Text = a.tk.Text
	th.Cursor = a.tk.Accent
	th.LineNumber = a.tk.Text3
	th.ActiveLineNumber = a.tk.Text
	return th
}

// takeInput toggles soft wrap on Alt+Z, the same chord on both platforms.
// The editor's own toggle is unbound so it cannot drift from the tab.
func (t *editTab) takeInput(ev ui.InputEvent) bool {
	if ev.Kind != ui.InputKeyDown || ev.Mods != ui.Alt || ev.Key != ui.KeyZ {
		return false
	}
	t.wrap = !t.wrap
	return true
}

func editorWrapBindings() []editor.Binding {
	b := []editor.Binding{{Mods: ui.Alt, Key: ui.KeyZ, Command: editor.NoCommand}}
	if ui.Cmd == ui.Super {
		// ⌘K Z would flip the editor's own flag, which this tab does not read.
		b = append(b, editor.Binding{
			Mods: ui.Super, Key: ui.KeyK, ThenKey: ui.KeyZ, Command: editor.NoCommand,
		})
	}
	return b
}

// skipEditorShortcut reports an app chord the editor should keep.
// text is true while the file panel has the keyboard and a text buffer is
// open, which is when find belongs to the editor. A focused terminal keeps
// search. Other chords are skipped only while the editor itself has the
// keyboard, and only when they are the editor's own keys.
func (a *App) skipEditorShortcut(text, focused bool, s shortcut) bool {
	if text && s.act == actFind {
		return true
	}
	if !focused {
		return false
	}
	k, _ := s.keyOf()
	return editorOwnsKey(s.mods(), k)
}

type editorChord struct {
	mods ui.Modifiers
	key  ui.Key
}

var editorChords = sync.OnceValue(func() map[editorChord]struct{} {
	out := make(map[editorChord]struct{})
	for _, b := range editor.DefaultBindings() {
		if b.Command == editor.NoCommand {
			continue
		}
		out[editorChord{b.Mods, b.Key}] = struct{}{}
		if b.ThenKey != 0 {
			out[editorChord{b.ThenMods, b.ThenKey}] = struct{}{}
		}
	}
	return out
})

func editorOwnsKey(mods ui.Modifiers, key ui.Key) bool {
	_, ok := editorChords()[editorChord{mods, key}]
	return ok
}

func fileWritable(mode fs.FileMode) bool {
	perm := mode.Perm()
	if perm == 0 {
		return true
	}
	return perm&0o222 != 0
}

func fileMIME(name string, data []byte) string {
	if mime := imageMIME(name); mime != "" {
		return mime
	}
	ct, _, _ := strings.Cut(http.DetectContentType(data), ";")
	return strings.TrimSpace(ct)
}

func imageMIME(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	default:
		return ""
	}
}

func decodePreview(data []byte) (ui.ImageSource, int, int, bool) {
	src, err := ui.DecodeImage(data)
	if err != nil || src == nil {
		return nil, 0, 0, false
	}
	w, h := previewPixels(src)
	if w <= 0 || h <= 0 {
		return nil, 0, 0, false
	}
	return src, w, h, true
}

func previewPixels(src ui.ImageSource) (int, int) {
	switch s := src.(type) {
	case *ui.Bitmap:
		return s.Size()
	case *ui.SVG:
		w, h := s.Size()
		return int(w), int(h)
	default:
		w, h := ui.ImageSize(src)
		return int(w), int(h)
	}
}

func (t *editTab) zoomBy(factor float32) {
	z := t.imgZoom
	if z == 0 {
		z = 1
	}
	t.imgZoom = min(max(z*factor, 0.1), 8)
}

// detectIndent reads the indentation the text already uses. With none, it
// follows the language (Go's tabs), else spaces of width 4.
func detectIndent(text string, lang *editor.Language) (editor.IndentStyle, int) {
	tabs, spaces, width := 0, 0, 0
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			continue
		}
		switch line[0] {
		case '\t':
			tabs++
		case ' ':
			n := len(line) - len(strings.TrimLeft(line, " "))
			if n < len(line) {
				spaces++
				width = indentGCD(width, n)
			}
		}
	}
	style, size := languageIndent(lang)
	switch {
	case tabs == 0 && spaces == 0:
		return style, size
	case tabs > spaces:
		return editor.IndentTabs, size
	}
	if width >= 2 && width <= 8 {
		size = width
	}
	return editor.IndentSpaces, size
}

func languageIndent(lang *editor.Language) (editor.IndentStyle, int) {
	size := 4
	if lang != nil && lang.TabSize > 0 {
		size = lang.TabSize
	}
	if lang != nil && lang.HardTabs {
		return editor.IndentTabs, size
	}
	return editor.IndentSpaces, size
}

func indentGCD(a, b int) int {
	if a == 0 {
		return b
	}
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// visualColumn is the caret's column in characters, with tabs expanded.
func visualColumn(line string, byteCol, tabSize int) int {
	if tabSize <= 0 {
		tabSize = 4
	}
	if byteCol > len(line) {
		byteCol = len(line)
	}
	col := 0
	for i := 0; i < byteCol; {
		r, size := utf8.DecodeRuneInString(line[i:])
		if r == '\t' {
			col += tabSize - (col % tabSize)
		} else {
			col++
		}
		i += max(size, 1)
	}
	return col
}
