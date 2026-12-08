package ui

import (
	"bytes"
	"context"
	"errors"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/zdva/tako/internal/files"
	"github.com/zdva/tako/internal/model"
	"github.com/zdva/tako/internal/transfer"
	"github.com/zdva/tako/internal/workspace"
)

// errDirNotEmpty is a delete of a folder that still has something in it.
// v1 does not delete recursively.
var errDirNotEmpty = errors.New("directory is not empty")

const (
	askClose = iota + 1
	askSwitch
	askDelete
	askTab
)

const (
	promptMkdir = iota + 1
	promptRename
)

// filesUI is the single file-manager sheet: one directory of one machine,
// and editor tabs that are not shell tabs.
type filesUI struct {
	open     bool
	local    bool
	host     model.ID
	dir      string
	entries  []transfer.Entry
	loading  bool
	err      string
	notice   string
	gen      int
	selected string

	tabs   []*editTab
	active int

	// ctx ends when the sheet closes or switches machine. Listings and
	// saves started from the sheet stop with it.
	ctx    context.Context //nolint:containedctx // the sheet's lifetime
	cancel context.CancelFunc

	prompt   filesPrompt
	ask      filesAsk
	conflict *filesConflict
	// pendingUpload is a file chosen with Upload before the sheet knew its
	// folder. The system dialog blocks the UI thread, so the first listing
	// may still be unapplied and dir is empty; queueing then would aim the
	// job at that empty path, and the completion hook would not re-read the
	// folder the sheet is about to show.
	pendingUpload string
}

// editKind is what a file tab shows.
type editKind uint8

const (
	editPending editKind = iota
	editText
	editImage
	editBinary
)

// editTab is one file open in the sheet. It is not a workspace tab.
type editTab struct {
	path, base, hash string
	kind             editKind
	size             int64
	readOnly         bool
	mime             string
	ed               editor.State
	wantFocus        bool

	// langPinned keeps a language the user chose. pinned is that language,
	// nil for plain text.
	langPinned bool
	pinned     *editor.Language
	indent     editor.IndentStyle
	tabSize    int
	wrap       bool

	image      ui.ImageSource
	imgW, imgH int
	imgZoom    float32 // 0 fits the picture to the pane
}

// filesPrompt asks for a folder or a new name.
type filesPrompt struct {
	kind int
	text string
	name string
}

// filesAsk confirms discarding unsaved text, or a delete.
type filesAsk struct {
	kind  int
	local bool
	host  model.ID
	dir   string
	name  string
	tab   int
}

// filesConflict is a save whose hash did not match.
type filesConflict struct {
	path string
	have string
}

func (f *filesUI) tab() *editTab {
	if f.active < 0 || f.active >= len(f.tabs) {
		return nil
	}
	return f.tabs[f.active]
}

func (f *filesUI) dirty() bool {
	for _, t := range f.tabs {
		if t.ed.Buffer != nil && t.ed.Buffer.Modified() {
			return true
		}
	}
	return false
}

func (f *filesUI) loc() transfer.Location {
	if f.local {
		return transfer.Location{}
	}
	return transfer.Location{Host: f.host}
}

func (f *filesUI) remote() bool { return !f.local }

func (f *filesUI) join(name string) string {
	if f.remote() {
		return path.Join(f.dir, name)
	}
	return filepath.Join(f.dir, name)
}

func (f *filesUI) base(p string) string {
	if f.remote() {
		return path.Base(p)
	}
	return filepath.Base(p)
}

// openFiles shows host's files. An empty dir is the home directory
// (FS.Home), never the host's start directory and never a shell's folder.
func (a *App) openFiles(host model.ID, dir string) {
	a.openFilesTarget(false, host, dir)
}

// openFilesLocal shows this computer. An empty dir is the home directory.
func (a *App) openFilesLocal(dir string) {
	a.openFilesTarget(true, "", dir)
}

// openFilesForBlock shows the focused shell's directory: OSC 7, else where
// the tab started, else the home directory when that is empty.
func (a *App) openFilesForBlock(b *workspace.Block) {
	if b == nil {
		a.toast(a.T(kFilesNoBlock))
		return
	}
	dir := ""
	if t := b.ActiveTab(); t != nil {
		dir = t.Dir()
	}
	if b.Kind == workspace.KindLocal {
		a.openFilesLocal(dir)
		return
	}
	a.openFiles(b.HostID, dir)
}

