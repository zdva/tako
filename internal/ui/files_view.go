package ui

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/zdva/tako/internal/model"
	"github.com/zdva/tako/internal/transfer"
)

// filesDialogs are the file manager's confirmations. They stay modal; the
// panel itself does not.
func (a *App) filesDialogs(c *ui.Context) {
	a.filesAskView(c)
	a.filesPromptView(c)
	a.filesConflictView(c)
}

// filesPanel is the docked file manager. Its height is the stage's, so the
// directory list and the editor stay tall however few files the folder has.
func (a *App) filesPanel(c *ui.Context) {
	f := &a.files
	card := ui.Column(c).Key("files").Grow(1).MinWidth(0).MinHeight(0).Background(a.tk.Surface).Radius(16).
		Border(1, a.tk.Border).Clip().Focusable().FocusRing(false).Role(ui.RoleGroup).Label(a.T(kFilesMenu))
	a.tk.ShadowSm(card)
	card.Children(func() {
		a.filesHeader(c)
		ui.Divider(c)
		a.filesToolbar(c)
		if f.notice != "" {
			ui.Text(c, f.notice).Padding(8, 12, 0).FontSize(12).TextColor(a.tk.Red)
		}
		g := a.panelListMetrics(c)
		if g.listBeside {
			ui.Row(c).Grow(1).MinHeight(0).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
				a.filesList(c, g)
				a.listSplitter(c, g)
				a.filesEditor(c)
			})
		} else {
			ui.Column(c).Grow(1).MinHeight(0).MinWidth(0).Children(func() {
				a.filesList(c, g)
				a.listSplitter(c, g)
				a.filesEditor(c)
			})
		}
		ui.Divider(c)
		a.filesBar(c)
	})
	a.files.keyboard = card.FocusWithin()
}

func (a *App) filesHeader(c *ui.Context) {
	ui.Row(c).Height(blockHead).Padding(0, 8).Gap(8).Shrink(0).AlignItems(ui.Center).Background(a.tk.Surface2).Children(func() {
		ui.Icon(c, iconFolder).FontSize(16).TextColor(a.tk.Blue)
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, a.T(kFilesMenu)).Bold().FontSize(13).SingleLine()
			a.caption(c, a.filesWhere()).Ellipsis("…").SingleLine()
		})
		if len(a.d.Model.Blocks()) > 0 {
			ic, label := iconMaximize, a.T(kFilesMaximize)
			if a.files.maximized {
				ic, label = iconRestore, a.T(kFilesRestore)
			}
			if a.iconButton(c, ic, label, 28).Clicked() {
				a.files.maximized = !a.files.maximized
			}
		}
		if a.iconButton(c, iconClose, a.T(kPalClose), 28).Clicked() {
			a.requestCloseFiles()
		}
	})
}

func (a *App) filesWhere() string {
	f := &a.files
	name := a.T(kXferLocal)
	if !f.local {
		name = a.hostName(f.host)
	}
	if f.dir == "" {
		return name
	}
	return name + "  " + f.dir
}

func (a *App) filesToolbar(c *ui.Context) {
	_, has := a.selectedEntry()
	ui.Row(c).Height(filesToolH).Padding(0, 8).Gap(6).Shrink(0).AlignItems(ui.Center).Children(func() {
		if a.iconButton(c, iconUp, a.T(kXferUp), 28).Clicked() {
			a.filesUp()
		}
		// The path scrolls. The actions stay on the row, so a narrow panel
		// does not push Upload or Delete out of reach.
		ui.ScrollHorizontal(c).Grow(1).MinWidth(0).Gap(2).AlignItems(ui.Center).Children(func() {
			a.breadcrumbs(c)
		})
		a.filesTool(c, kFilesMkdir, true, a.filesMkdir)
		a.filesTool(c, kFilesRename, has, a.filesRename)
		a.filesTool(c, kFilesDelete, has, a.filesDelete)
		a.filesTool(c, kFilesUpload, true, a.filesUpload)
		a.filesTool(c, kFilesDownload, has, a.filesDownload)
	})
}

