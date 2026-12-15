package ui

import (
	"github.com/egoist/mygo/ui"

	"github.com/zdva/tako/internal/layout"
	"github.com/zdva/tako/internal/model"
)

// Geometry the tests need to aim the pointer.
const (
	SidebarWidth  = sidebarW
	ToolbarHeight = toolbarH
	AreaPad       = areaPad
	MinimapWidth  = mmWidth
	MinimapPad    = mmPad
)

// MinimapSquares returns the squares of the minimap, relative to its squares
// area, in the order of the layout.
func (a *App) MinimapSquares() []layout.Rect { return a.mmRects() }

// MinimapSquareNames returns the block names of MinimapSquares.
func (a *App) MinimapSquareNames() []string {
	var out []string
	for _, s := range a.mm.squares {
		out = append(out, s.b.Name)
	}
	return out
}

// Dividers returns the dividers of the current layout, relative to the main
// area's blocks.
func (a *App) Dividers() []layout.Divider { return a.d.Model.Placement().Dividers }

// GuideShown reports whether the snap guide line is up.
func (a *App) GuideShown() bool { return a.div.active && a.div.guide.Valid }

// Shortcuts returns the shortcut table for the tests.
func Shortcuts() []ShortcutInfo {
	out := make([]ShortcutInfo, 0, len(shortcutTable))
	for _, s := range shortcutTable {
		out = append(out, ShortcutInfo{Group: s.group, Mac: s.macLabel(), Label: s.label(), Act: int(s.act)})
	}
	return out
}

// ShortcutInfo describes one shortcut.
type ShortcutInfo struct {
	Group, Mac, Label string
	Act               int
}

// SetGOOS switches the convention the shortcuts are written in and returns
// the function that restores it.
func SetGOOS(os string) func() {
	saved := goos
	goos = os
	return func() { goos = saved }
}

// ShortcutHint returns the label of the shortcut of a named action.
func ShortcutHint(name string) string {
	acts := map[string]actID{"minimap": actMinimap, "transfer": actTransfer, "palette": actPalette}
	return hint(acts[name])
}

// ShortcutBinding is the key combination an action uses on this operating system.
type ShortcutBinding struct {
	Mods ui.Modifiers
	Key  ui.Key
}

// ShortcutBindingOf returns the keys of a named action on this operating
// system. Tests press these instead of a fixed Ctrl+Shift chord: on macOS
// the same action is ⌘, and a few keys differ (sync-all is S, not A).
func ShortcutBindingOf(name string) (ShortcutBinding, bool) {
	act, arg, ok := namedAction(name)
	if !ok {
		return ShortcutBinding{}, false
	}
	for _, s := range shortcutTable {
		if s.act == act && s.arg == arg {
			k, _ := s.keyOf()
			return ShortcutBinding{Mods: s.mods(), Key: k}, true
		}
	}
	return ShortcutBinding{}, false
}

func namedAction(name string) (actID, int, bool) {
	switch name {
	case "palette":
		return actPalette, 0, true
	case "add-host":
		return actAddHost, 0, true
	case "new-tab":
		return actNewTab, 0, true
	case "close-tab":
		return actCloseTab, 0, true
	case "close-block":
		return actCloseBlock, 0, true
	case "settings":
		return actSettings, 0, true
	case "zoom":
		return actZoom, 0, true
	case "sync-block":
		return actSyncBlock, 0, true
	case "sync-all":
		return actSyncAll, 0, true
	case "minimap":
		return actMinimap, 0, true
	case "monitor":
		return actMonitor, 0, true
	case "files":
		return actFiles, 0, true
	case "find":
		return actFind, 0, true
	case "focus-left":
		return actFocus, dirLeft, true
	case "focus-right":
		return actFocus, dirRight, true
	case "focus-up":
		return actFocus, dirUp, true
	case "focus-down":
		return actFocus, dirDown, true
	default:
		return 0, 0, false
	}
}

// HoldModifiers makes pointer events count as made with mods held.
func (a *App) HoldModifiers(mods ui.Modifiers) { a.heldMods = mods }

// OpenTransfer opens the transfer sheet with host as the source.
func (a *App) OpenTransfer(host model.ID) { a.openTransfer(host) }

// MonitorOpen is the host whose monitor page is open, or "".
func (a *App) MonitorOpen() model.ID { return a.mon.host }

// Level names the threshold color of a percentage: green, amber or red.
func (a *App) Level(p float64) string {
	switch a.level(p) {
	case a.tk.Red:
		return "red"
	case a.tk.Amber:
		return "amber"
	}
	return "green"
}

// PaneFolders are the folders the transfer sheet's source and target show.
func (a *App) PaneFolders() (src, dst string) { return a.xfer.src.path, a.xfer.dst.path }

// OpenSettings opens the settings window on a page ("" for the first).
func (a *App) OpenSettings(page string) {
	a.settings.open, a.settings.page = true, page
}

// MinBlockWidth is the narrowest a block may get without the compact
// setting.
const MinBlockWidth = 240