func (a *App) openFilesTarget(local bool, host model.ID, dir string) {
	if a.d.Files == nil {
		a.toast(a.T(kSoon))
		return
	}
	f := &a.files
	if f.open && (f.local != local || (!local && f.host != host)) && f.dirty() {
		f.ask = filesAsk{kind: askSwitch, local: local, host: host, dir: dir}
		return
	}
	a.bindFiles(local, host)
	f.dir = dir
	f.selected = ""
	f.pendingUpload = ""
	a.listFiles()
}

// bindFiles points the sheet at a machine, dropping editor tabs when the
// machine changes.
func (a *App) bindFiles(local bool, host model.ID) {
	f := &a.files
	same := f.open && f.local == local && f.host == host && f.cancel != nil
	if !same {
		if f.cancel != nil {
			f.cancel()
		}
		f.ctx, f.cancel = context.WithCancel(context.Background())
		f.tabs = nil
		f.active = 0
		f.notice = ""
		f.conflict = nil
		f.prompt = filesPrompt{}
	}
	f.open = true
	f.local = local
	f.host = host
}

func (a *App) requestCloseFiles() {
	if a.files.dirty() {
		a.files.ask = filesAsk{kind: askClose}
		return
	}
	a.closeFiles()
}

func (a *App) closeFiles() {
	f := &a.files
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	*f = filesUI{}
}

func (a *App) listFiles() { a.reloadFiles(false) }

// reloadFiles reads the file manager's folder again. quiet keeps the current
// folder and, when the read fails, the rows already on screen. A finished
// transfer uses it so the new names appear without a blank loading line and
// without moving the user to another folder.
func (a *App) reloadFiles(quiet bool) {
	f := &a.files
	f.gen++
	gen, loc, dir := f.gen, f.loc(), f.dir
	if !quiet {
		f.loading, f.err = true, ""
	}
	ctx, files := f.ctx, a.d.Files
	go func() {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		entries, got, err := listWithRetry(ctx, files, loc, dir)
		a.Post(func() { a.applyFiles(gen, quiet, entries, got, err) })
	}()
}

func (a *App) applyFiles(gen int, quiet bool, entries []transfer.Entry, got string, err error) {
	f := &a.files
	if !f.open || f.gen != gen {
		return
	}
	f.loading = false
	if err != nil {
		if quiet {
			return
		}
		f.pendingUpload = ""
		f.err = a.filesErr(err)
		f.entries = nil
		return
	}
	f.err = ""
	if !quiet && got != "" {
		f.dir = got
	}
	f.entries = entries
	a.flushPendingUpload()
}

func listWithRetry(ctx context.Context, p transfer.Provider, loc transfer.Location, dir string) ([]transfer.Entry, string, error) {
	entries, got, err := listOnce(ctx, p, loc, dir)
	if err == nil || ctx.Err() != nil {
		return entries, got, err
	}
	p.Reset(loc)
	if got != "" {
		dir = got
	}
	return listOnce(ctx, p, loc, dir)
}

func listOnce(ctx context.Context, p transfer.Provider, loc transfer.Location, dir string) ([]transfer.Entry, string, error) {
	ep, err := p.Endpoint(ctx, loc)
	if err != nil {
		return nil, dir, err
	}
	if dir == "" {
		dir, err = ep.FS().Home()
		if err != nil {
			return nil, "", err
		}
	}
	entries, err := transfer.List(ctx, ep, dir)
	return entries, dir, err
}

func (a *App) filesEnter(dir string) {
	a.files.dir = dir
	a.files.selected = ""
	a.listFiles()
}

func (a *App) filesUp() {
	f := &a.files
	if f.dir == "" {
		return
	}
	next := parentDir(f.remote(), f.dir)
	if next == f.dir {
		return
	}
	a.filesEnter(next)
}

func parentDir(remote bool, dir string) string {
	if remote {
		next := path.Dir(path.Clean(dir))
		if next == "." {
			return "/"
		}
		return next
	}
	return filepath.Dir(dir)
}

func (a *App) filesErr(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, files.ErrTooLarge):
		return a.T(kFilesTooLarge, files.MaxOpenBytes>>20)
	case errors.Is(err, files.ErrBinary):
		return a.T(kFilesBinary)
	case errors.Is(err, errDirNotEmpty):
		return a.T(kFilesDirNotEmpty)
	default:
		return err.Error()
	}
}