func (a *App) filesTool(c *ui.Context, key string, on bool, fn func()) {
	b := ui.Button(c, a.T(key)).FontSize(12).Height(28).Padding(0, 10).Disabled(!on)
	if b.Clicked() {
		fn()
	}
}

func (a *App) breadcrumbs(c *ui.Context) {
	f := &a.files
	if f.dir == "" {
		a.caption(c, "…")
		return
	}
	root, parts := splitDir(f.remote(), f.dir)
	a.crumb(c, rootLabel(f.remote(), root), root)
	acc := root
	for _, part := range parts {
		a.caption(c, crumbSep(f.remote()))
		acc = crumbJoin(f.remote(), acc, part)
		a.crumb(c, part, acc)
	}
}

func (a *App) crumb(c *ui.Context, label, dir string) {
	b := ui.Button(c, label).FontSize(12).Height(26).Padding(0, 6)
	if dir == a.files.dir {
		b.Bold()
	}
	if b.Clicked() && dir != a.files.dir {
		a.filesEnter(dir)
	}
}

func rootLabel(remote bool, root string) string {
	if remote {
		return "/"
	}
	if root == "" || root == string(filepath.Separator) {
		return "/"
	}
	return root
}

func crumbSep(remote bool) string {
	if remote {
		return "/"
	}
	return string(filepath.Separator)
}

func crumbJoin(remote bool, dir, name string) string {
	if remote {
		if dir == "/" {
			return "/" + name
		}
		return path.Join(dir, name)
	}
	return filepath.Join(dir, name)
}

// splitDir splits dir into a root and the names under it.
func splitDir(remote bool, dir string) (root string, parts []string) {
	if remote {
		clean := path.Clean(dir)
		if clean == "." || clean == "/" {
			return "/", nil
		}
		return "/", strings.Split(strings.Trim(clean, "/"), "/")
	}
	clean := filepath.Clean(dir)
	vol := filepath.VolumeName(clean)
	rest := strings.TrimPrefix(clean, vol)
	rest = strings.Trim(rest, string(filepath.Separator))
	root = vol + string(filepath.Separator)
	if vol == "" {
		root = string(filepath.Separator)
	}
	if rest == "" {
		return root, nil
	}
	return root, strings.Split(rest, string(filepath.Separator))
}

func (a *App) filesList(c *ui.Context, g filesMetrics) {
	f := &a.files
	col := ui.Column(c).MinWidth(0).MinHeight(0).Background(a.tk.Surface2).Role(ui.RoleGroup).Label(a.T(kFilesList))
	if g.listBeside {
		col.Width(g.list).Shrink(0)
	} else {
		col.Height(g.list).Shrink(0)
	}
	col.Children(func() {
		ui.Row(c).Height(26).Padding(0, 10).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			a.caption(c, a.T(kXferName)).Grow(1)
			a.caption(c, a.T(kXferSize)).Width(64)
			a.caption(c, a.T(kXferModified)).Width(96)
		})
		ui.Divider(c)
		ui.Scroll(c).Key("files-list").Grow(1).MinHeight(0).Children(func() {
			switch {
			case f.loading:
				ui.Text(c, a.T(kXferLoading)).Padding(12).TextColor(a.tk.Text3).FontSize(12)
			case f.err != "":
				ui.Text(c, a.T(kXferListErr, f.err)).Padding(12).TextColor(a.tk.Red).FontSize(12)
			default:
				a.filesRows(c)
			}
		})
	})
}

func (a *App) filesRows(c *ui.Context) {
	f := &a.files
	if f.dir != "" && parentDir(f.remote(), f.dir) != f.dir {
		a.filesRow(c, transfer.Entry{Name: "..", Dir: true}, true)
	}
	for _, e := range f.entries {
		a.filesRow(c, e, false)
	}
	if len(f.entries) == 0 {
		ui.Text(c, a.T(kXferEmpty)).Padding(12).TextColor(a.tk.Text3).FontSize(12)
	}
}

