package ui

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func (a *App) editorPane(c *ui.Context) {
	t := a.files.tab()
	switch {
	case t == nil:
		ui.Box(c).Grow(1).Center().Children(func() {
			a.caption(c, a.T(kFilesHint))
		})
	case t.kind == editImage:
		a.imagePreview(c, t)
	case t.kind == editBinary:
		a.binaryPreview(c, t)
	case t.kind != editText || t.ed.Buffer == nil:
		ui.Box(c).Grow(1).Center().Children(func() {
			a.caption(c, a.T(kXferLoading))
		})
	default:
		a.textEditor(c, t)
	}
}

func (a *App) textEditor(c *ui.Context, t *editTab) {
	a.applyEditor(t)
	view := editor.View(c, &t.ed).Grow(1).MinHeight(0).MinWidth(0)
	if t.wantFocus {
		t.wantFocus = false
		view.Focus()
	}
	a.editorStatus(c, t)
}

func (a *App) editorStatus(c *ui.Context, t *editTab) {
	line, col := t.cursorPos()
	// The caret stays put. The rest scrolls sideways when the editor is
	// narrower than the line of status, instead of painting over itself.
	ui.Row(c).Height(statusH).Padding(0, 8).Gap(8).Shrink(0).MinWidth(0).AlignItems(ui.Center).Background(a.tk.Surface2).Children(func() {
		a.statusText(c, a.T(kEditorCursor, line, col)).Shrink(0)
		if label := a.selectionLabel(t); label != "" {
			a.statusText(c, label).Shrink(0)
		}
		ui.ScrollHorizontal(c).Grow(1).MinWidth(0).Gap(8).AlignItems(ui.Center).Justify(ui.End).Children(func() {
			if ui.Button(c, a.wrapLabel(t)).FontSize(11).Height(22).Padding(0, 8).Shrink(0).Clicked() {
				t.wrap = !t.wrap
			}
			a.statusText(c, a.indentLabel(t)).Shrink(0)
			a.statusText(c, a.endingLabel(t)).Shrink(0)
			a.languageButton(c, t)
			if t.readOnly {
				a.statusText(c, a.T(kEditorReadOnly)).Shrink(0)
			}
		})
	})
}

func (a *App) statusText(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).FontSize(11).TextColor(a.tk.Text2).FontFeatures("tnum").SingleLine()
}

func (t *editTab) cursorPos() (line, col int) {
	p := t.ed.CursorPos()
	line = p.Line + 1
	col = 1
	if t.ed.Buffer == nil {
		return line, col
	}
	return line, visualColumn(t.ed.Buffer.Line(p.Line), p.Col, t.tabSize) + 1
}

func (a *App) selectionLabel(t *editTab) string {
	sels := t.ed.Selections()
	if len(sels) > 1 {
		return a.T(kEditorSelections, len(sels))
	}
	if len(sels) == 1 && sels[0].Anchor != sels[0].Head {
		n := utf8.RuneCountInString(t.ed.SelectedText())
		if n > 0 {
			return a.T(kEditorSelected, n)
		}
	}
	return ""
}

func (a *App) wrapLabel(t *editTab) string {
	if t.wrap {
		return a.T(kEditorWrapOn)
	}
	return a.T(kEditorWrapOff)
}

func (a *App) indentLabel(t *editTab) string {
	size := t.tabSize
	if size <= 0 {
		size = 4
	}
	if t.indent == editor.IndentTabs {
		return a.T(kEditorTabs, size)
	}
	return a.T(kEditorSpaces, size)
}

func (a *App) endingLabel(t *editTab) string {
	if t.ed.Buffer == nil {
		return a.T(kEditorLF)
	}
	switch t.ed.Buffer.LineEnding() {
	case "\r\n":
		return a.T(kEditorCRLF)
	case "\r":
		return a.T(kEditorCR)
	default:
		return a.T(kEditorLF)
	}
}

func (a *App) langName(t *editTab) string {
	if t.ed.Buffer == nil || t.ed.Buffer.Language() == nil {
		return a.T(kEditorPlain)
	}
	return t.ed.Buffer.Language().Name
}

func (a *App) languageButton(c *ui.Context, t *editTab) {
	ui.PopoverMenuButton(c, a.langName(t), func(m *ui.Menu) {
		a.languageMenu(m, t)
	}).FontSize(11).Height(22).Padding(0, 8).Shrink(0).Tooltip(a.T(kEditorLanguage))
}