func (a *App) selectedEntry() (transfer.Entry, bool) {
	for _, e := range a.files.entries {
		if e.Name == a.files.selected {
			return e, true
		}
	}
	return transfer.Entry{}, false
}

func (a *App) filesUpload() {
	if a.d.PickFile == nil || a.d.Transfers == nil {
		a.toast(a.T(kFilesNoPicker))
		return
	}
	picked, err := a.d.PickFile(a.T(kFilesUpload))
	if err != nil || picked == "" {
		return
	}
	// Apply a listing that finished while the dialog had the UI thread.
	// Otherwise dir is still empty, the job is not the folder on screen,
	// and finishing it does not re-read that folder.
	a.drain()
	if !a.files.open {
		return
	}
	if a.files.dir == "" {
		a.files.pendingUpload = picked
		return
	}
	a.enqueue(transfer.Location{Path: picked}, a.files.locPath(a.files.dir))
}

// flushPendingUpload queues an Upload that waited for the sheet's folder.
// The completion hook then re-reads that folder, so the new file appears.
func (a *App) flushPendingUpload() {
	f := &a.files
	if f.pendingUpload == "" || f.dir == "" || !f.open {
		return
	}
	picked := f.pendingUpload
	f.pendingUpload = ""
	a.enqueue(transfer.Location{Path: picked}, f.locPath(f.dir))
}

func (a *App) filesDownload() {
	e, ok := a.selectedEntry()
	if !ok || a.d.PickSave == nil || a.d.Transfers == nil {
		if a.d.PickSave == nil || a.d.Transfers == nil {
			a.toast(a.T(kFilesNoPicker))
		}
		return
	}
	picked, err := a.d.PickSave(a.T(kFilesDownload), e.Name)
	if err != nil || picked == "" {
		return
	}
	src := a.files.locPath(a.files.join(e.Name))
	dst := transfer.Location{Path: filepath.Dir(picked)}
	a.enqueue(src, dst)
}

func (f *filesUI) locPath(p string) transfer.Location {
	loc := f.loc()
	loc.Path = p
	return loc
}

// enqueue adds one job to the transfer queue. The file sheet does not grow
// a queue of its own.
func (a *App) enqueue(src, dst transfer.Location) {
	prefs := a.d.Settings.Values().Transfer
	spec := transfer.Spec{
		Src: src, Dst: dst,
		Policy: policyOf(prefs.Policy()),
		Verify: verifyOf(prefs.Verify),
	}
	if _, err := a.d.Transfers.Add(spec); err != nil {
		a.toast(err.Error())
	}
}

func (a *App) filesMkdir() {
	a.files.prompt = filesPrompt{kind: promptMkdir}
}

func (a *App) filesRename() {
	if _, ok := a.selectedEntry(); !ok {
		return
	}
	a.files.prompt = filesPrompt{kind: promptRename, text: a.files.selected, name: a.files.selected}
}

func (a *App) submitPrompt() {
	p := a.files.prompt
	a.files.prompt = filesPrompt{}
	name := strings.TrimSpace(p.text)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		a.toast(a.T(kFilesBadName))
		return
	}
	switch p.kind {
	case promptMkdir:
		full := a.files.join(name)
		a.mutateFiles(func(_ context.Context, ep transfer.Endpoint) error {
			return ep.FS().MkdirAll(full)
		})
	case promptRename:
		old, next := a.files.join(p.name), a.files.join(name)
		a.files.retarget(old, next)
		a.files.selected = name
		a.mutateFiles(func(_ context.Context, ep transfer.Endpoint) error {
			return ep.FS().Rename(old, next)
		})
	}
}

func (f *filesUI) retarget(old, next string) {
	sep := "/"
	if !f.remote() {
		sep = string(filepath.Separator)
	}
	for _, t := range f.tabs {
		switch {
		case t.path == old:
			t.path = next
			t.base = f.base(next)
			t.ed.Label = t.base
		case strings.HasPrefix(t.path, old+sep):
			t.path = next + t.path[len(old):]
		}
	}
}

func (a *App) filesDelete() {
	if _, ok := a.selectedEntry(); !ok {
		return
	}
	a.files.ask = filesAsk{kind: askDelete, name: a.files.selected}
}