func (a *App) filesRow(c *ui.Context, e transfer.Entry, parent bool) {
	f := &a.files
	row := ui.Row(c).Key("file:"+e.Name).Height(28).Padding(0, 10).Gap(8).AlignItems(ui.Center).Shrink(0).
		Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(e.Name)
	if !parent && e.Name == f.selected {
		row.Background(a.tk.AccentSoft)
	}
	row.Children(func() {
		ic, col := iconFile, a.tk.Text3
		if e.Dir {
			ic, col = iconFolder, a.tk.Blue
		}
		ui.Icon(c, ic).FontSize(14).TextColor(col)
		ui.Text(c, e.Name).FontSize(12.5).Grow(1).MinWidth(0).Ellipsis("…").SingleLine()
		if !parent && !e.Dir {
			a.caption(c, a.humanBytes(float64(e.Size))).Width(64)
		} else if !parent {
			ui.Box(c).Width(64)
		}
		if !parent {
			a.caption(c, a.when(e.ModTime)).Width(96)
		}
	})
	if !parent && row.Clicked() {
		f.selected = e.Name
	}
	if row.DoubleClicked() {
		if parent {
			a.filesUp()
			return
		}
		if e.Dir {
			a.filesEnter(f.join(e.Name))
			return
		}
		a.openEditorFile(f.join(e.Name))
	}
}

func (a *App) filesEditor(c *ui.Context) {
	ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Role(ui.RoleGroup).Label(a.T(kFilesEditor)).Children(func() {
		a.editorTabs(c)
		ui.Divider(c)
		a.editorPane(c)
	})
}

func (a *App) editorTabs(c *ui.Context) {
	f := &a.files
	ui.ScrollHorizontal(c).Height(36).Padding(4, 8).Gap(4).Shrink(0).AlignItems(ui.Center).Background(a.tk.Surface2).Children(func() {
		if len(f.tabs) == 0 {
			a.caption(c, a.T(kFilesHint))
			return
		}
		for i, t := range f.tabs {
			a.editorTab(c, i, t)
		}
	})
}

func (a *App) editorTab(c *ui.Context, i int, t *editTab) {
	active := i == a.files.active
	chip := ui.Row(c).Key("edit:"+t.path).Height(26).Padding(0, 4, 0, 8).Gap(4).Radius(8).AlignItems(ui.Center).Shrink(0).
		Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(a.T(kFilesEditTab, t.base))
	if active {
		chip.Background(a.tk.Surface).Border(1, a.tk.BorderStrong)
	}
	closed := false
	chip.Children(func() {
		if t.ed.Buffer != nil && t.ed.Buffer.Modified() {
			ui.Box(c).Size(6, 6).Radius(3).Background(a.tk.Amber)
		}
		ui.Text(c, t.base).FontSize(12).SingleLine().MaxWidth(160).Ellipsis("…")
		if a.iconButton(c, iconClose, a.T(kFilesCloseTab, t.base), 16).Clicked() {
			closed = true
			a.requestCloseEditor(i)
		}
	})
	if !closed && chip.Clicked() {
		a.files.active = i
		t.wantFocus = true
	}
}

func (a *App) filesBar(c *ui.Context) {
	n := 0
	if a.d.Transfers != nil {
		n = a.d.Transfers.ActiveCount()
	}
	ui.Row(c).Height(filesBarH).Padding(0, 12).Gap(12).Shrink(0).AlignItems(ui.Center).Background(a.tk.Surface2).Children(func() {
		ui.Text(c, a.T(kFilesQueue, n)).FontSize(12).TextColor(a.tk.Text2)
		ui.Spacer(c)
		if ui.Button(c, a.T(kFilesOpenQueue)).FontSize(12).Height(28).Padding(0, 10).Clicked() {
			host := model.ID("")
			if !a.files.local {
				host = a.files.host
			}
			a.openTransfer(host)
		}
	})
}

