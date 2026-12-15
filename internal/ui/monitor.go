package ui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/zdva/tako/internal/model"
	"github.com/zdva/tako/internal/monitor"
	"github.com/zdva/tako/internal/workspace"
)

// monitorRanges are the time windows of the monitor page's charts.
var monitorRanges = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

// monitorUI is the state of monitoring in the window.
type monitorUI struct {
	// host is the machine whose page is open; empty shows the blocks.
	host model.ID
	// rng indexes monitorRanges.
	rng int
	// blocks records which block's session feeds each watched host.
	blocks map[model.ID]*workspace.Block
	// paused and interval mirror what the hub was last told.
	paused   bool
	interval int
}

// syncMonitors makes the hub watch exactly the machines that have a block:
// an SSH host over one of its blocks' sessions, and this computer when a
// local terminal is open. Several blocks of one machine share one series.
// It runs every frame and only does map lookups when nothing changed.
func (a *App) syncMonitors() {
	hub := a.d.Monitor
	if hub == nil {
		return
	}
	m := &a.mon
	prefs := a.d.Settings.Values().Monitor
	if prefs.Off != m.paused {
		m.paused = prefs.Off
		hub.SetPaused(prefs.Off)
	}
	if iv := prefs.Interval(); iv != m.interval {
		m.interval = iv
		hub.SetInterval(time.Duration(iv) * time.Second)
	}
	if m.blocks == nil {
		m.blocks = map[model.ID]*workspace.Block{}
	}
	alive := map[model.ID]bool{}
	for _, b := range a.d.Model.Blocks() {
		id := machineID(b)
		if id == "" {
			continue
		}
		alive[id] = true
		if cur := m.blocks[id]; cur != nil && a.d.Model.IndexOf(cur) >= 0 && hub.Watching(id) {
			continue
		}
		target, ok := a.monitorTarget(b)
		if !ok {
			continue
		}
		m.blocks[id] = b
		hub.Watch(target)
	}
	for id := range m.blocks {
		if !alive[id] {
			hub.Forget(id)
			delete(m.blocks, id)
			if m.host == id {
				a.closeMonitor()
			}
		}
	}
}

// machineID is the hub key for a block: the SSH host, or this computer.
func machineID(b *workspace.Block) model.ID {
	if b == nil {
		return ""
	}
	switch b.Kind {
	case workspace.KindLocal:
		return monitor.LocalID
	case workspace.KindSSH:
		return b.HostID
	default:
		return ""
	}
}

// monitorTarget is how the hub measures b. An SSH block whose session is not
// up yet reports false; the caller keeps the host alive and tries next frame.
func (a *App) monitorTarget(b *workspace.Block) (monitor.Target, bool) {
	switch b.Kind {
	case workspace.KindSSH:
		sess := b.Session()
		if sess == nil {
			return monitor.Target{}, false
		}
		return monitor.Target{Host: b.HostID, OS: b.OS, Exec: sess.Exec, Ping: sess.Ping}, true
	case workspace.KindLocal:
		return monitor.Target{Host: monitor.LocalID, OS: monitor.LocalOS(), Exec: a.localExec()}, true
	default:
		return monitor.Target{}, false
	}
}

func (a *App) localExec() monitor.Exec {
	if a.d.LocalExec != nil {
		return a.d.LocalExec
	}
	return monitor.LocalExec
}

// openMonitor shows a host's monitor page.
func (a *App) openMonitor(id model.ID) {
	a.mon.host = id
	if a.d.Monitor != nil {
		a.d.Monitor.SetFocus(id)
	}
}

// closeMonitor returns to the blocks.
func (a *App) closeMonitor() {
	a.mon.host = ""
	if a.d.Monitor != nil {
		a.d.Monitor.SetFocus("")
	}
}

// level colors a percentage by the user's thresholds.
func (a *App) level(p float64) ui.Color {
	prefs := a.d.Settings.Values().Monitor
	switch {
	case p >= float64(prefs.Crit()):
		return a.tk.Red
	case p >= float64(prefs.Warn()):
		return a.tk.Amber
	}
	return a.tk.Green
}