func (a *App) deleteNow(name string) {
	e, ok := a.selectedEntry()
	if !ok || e.Name != name {
		for _, ent := range a.files.entries {
			if ent.Name == name {
				e, ok = ent, true
			}
		}
	}
	if !ok {
		return
	}
	full := a.files.join(name)
	a.dropEditor(full)
	dir := e.Dir
	a.mutateFiles(func(_ context.Context, ep transfer.Endpoint) error {
		if dir {
			infos, err := ep.FS().ReadDir(full)
			if err != nil {
				return err
			}
			if len(infos) > 0 {
				return errDirNotEmpty
			}
		}
		return ep.FS().Remove(full)
	})
	if a.files.selected == name {
		a.files.selected = ""
	}
}

func (a *App) mutateFiles(fn func(context.Context, transfer.Endpoint) error) {
	f := &a.files
	gen, loc := f.gen, f.loc()
	ctx, p := f.ctx, a.d.Files
	go func() {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		ep, err := endpointRetry(ctx, p, loc)
		if err == nil {
			err = fn(ctx, ep)
		}
		if err != nil && ctx.Err() == nil {
			p.Reset(loc)
		}
		a.Post(func() {
			if !f.open || f.gen != gen {
				return
			}
			if err != nil {
				f.notice = a.filesErr(err)
				return
			}
			f.notice = ""
			a.listFiles()
		})
	}()
}

func endpointRetry(ctx context.Context, p transfer.Provider, loc transfer.Location) (transfer.Endpoint, error) {
	ep, err := p.Endpoint(ctx, loc)
	if err == nil || ctx.Err() != nil {
		return ep, err
	}
	p.Reset(loc)
	return p.Endpoint(ctx, loc) //nolint:wrapcheck // the provider's error already names the failure
}

func (a *App) openEditorFile(full string) {
	f := &a.files
	for i, t := range f.tabs {
		if t.path == full {
			f.active = i
			t.wantFocus = true
			return
		}
	}
	tab := &editTab{path: full, base: f.base(full)}
	f.tabs = append(f.tabs, tab)
	f.active = len(f.tabs) - 1
	a.loadEditor(tab)
}

func (a *App) loadEditor(tab *editTab) {
	path, loc := tab.path, a.files.loc()
	ctx := a.files.ctx
	go func() {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		content, err := a.readContent(ctx, loc, path)
		a.Post(func() {
			if !a.stillTab(tab) {
				return
			}
			if err != nil {
				a.files.notice = a.filesErr(err)
				a.dropEditor(path)
				return
			}
			a.files.notice = ""
			a.installContent(tab, content)
		})
	}()
}

func (a *App) readContent(ctx context.Context, loc transfer.Location, path string) (files.Content, error) {
	read := func(ep transfer.Endpoint) (files.Content, error) {
		return files.ReadFile(ctx, ep, path, files.MaxOpenBytes)
	}
	ep, err := endpointRetry(ctx, a.d.Files, loc)
	if err != nil {
		return files.Content{}, err
	}
	content, err := read(ep)
	if err == nil || ctx.Err() != nil || errors.Is(err, files.ErrTooLarge) {
		return content, err
	}
	a.d.Files.Reset(loc)
	ep, err2 := a.d.Files.Endpoint(ctx, loc)
	if err2 != nil {
		return files.Content{}, err
	}
	return read(ep)
}

func (a *App) stillTab(t *editTab) bool {
	if !a.files.open {
		return false
	}
	return slices.Contains(a.files.tabs, t)
}

func (a *App) editorFocused() bool {
	t := a.files.tab()
	return t != nil && t.kind == editText && t.ed.Focused()
}

// editorKeepsFind reports a text buffer the editor's find chord belongs to,
// including while the find field itself has the keyboard.
func (a *App) editorKeepsFind() bool {
	t := a.files.tab()
	return t != nil && t.kind == editText && t.ed.Buffer != nil
}

func (a *App) saveActiveEditor() {
	t := a.files.tab()
	if t == nil || t.kind != editText || t.ed.Buffer == nil {
		return
	}
	if t.readOnly {
		a.toast(a.T(kEditorReadOnly))
		return
	}
	a.saveEditor(t, t.hash)
}