func (a *App) filesAskView(c *ui.Context) {
	ask := a.files.ask
	if ask.kind == 0 {
		return
	}
	open := true
	a.dialog(c, &open, func() {
		box := ui.Column(c).Key("files-ask").Width(420).Padding(20).Gap(12).Background(a.tk.Surface).Radius(22).
			Border(1, a.tk.BorderStrong)
		a.tk.ShadowLg(box)
		box.Children(func() {
			ui.Text(c, a.askTitle(ask)).Bold().FontSize(18)
			ui.Text(c, a.askBody(ask)).FontSize(13).TextColor(a.tk.Text2)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T(kCancel)).Clicked() {
					a.files.ask = filesAsk{}
				}
				label := a.T(kFilesDiscard)
				if ask.kind == askDelete {
					label = a.T(kFilesDelete)
				}
				if ui.PrimaryButton(c.Key("files-ask-go"), label).Clicked() {
					a.acceptAsk()
				}
			})
		})
	})
	if !open {
		a.files.ask = filesAsk{}
	}
}

func (a *App) askTitle(ask filesAsk) string {
	if ask.kind == askDelete {
		return a.T(kFilesDelete)
	}
	return a.T(kFilesUnsaved)
}

func (a *App) askBody(ask filesAsk) string {
	if ask.kind == askDelete {
		if a.deletingDirty(ask.name) {
			return a.T(kFilesDeleteUnsaved, ask.name)
		}
		return a.T(kFilesDeleteBody, ask.name)
	}
	return a.T(kFilesUnsavedBody)
}

func (a *App) deletingDirty(name string) bool {
	full := a.files.join(name)
	for _, t := range a.files.tabs {
		if t.path == full && t.ed.Buffer != nil && t.ed.Buffer.Modified() {
			return true
		}
	}
	return false
}

func (a *App) filesPromptView(c *ui.Context) {
	p := &a.files.prompt
	if p.kind == 0 {
		return
	}
	open := true
	title, label := a.T(kFilesMkdir), a.T(kFilesMkdirName)
	if p.kind == promptRename {
		title, label = a.T(kFilesRename), a.T(kFilesNewName)
	}
	a.dialog(c, &open, func() {
		box := ui.Column(c).Key("files-prompt").Width(380).Padding(20).Gap(12).Background(a.tk.Surface).Radius(22).
			Border(1, a.tk.BorderStrong)
		a.tk.ShadowLg(box)
		box.Children(func() {
			ui.Text(c, title).Bold().FontSize(18)
			in := ui.TextInput(c, &p.text).Label(label).Placeholder(label).AutoFocus()
			if in.Submitted() {
				a.submitPrompt()
				return
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T(kCancel)).Clicked() {
					a.files.prompt = filesPrompt{}
				}
				if ui.PrimaryButton(c.Key("files-prompt-go"), a.T(kDone)).Clicked() {
					a.submitPrompt()
				}
			})
		})
	})
	if !open {
		a.files.prompt = filesPrompt{}
	}
}

func (a *App) filesConflictView(c *ui.Context) {
	conf := a.files.conflict
	if conf == nil {
		return
	}
	open := true
	name := a.files.base(conf.path)
	a.dialog(c, &open, func() {
		box := ui.Column(c).Key("files-conflict").Width(440).Padding(20).Gap(12).Background(a.tk.Surface).Radius(22).
			Border(1, a.tk.BorderStrong)
		a.tk.ShadowLg(box)
		box.Children(func() {
			ui.Text(c, a.T(kFilesConflict, name)).Bold().FontSize(16)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T(kCancel)).Clicked() {
					a.files.conflict = nil
				}
				if ui.Button(c, a.T(kFilesReload)).Clicked() {
					a.reloadEditor()
				}
				if ui.PrimaryButton(c.Key("files-overwrite"), a.T(kXferOverwrite)).Clicked() {
					a.overwriteEditor()
				}
			})
		})
	})
	if !open {
		a.files.conflict = nil
	}
}