// blockFooter is the block's 32px footer. The resource readings are the only
// control that opens the monitor page. The path is a separate control that
// opens the file manager at the shell's directory.
func (a *App) blockFooter(c *ui.Context, b *workspace.Block) {
	id := machineID(b)
	row := ui.Row(c).Key("foot").Height(blockFoot).Padding(0, 12).Gap(8).Background(a.tk.Surface2).Shrink(0)
	row.AlignItems(ui.Center).Role(ui.RoleGroup).Label(a.T(kFilesFooter, b.Name))
	var s *monitor.Series
	if a.d.Monitor != nil && id != "" {
		s = a.d.Monitor.Series(id)
	}
	var p monitor.Sample
	have := false
	failing := false
	if s != nil {
		p, have = s.Latest()
		failing, _ = s.Failing()
	}
	row.Children(func() {
		meters := ui.Row(c).Key("meters").Grow(1).MinWidth(0).Height(blockFoot).Gap(14).AlignItems(ui.Center)
		if id != "" {
			meters.Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(a.T(kMonOpen, b.Name))
		}
		meters.Children(func() {
			type meter struct {
				label string
				value float64
			}
			readings := []meter{{a.T(kMetricCPU), p.CPU}, {a.T(kMetricMem), p.MemPercent()}, {a.T(kMetricDisk), p.DiskMax()}}
			if len(p.GPUs) > 0 {
				readings = append(readings, meter{a.T(kMetricGPU), p.GPUUtil()})
			}
			if !have {
				readings = readings[:3]
			}
			for _, m := range readings {
				a.meter(c, m.label, m.value, have && !failing)
			}
			if have && p.Latency > 0 {
				a.caption(c, fmt.Sprintf("%d ms", max(int(p.Latency.Round(time.Millisecond)/time.Millisecond), 1))).NoWrap().Shrink(0)
			}
		})
		if id != "" && meters.Clicked() {
			a.openMonitor(id)
		}
		a.folderChip(c, b)
	})
}

// folderChip is the footer's path. An empty shell directory is shown as ~
// and opens the home directory.
func (a *App) folderChip(c *ui.Context, b *workspace.Block) {
	label := "~"
	if t := b.ActiveTab(); t != nil && t.Dir() != "" {
		label = t.Dir()
	}
	chip := ui.Row(c).Key("path").Height(blockFoot).Padding(0, 8).Gap(4).AlignItems(ui.Center).Shrink(1).MaxWidth(260).MinWidth(36)
	chip.Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(a.T(kFilesPath, label))
	chip.Children(func() {
		ui.Icon(c, iconFolder).FontSize(12).TextColor(a.tk.Text3)
		ui.Text(c, label).FontSize(11).TextColor(a.tk.Text2).SingleLine().Ellipsis("…").MinWidth(0)
	})
	if chip.Clicked() {
		a.openFilesForBlock(b)
	}
}

// meter is one labelled bar of the footer; without a reading it is a dash.
func (a *App) meter(c *ui.Context, label string, value float64, ok bool) {
	// The meters share the footer and their bars give way when it is narrow,
	// so the labels and values never wrap.
	ui.Row(c).Key("m-" + label).Gap(5).AlignItems(ui.Center).Grow(1).Shrink(1).MinWidth(0).MaxWidth(130).Children(func() {
		a.caption(c, label).NoWrap().Shrink(0)
		if !ok {
			ui.Text(c, "—").FontSize(11).Bold().TextColor(a.tk.Text3)
			return
		}
		ui.Box(c).Grow(1).MinWidth(10).MaxWidth(44).Height(4).Radius(2).Background(a.tk.Surface4).Clip().Children(func() {
			ui.Box(c).WidthPercent(max(float32(value), 6)).Height(4).Background(a.level(value))
		})
		ui.Text(c, fmt.Sprintf("%d%%", pct(value))).FontSize(11).Bold().TextColor(a.tk.Text).NoWrap().Shrink(0)
	})
}

// overlayOpen reports whether a dialog, the palette or a sheet is showing,
// which then owns Escape. The file panel is not one of them: it shares the
// window with the terminal, and Escape in the terminal still reaches the shell.
func (a *App) overlayOpen() bool {
	return a.palette.open || a.settings.open || a.sheet.open || a.xfer.open
}

// toggleMonitor opens the focused block's monitor, or closes the page.
// A local block shows this computer.
func (a *App) toggleMonitor(b *workspace.Block) {
	if a.mon.host != "" {
		a.closeMonitor()
		return
	}
	id := machineID(b)
	if id == "" {
		a.toast(a.T(kMonNoHost))
		return
	}
	a.openMonitor(id)
}
