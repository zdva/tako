package ui

import (
	"github.com/egoist/mygo/ui"

	"github.com/zdva/tako/internal/settings"
)

// The file manager is a docked panel, not a dialog: it shares the stage
// with the terminal blocks. Beside is the usual place (the panel on the
// right). A window too narrow to keep both usable stacks the panel under
// the terminals. The directory list and the editor then split the panel.
// Shares are fractions of the room, so a resize of the window keeps the
// proportion. Zero means the default, which is what a new session uses
// until the user drags a divider.

const (
	filesGrip = 8

	// filesMinCardW leaves a readable directory list and editor side by side.
	filesMinCardW = 480
	// filesMinCardH is the shortest stacked panel that still shows the list
	// and a few lines of the editor.
	filesMinCardH = 240

	// The directory row keeps a name, a size and a modified time. Narrower
	// than this and the time is clipped.
	filesMinList   = 220
	filesMinEditor = 220

	// Half-ish of the stage, so a 1280-wide window keeps a usable terminal
	// beside a full-height editor. The directory list stays near
	// filesDefaultListW until the user drags it, including when the panel
	// is maximized, so the extra width goes to the editor. The editor's
	// find bar drops its match count below about 520 DIPs.
	filesDefaultPanel = 0.56
	filesDefaultListW = 280

	// Chrome inside the file card, used when the list sits above the editor
	// and the split is a height. Header, the path row, the action row and
	// the queue bar are fixed; the two dividers between them are 1 DIP each.
	filesNavH   = 32
	filesActH   = 36
	filesBarH   = 36
	filesChrome = blockHead + 1 + filesNavH + filesActH + 1 + filesBarH

	dragFilesPanel = "panel"
	dragFilesList  = "list"
)

// filesMetrics is one frame's dock geometry, in DIPs.
type filesMetrics struct {
	beside bool
	// outer is the panel column's size along the dock axis (width when
	// beside, height when below), including its margin.
	outer             float32
	span              float32
	minOuter, minTerm float32

	listBeside         bool
	list               float32
	listRoom           float32
	minList, minEditor float32
}

// stageSize is the room under the toolbar and between the sidebar and the
// window edge, where the blocks and the file panel share space.
func (a *App) stageSize(c *ui.Context) (w, h float32) {
	w, h = c.Size()
	if !a.sidebarCollapsed {
		w -= sidebarW + 1
	}
	h -= toolbarH + statusH
	return max(w, 1), max(h, 1)
}

// filesDocked reports that the file panel is sharing the stage with at
// least one terminal block. A maximized panel, or a panel with no block,
// fills the stage instead.
func (a *App) filesDocked() bool {
	return a.files.open && !a.files.maximized && a.mon.host == "" && len(a.d.Model.Blocks()) > 0
}

// filesMetrics computes the dock from the stage size and the remembered
// shares. It does not change state, so the viewport and the panel agree.
func (a *App) filesMetrics(stageW, stageH float32) filesMetrics {
	floor := minBlock
	if a.d.Settings != nil && a.d.Settings.Values().CompactBlocks {
		floor = minBlockCompact
	}
	minOuterW := float32(filesMinCardW + areaPad)
	minOuterH := float32(filesMinCardH + areaPad)
	minTermW := floor.W + areaPad
	minTermH := floor.H + areaPad
	beside := filesBeside(stageW, stageH, minOuterW+filesGrip+minTermW, minOuterH+filesGrip+minTermH)

	g := filesMetrics{beside: beside}
	if beside {
		g.span, g.minOuter, g.minTerm = stageW, minOuterW, minTermW
	} else {
		g.span, g.minOuter, g.minTerm = stageH, minOuterH, minTermH
	}
	room := g.span - filesGrip
	g.outer = clampSpan(room, a.panelFraction()*room, g.minOuter, g.minTerm)

	cardW, cardH := filesCardSize(beside, g.outer, stageW, stageH)
	inner := a.listMetrics(cardW, cardH)
	g.listBeside, g.list, g.listRoom = inner.listBeside, inner.list, inner.listRoom
	g.minList, g.minEditor = inner.minList, inner.minEditor
	return g
}