func (a *App) languageMenu(m *ui.Menu, t *editTab) {
	m.MaxWidth(240)
	cur := (*editor.Language)(nil)
	if t.ed.Buffer != nil {
		cur = t.ed.Buffer.Language()
	}
	if m.Item(a.T(kEditorPlain)).Radio(cur == nil).Chosen() {
		a.pinLanguage(t, nil)
	}
	m.Separator()
	langs := slices.Clone(editor.Languages())
	slices.SortFunc(langs, func(x, y *editor.Language) int {
		return strings.Compare(x.Name, y.Name)
	})
	for _, lang := range langs {
		if m.Item(lang.Name).Radio(lang == cur).Chosen() {
			a.pinLanguage(t, lang)
		}
	}
}

func (a *App) imagePreview(c *ui.Context, t *editTab) {
	ui.Column(c).Grow(1).MinHeight(0).MinWidth(0).Children(func() {
		a.imageTools(c, t)
		a.imageStage(c, t)
		a.viewerStatus(c, t, a.T(kEditorDim, t.imgW, t.imgH))
	})
}

func (a *App) imageTools(c *ui.Context, t *editTab) {
	ui.Row(c).Height(36).Padding(4, 10).Gap(6).Shrink(0).AlignItems(ui.Center).Children(func() {
		a.imageTool(c, kEditorZoomOut, func() { t.zoomBy(0.8) })
		if t.imgZoom != 0 {
			a.statusText(c, a.zoomLabel(t))
		}
		a.imageTool(c, kEditorZoomIn, func() { t.zoomBy(1.25) })
		a.imageTool(c, kEditorActual, t.zoomActual)
		a.imageTool(c, kEditorFit, func() { t.imgZoom = 0 })
	})
}

func (a *App) imageTool(c *ui.Context, key string, fn func()) {
	if ui.Button(c, a.T(key)).FontSize(11).Height(24).Padding(0, 8).Clicked() {
		fn()
	}
}

func (t *editTab) zoomActual() { t.imgZoom = 1 }

func (a *App) zoomLabel(t *editTab) string {
	return a.T(kEditorZoom, int(t.imgZoom*100+0.5))
}

func (a *App) imageStage(c *ui.Context, t *editTab) {
	if t.imgZoom == 0 {
		ui.Box(c).Grow(1).MinHeight(0).MinWidth(0).Background(a.tk.Surface2).Padding(12).Children(func() {
			ui.Image(c, t.image).Label(t.base).Fit(ui.Contain).Fill()
		})
		return
	}
	ui.ScrollBoth(c).Grow(1).MinHeight(0).MinWidth(0).Background(a.tk.Surface2).Padding(12).Children(func() {
		w, h := float32(t.imgW)*t.imgZoom, float32(t.imgH)*t.imgZoom
		ui.Image(c, t.image).Label(t.base).Size(w, h)
	})
}

func (a *App) binaryPreview(c *ui.Context, t *editTab) {
	ui.Column(c).Grow(1).MinHeight(0).MinWidth(0).Children(func() {
		ui.Box(c).Grow(1).Center().Padding(24).Children(func() {
			ui.Column(c).Key("binary-panel").Gap(8).MaxWidth(440).Children(func() {
				ui.Text(c, a.T(kEditorBinary)).Bold().FontSize(16)
				ui.Text(c, a.T(kFilesBinary)).FontSize(13).TextColor(a.tk.Text2)
				a.statusText(c, a.T(kEditorSize, a.humanBytes(float64(t.size))))
				a.statusText(c, a.T(kEditorType, t.mime))
			})
		})
		a.viewerStatus(c, t, "")
	})
}

func (a *App) viewerStatus(c *ui.Context, t *editTab, extra string) {
	ui.Row(c).Height(statusH).Padding(0, 10).Gap(12).Shrink(0).AlignItems(ui.Center).Background(a.tk.Surface2).Children(func() {
		if extra != "" {
			a.statusText(c, extra)
		}
		a.statusText(c, a.T(kEditorSize, a.humanBytes(float64(t.size))))
		a.statusText(c, a.T(kEditorType, t.mime))
		ui.Spacer(c)
		a.statusText(c, a.T(kEditorViewOnly))
	})
}