func (a *App) saveEditor(t *editTab, expected string) {
	if t.ed.Buffer == nil {
		return
	}
	var buf bytes.Buffer
	if _, err := t.ed.Buffer.WriteTo(&buf); err != nil {
		a.toast(err.Error())
		return
	}
	body := buf.String()
	path, loc := t.path, a.files.loc()
	ctx := a.files.ctx
	go func() {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		sum, err := a.writeText(ctx, loc, path, body, expected)
		a.Post(func() {
			if !a.stillTab(t) {
				return
			}
			if c, ok := errors.AsType[*files.ConflictError](err); ok {
				a.files.conflict = &filesConflict{path: t.path, have: c.Have}
				return
			}
			if err != nil {
				a.toast(a.filesErr(err))
				return
			}
			t.hash = sum
			t.ed.Buffer.MarkSaved()
			a.files.conflict = nil
		})
	}()
}

func (a *App) writeText(ctx context.Context, loc transfer.Location, path, body, expected string) (string, error) {
	save := func(ep transfer.Endpoint) (string, error) {
		return files.SaveText(ctx, ep, path, body, expected)
	}
	ep, err := endpointRetry(ctx, a.d.Files, loc)
	if err != nil {
		return "", err
	}
	sum, err := save(ep)
	if err == nil || ctx.Err() != nil || errors.Is(err, files.ErrConflict) {
		return sum, err
	}
	a.d.Files.Reset(loc)
	ep, err2 := a.d.Files.Endpoint(ctx, loc)
	if err2 != nil {
		return "", err
	}
	return save(ep)
}

func (a *App) overwriteEditor() {
	c := a.files.conflict
	t := a.files.tab()
	a.files.conflict = nil
	if c == nil || t == nil || t.path != c.path {
		return
	}
	a.saveEditor(t, c.have)
}

func (a *App) reloadEditor() {
	c := a.files.conflict
	t := a.files.tab()
	a.files.conflict = nil
	if c == nil || t == nil || t.path != c.path {
		return
	}
	a.loadEditor(t)
}

func (a *App) requestCloseEditor(i int) {
	f := &a.files
	if i < 0 || i >= len(f.tabs) {
		return
	}
	t := f.tabs[i]
	if t.ed.Buffer != nil && t.ed.Buffer.Modified() {
		f.ask = filesAsk{kind: askTab, tab: i}
		return
	}
	a.dropTab(i)
}

func (a *App) dropTab(i int) {
	f := &a.files
	if i < 0 || i >= len(f.tabs) {
		return
	}
	f.tabs = slices.Delete(f.tabs, i, i+1)
	if f.active >= len(f.tabs) {
		f.active = max(len(f.tabs)-1, 0)
	}
}

func (a *App) dropEditor(full string) {
	for i, t := range a.files.tabs {
		if t.path == full {
			a.dropTab(i)
			return
		}
	}
}

func (a *App) acceptAsk() {
	ask := a.files.ask
	a.files.ask = filesAsk{}
	switch ask.kind {
	case askClose:
		a.files.tabs = nil
		a.closeFiles()
	case askSwitch:
		a.files.tabs = nil
		a.openFilesTarget(ask.local, ask.host, ask.dir)
	case askDelete:
		a.deleteNow(ask.name)
	case askTab:
		a.dropTab(ask.tab)
	}
}

// filesOnTop reports that the file sheet, not another dialog, has the keyboard.
func (a *App) filesOnTop() bool {
	f := &a.files
	if !f.open || a.xfer.open || a.palette.open || a.settings.open || a.sheet.open || a.rename.b != nil {
		return false
	}
	return f.ask.kind == 0 && f.conflict == nil && f.prompt.kind == 0
}

// filesKeys handles save while the sheet is the window's top layer. The sheet
// itself registers the chord: a dialog hides the window shortcut table.
func (a *App) filesKeys(c *ui.Context) {
	if !a.filesOnTop() {
		return
	}
	a.filesSheetKeys(c)
}

// filesSheetKeys is the shortcut table for the open file sheet. Save is
// ⌘S / Ctrl+S. Terminal search is left unregistered while a text buffer is
// open, so the editor keeps find. Other app chords still run, except keys
// the focused editor uses itself.
func (a *App) filesSheetKeys(c *ui.Context) {
	if a.editorKeepsFind() && c.Shortcut(ui.Cmd, ui.KeyS) {
		a.saveActiveEditor()
	}
	focused := a.editorFocused()
	text := a.editorKeepsFind()
	for _, s := range shortcutTable {
		if a.skipEditorShortcut(text, focused, s) {
			continue
		}
		k, _ := s.keyOf()
		if c.Shortcut(s.mods(), k) {
			a.do(s.act, s.arg)
		}
	}
}