// panelListMetrics is the directory/editor split for the card on screen.
// A docked panel uses the column the divider left it. A maximized panel,
// or one with no terminal, fills the stage.
func (a *App) panelListMetrics(c *ui.Context) filesMetrics {
	stageW, stageH := a.stageSize(c)
	if a.filesDocked() {
		return a.filesMetrics(stageW, stageH)
	}
	return a.listMetrics(max(stageW-2*areaPad, 1), max(stageH-2*areaPad, 1))
}

// listMetrics splits a card of the given size between the directory list
// and the editor.
func (a *App) listMetrics(cardW, cardH float32) filesMetrics {
	g := filesMetrics{listBeside: cardW >= filesMinList+filesMinEditor+filesGrip}
	axis := cardW
	g.minList, g.minEditor = filesMinList, filesMinEditor
	if !g.listBeside {
		axis = max(cardH-filesChrome, 1)
		g.minList, g.minEditor = 96, 120
	}
	g.listRoom = max(axis-filesGrip, 1)
	g.list = clampSpan(g.listRoom, a.listWant(g.listRoom), g.minList, g.minEditor)
	return g
}

func (a *App) panelFraction() float32 {
	if v := a.files.panelShare; v > 0 && v <= 1 {
		return v
	}
	return filesDefaultPanel
}

// listWant is the directory list's width (or height, when stacked) before
// the minimums clamp it. A share the user dragged wins; otherwise the list
// keeps a stable size and the editor takes the rest.
func (a *App) listWant(room float32) float32 {
	if v := a.files.listShare; v > 0 && v <= 1 {
		return v * room
	}
	return filesDefaultListW
}

// filesBeside is true when the panel sits to the right of the terminals.
// It prefers beside whenever the width can hold both minimums, otherwise
// below, and the longer axis when neither minimum fits.
func filesBeside(stageW, stageH, needW, needH float32) bool {
	switch {
	case stageW >= needW:
		return true
	case stageH >= needH:
		return false
	default:
		return stageW >= stageH
	}
}

// filesCardSize is the file card inside the panel column's margin.
func filesCardSize(beside bool, outer, stageW, stageH float32) (w, h float32) {
	if beside {
		return max(outer-areaPad, 1), max(stageH-2*areaPad, 1)
	}
	return max(stageW-2*areaPad, 1), max(outer-areaPad, 1)
}

// clampSpan returns want's size along a span of room, keeping minA for the
// first part and minB for the rest. When the room cannot hold both, it
// splits the room in the same ratio as the minimums.
func clampSpan(room, want, minA, minB float32) float32 {
	if room <= 1 {
		return max(room, 1)
	}
	if minA+minB <= room {
		return min(max(want, minA), room-minB)
	}
	return max(room*minA/(minA+minB), 1)
}

// saneShare keeps a share read from settings, and treats anything else as
// "use the default".
func saneShare(v float32) float32 {
	if v != v || v <= 0 || v > 1 { // NaN, or outside (0, 1]
		return 0
	}
	return v
}

// stage draws the blocks, and the file panel when it is open.
func (a *App) stage(c *ui.Context) {
	if a.mon.host != "" {
		a.files.keyboard = false
		a.main(c)
		a.monitorPage(c)
		return
	}
	if !a.files.open {
		a.files.keyboard = false
		a.main(c)
		return
	}
	if !a.filesDocked() {
		ui.Box(c).Grow(1).MinHeight(0).Padding(areaPad).Children(func() {
			a.filesPanel(c)
		})
		return
	}
	a.filesDock(c, a.filesMetrics(a.stageSize(c)))
}

// filesDock lays the terminal and the file panel on either side of a
// divider, or one above the other.
func (a *App) filesDock(c *ui.Context, g filesMetrics) {
	if g.beside {
		ui.Row(c).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Children(func() { a.main(c) })
			a.filesSplitter(c, g, true)
			ui.Column(c).Width(g.outer).Shrink(0).MinWidth(0).MinHeight(0).Padding(areaPad, areaPad, areaPad, 0).Children(func() {
				a.filesPanel(c)
			})
		})
		return
	}
	ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Children(func() { a.main(c) })
		a.filesSplitter(c, g, false)
		ui.Column(c).Height(g.outer).Shrink(0).MinWidth(0).MinHeight(0).Padding(0, areaPad, areaPad, areaPad).Children(func() {
			a.filesPanel(c)
		})
	})
}

// filesSplitter is the divider between the terminals and the file panel.
// alongWidth is a vertical bar that changes the width. The panel is the
// second pane, so moving the pointer toward the end shrinks it.
func (a *App) filesSplitter(c *ui.Context, g filesMetrics, alongWidth bool) {
	a.splitter(c, alongWidth, a.T(kFilesResize), func(delta float32) {
		room := g.span - filesGrip
		a.files.panelShare = shareOf(g.outer-delta, room, g.minOuter, g.minTerm)
	}, func() {
		a.files.panelShare = 0
		a.saveFilesLayout()
	}, dragFilesPanel)
}

// listSplitter is the divider between the directory list and the editor.
// The list is the first pane, so moving the pointer toward the end grows it.
func (a *App) listSplitter(c *ui.Context, g filesMetrics) {
	a.splitter(c, g.listBeside, a.T(kFilesResizeList), func(delta float32) {
		a.files.listShare = shareOf(g.list+delta, g.listRoom, g.minList, g.minEditor)
	}, func() {
		a.files.listShare = 0
		a.saveFilesLayout()
	}, dragFilesList)
}

// shareOf clamps px into the span and returns it as a fraction of room.
func shareOf(px, room, minA, minB float32) float32 {
	if room <= 1 {
		return 0
	}
	return clampSpan(room, px, minA, minB) / room
}

// splitter is a drag handle. onDrag receives how far the pointer moved
// along the handle's axis since the last frame. A double click runs onReset.
// which names the drag so the blocks follow the pointer at once, and so
// releasing the pointer remembers the size.
func (a *App) splitter(c *ui.Context, alongWidth bool, label string, onDrag func(delta float32), onReset func(), which string) {
	el := ui.Box(c).Shrink(0).Focusable().FocusRing(false).Role(ui.RoleSplitter).Label(label)
	if alongWidth {
		el.Width(filesGrip).Cursor(ui.CursorResizeEW)
	} else {
		el.Height(filesGrip).Cursor(ui.CursorResizeNS)
	}
	dx, dy, held := el.Dragged()
	if held {
		a.files.drag = which
		delta := dy
		if alongWidth {
			delta = dx
		}
		if delta != 0 {
			onDrag(delta)
		}
	} else if a.files.drag == which {
		a.files.drag = ""
		a.saveFilesLayout()
	}
	if el.DoubleClicked() {
		a.files.drag = ""
		onReset()
	}
	hot := held || el.Hovered()
	el.Draw(func(p *ui.Painter, box ui.Rect) {
		a.paintSplitter(p, box, alongWidth, hot)
	})
}

// paintSplitter draws the hairline between two panes, and a short accent
// bar while the pointer is on it or dragging it.
func (a *App) paintSplitter(p *ui.Painter, box ui.Rect, alongWidth, hot bool) {
	if alongWidth {
		p.Fill(ui.Rect{X: box.X + (box.W-1)/2, Y: box.Y, W: 1, H: box.H}, a.tk.Border, 0)
		if hot {
			p.Fill(ui.Rect{X: box.X + (box.W-3)/2, Y: box.Y + box.H/2 - 24, W: 3, H: 48}, a.tk.Accent, 1.5)
		}
		return
	}
	p.Fill(ui.Rect{X: box.X, Y: box.Y + (box.H-1)/2, W: box.W, H: 1}, a.tk.Border, 0)
	if hot {
		p.Fill(ui.Rect{X: box.X + box.W/2 - 24, Y: box.Y + (box.H-3)/2, W: 48, H: 3}, a.tk.Accent, 1.5)
	}
}

// saveFilesLayout writes the current split when it differs from what is
// already on disk.
func (a *App) saveFilesLayout() {
	if a.d.Settings == nil {
		return
	}
	panel, list := a.files.panelShare, a.files.listShare
	cur := a.d.Settings.Values().Files
	if cur.Panel == panel && cur.List == list {
		return
	}
	a.setPref(func(v *settings.Values) {
		v.Files.Panel = panel
		v.Files.List = list
	})
}
