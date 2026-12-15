package ui

import (
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/zdva/tako/internal/hostlib"
	"github.com/zdva/tako/internal/layout"
	"github.com/zdva/tako/internal/model"
	"github.com/zdva/tako/internal/session"
	"github.com/zdva/tako/internal/settings"
	"github.com/zdva/tako/internal/workspace"
)

// tagView shows one tag's hosts as tabs: one block at a time, each still
// drawn with its own header and footer.
type tagView struct {
	title  string
	ids    []string
	active int
}

const (
	maxRecent  = 64
	tagTabBarH = 36
	tagTabGap  = 8
)

func (a *App) loadSidebar() {
	if a.d.Settings == nil {
		return
	}
	v := a.d.Settings.Values().Sidebar
	a.groupBy = v.Mode()
	for _, name := range v.Collapsed {
		a.collapsedGroups[name] = true
	}
	for _, id := range v.Recent {
		a.recent = append(a.recent, model.ID(id))
	}
}

func (a *App) saveSidebar() {
	if a.d.Settings == nil {
		return
	}
	collapsed := make([]string, 0)
	for name, on := range a.collapsedGroups {
		if on {
			collapsed = append(collapsed, name)
		}
	}
	slices.Sort(collapsed)
	if len(collapsed) == 0 {
		collapsed = nil
	}
	recent := make([]string, len(a.recent))
	for i, id := range a.recent {
		recent[i] = string(id)
	}
	if len(recent) == 0 {
		recent = nil
	}
	mode := a.groupBy
	if mode == settings.GroupTag {
		mode = ""
	}
	if err := a.d.Settings.Update(func(v *settings.Values) {
		v.Sidebar.GroupBy = mode
		v.Sidebar.Collapsed = collapsed
		v.Sidebar.Recent = recent
	}); err != nil {
		a.toast(err.Error())
	}
}

func (a *App) remember(id model.ID) bool {
	if id == "" || (len(a.recent) > 0 && a.recent[0] == id) {
		return false
	}
	a.recent = slices.DeleteFunc(a.recent, func(x model.ID) bool { return x == id })
	a.recent = slices.Insert(a.recent, 0, id)
	if len(a.recent) > maxRecent {
		a.recent = a.recent[:maxRecent]
	}
	return true
}

func (a *App) listQuery() hostlib.Query {
	by := hostlib.GroupByTag
	switch a.groupBy {
	case settings.GroupFlat:
		by = hostlib.GroupFlat
	case settings.GroupRecent:
		by = hostlib.GroupRecent
	}
	return hostlib.Query{
		Text: a.filter, Tags: slices.Clone(a.tagFilter), All: a.tagMatchAll,
		By: by, Recent: a.recent,
	}
}

func visibleHostIDs(groups []hostlib.Group, mode string, collapsed map[string]bool) []model.ID {
	var order []model.ID
	seen := map[model.ID]bool{}
	for _, g := range groups {
		if mode == settings.GroupTag && collapsed[g.Tag.Name] {
			continue
		}
		for _, h := range g.Hosts {
			if seen[h.ID] {
				continue
			}
			seen[h.ID] = true
			order = append(order, h.ID)
		}
	}
	return order
}

func (a *App) groupModeRow(c *ui.Context) {
	opts := []string{settings.GroupTag, settings.GroupFlat, settings.GroupRecent}
	labels := []string{a.T(kGroupTag), a.T(kGroupFlat), a.T(kGroupRecent)}
	cur := max(slices.Index(opts, a.groupBy), 0)
	idx := cur
	ui.Row(c).Padding(0, 12, 4).Children(func() {
		ui.Segmented(c, &idx, labels...).Label(a.T(kGroupTag)).Grow(1)
	})
	if idx != cur && idx >= 0 && idx < len(opts) {
		a.groupBy = opts[idx]
		a.saveSidebar()
	}
}

func (a *App) matchRow(c *ui.Context) {
	was := 0
	if a.tagMatchAll {
		was = 1
	}
	mode := was
	var cleared bool
	ui.Row(c).Padding(0, 12, 4).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Segmented(c, &mode, a.T(kMatchAny), a.T(kMatchAll)).Label(a.T(kMatchAny)).Grow(1)
		if len(a.tagFilter) > 0 {
			cleared = ui.Button(c, a.T(kSidebarClear)).Height(26).Padding(0, 8).FontSize(11.5).Clicked()
		}
	})
	if mode != was {
		a.tagMatchAll = mode == 1
	}
	if cleared {
		a.tagFilter = nil
		a.tagMatchAll = false
	}
}

func (a *App) tagChips(c *ui.Context) {
	stats, untagged := a.d.Library.TagStats()
	showUntagged := untagged > 0 || slices.Contains(a.tagFilter, hostlib.Untagged)
	if len(stats) == 0 && !showUntagged {
		return
	}
	ui.Row(c).Padding(0, 12, 8).Gap(6).Wrap().Children(func() {
		for _, st := range stats {
			a.tagChip(c, st.Tag.Name, st.Hosts)
		}
		if showUntagged {
			a.tagChip(c, hostlib.Untagged, untagged)
		}
	})
}

func (a *App) tagChip(c *ui.Context, name string, n int) {
	title := a.tagTitle(name)
	on := slices.Contains(a.tagFilter, name)
	chip := ui.Row(c).Key("chip:"+chipKey(name)).Height(24).Padding(0, 8).Gap(5).Radius(12).
		Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).AccessSelected(on).
		Label(a.T(kChipLabel, title))
	if on {
		chip.Background(a.tk.AccentSoft).Border(1, a.tk.Accent)
	} else {
		chip.Background(a.tk.Surface3)
	}
	chip.Children(func() {
		dot(c, a.tagColor(name), 7)
		ui.Text(c, a.T(kChipText, title, n)).FontSize(11.5).Bold().SingleLine().MaxWidth(128).Ellipsis("…")
	})
	if chip.Clicked() {
		a.toggleChip(name)
	}
}

func (a *App) tagTitle(name string) string {
	if name == hostlib.Untagged {
		return a.T(kUntagged)
	}
	return name
}

func chipKey(name string) string {
	if name == hostlib.Untagged {
		return "untagged"
	}
	return name
}

func (a *App) toggleChip(name string) {
	if i := slices.Index(a.tagFilter, name); i >= 0 {
		a.tagFilter = slices.Delete(a.tagFilter, i, i+1)
		return
	}
	a.tagFilter = append(a.tagFilter, name)
}

// showTagSync is true once a tag has two connected sessions, or while its
// sync is on. One session has nothing to mirror, so the pill stays hidden.
func (a *App) showTagSync(name string) bool {
	if a.tagSync[name] {
		return true
	}
	return a.connectedInTag(name) >= 2
}

func (a *App) connectedInTag(name string) int {
	n := 0
	for _, b := range a.openBlocksOf(a.d.Library.HostsByTag(name)) {
		if b.Link().State == session.StateConnected {
			n++
		}
	}
	return n
}

func (a *App) tagSyncChip(c *ui.Context, name, title string) {
	on := a.tagSync[name]
	label := a.T(kTagSyncOff)
	fg, bg, border := a.tk.Text3, ui.Transparent, a.tk.BorderStrong
	if on {
		label = a.T(kTagSyncOn)
		fg, bg, border = ui.RGB(255, 255, 255), a.tk.Accent, a.tk.Accent
	}
	key := chipKey(name)
	chip := ui.Row(c).Key("sync-tag:"+key).Height(22).Shrink(0).Padding(0, 7).Gap(3).Radius(8).
		Background(bg).Border(1, border).Cursor(ui.CursorPointer).
		Focusable().Role(ui.RoleButton).Label(a.T(kTagSyncName, title))
	chip.Children(func() {
		ui.Icon(c, iconSync).FontSize(11).TextColor(fg)
		ui.Text(c, label).FontSize(10.5).Bold().TextColor(fg).NoWrap()
	})
	if chip.Clicked() {
		a.setTagSync(name, !on)
	}
}

func (a *App) setTagSync(name string, on bool) {
	if on {
		a.tagSync[name] = true
	} else {
		delete(a.tagSync, name)
	}
	blocks := a.openBlocksOf(a.d.Library.HostsByTag(name))
	if on {
		a.d.Model.SetSyncedMany(blocks, true)
		return
	}
	var off []*workspace.Block
	for _, b := range blocks {
		if !a.syncedByOtherTag(b, name) {
			off = append(off, b)
		}
	}
	a.d.Model.SetSyncedMany(off, false)
}

func (a *App) syncedByOtherTag(b *workspace.Block, except string) bool {
	h, ok := a.d.Library.Get(b.HostID)
	if !ok {
		return false
	}
	if len(h.Tags) == 0 {
		return except != hostlib.Untagged && a.tagSync[hostlib.Untagged]
	}
	for _, t := range h.Tags {
		if t != except && a.tagSync[t] {
			return true
		}
	}
	return false
}

func (a *App) applyTagSync(b *workspace.Block, h model.Host) {
	if b == nil {
		return
	}
	if len(h.Tags) == 0 {
		if a.tagSync[hostlib.Untagged] {
			a.d.Model.SetSynced(b, true)
		}
		return
	}
	for _, t := range h.Tags {
		if a.tagSync[t] {
			a.d.Model.SetSynced(b, true)
			return
		}
	}
}

func (a *App) activateHost(h model.Host, mods ui.Modifiers) {
	switch {
	case mods&ui.Shift != 0:
		a.selectHostRange(h.ID)
	case mods&(ui.Cmd|ui.Super) != 0:
		a.toggleHost(h.ID)
	default:
		a.selected = map[model.ID]bool{h.ID: true}
		a.batching = false
		a.selectAnchor = h.ID
		a.openHost(h, false)
	}
}

func (a *App) toggleHost(id model.ID) {
	if a.selected[id] {
		delete(a.selected, id)
	} else {
		a.selected[id] = true
	}
	a.selectAnchor = id
	a.batching = len(a.selected) > 0
}

func (a *App) selectHostRange(id model.ID) {
	if a.selectAnchor == "" {
		a.selectAnchor = id
	}
	from := slices.Index(a.visibleOrder, a.selectAnchor)
	to := slices.Index(a.visibleOrder, id)
	if from < 0 || to < 0 {
		a.toggleHost(id)
		return
	}
	if from > to {
		from, to = to, from
	}
	a.selected = map[model.ID]bool{}
	for _, picked := range a.visibleOrder[from : to+1] {
		a.selected[picked] = true
	}
	a.batching = true
}

func (a *App) chosenIDs() []model.ID {
	var out []model.ID
	seen := map[model.ID]bool{}
	for _, id := range a.visibleOrder {
		if a.selected[id] {
			out = append(out, id)
			seen[id] = true
		}
	}
	for id := range a.selected {
		if !seen[id] {
			out = append(out, id)
		}
	}
	return out
}

func (a *App) batchBar(c *ui.Context) {
	ui.Column(c).Padding(6, 10, 4).Gap(6).Background(a.tk.Surface2).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, a.T(kSelected, len(a.selected))).FontSize(12).Bold().Grow(1)
			if ui.Button(c, a.T(kClearSelection)).Height(26).Padding(0, 8).FontSize(11.5).Clicked() {
				a.selected = map[model.ID]bool{}
				a.batching = false
			}
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			a.batchTagButton(c, a.T(kSidebarAddTag), false)
			a.batchTagButton(c, a.T(kSidebarRemoveTag), true)
		})
		in := ui.TextInput(c, &a.batchTag).Placeholder(a.T(kAddTag)).Label(a.T(kSidebarNewTag)).Height(28)
		if in.Submitted() {
			a.tagErr(a.d.Library.AddTags(a.chosenIDs(), a.batchTag))
			a.batchTag = ""
		}
	})
}

func (a *App) batchTagButton(c *ui.Context, label string, remove bool) {
	names := a.batchTagNames(remove)
	btn := ui.Button(c, label).Height(26).Padding(0, 8).FontSize(11.5)
	if remove && len(names) == 0 {
		btn.Disabled(true)
	}
	btn.PopoverMenuButton(func(m *ui.Menu) {
		if len(names) == 0 {
			m.Item(a.T(kMenuNoTags)).Disabled(true)
			return
		}
		for _, name := range names {
			tag := name
			if m.Item(tag).Chosen() {
				a.applyBatchTag(tag, remove)
			}
		}
	})
}

func (a *App) batchTagNames(remove bool) []string {
	if remove {
		return a.tagsOnSelection()
	}
	var names []string
	for _, t := range a.d.Library.Tags() {
		names = append(names, t.Name)
	}
	return names
}

func (a *App) tagsOnSelection() []string {
	var out []string
	seen := map[string]bool{}
	for _, id := range a.chosenIDs() {
		h, ok := a.d.Library.Get(id)
		if !ok {
			continue
		}
		for _, t := range h.Tags {
			if seen[t] {
				continue
			}
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

func (a *App) applyBatchTag(name string, remove bool) {
	ids := a.chosenIDs()
	var err error
	if remove {
		err = a.d.Library.RemoveTags(ids, name)
	} else {
		err = a.d.Library.AddTags(ids, name)
	}
	a.tagErr(err)
}

func (a *App) hostsForMenu(h model.Host) []model.ID {
	if a.batching && a.selected[h.ID] && len(a.selected) > 1 {
		return a.chosenIDs()
	}
	return []model.ID{h.ID}
}

func (a *App) hostTagMenu(m *ui.Menu, ids []model.ID) {
	m.Submenu(a.T(kMenuTags), func(sub *ui.Menu) {
		tags := a.d.Library.Tags()
		if len(tags) == 0 {
			sub.Item(a.T(kMenuNoTags)).Disabled(true)
			return
		}
		for _, t := range tags {
			name := t.Name
			all := a.hostsAllHave(ids, name)
			if sub.Item(name).Checked(all).Chosen() {
				a.applyMenuTag(ids, name, all)
			}
		}
	})
}

func (a *App) applyMenuTag(ids []model.ID, name string, all bool) {
	var err error
	if all {
		err = a.d.Library.RemoveTags(ids, name)
	} else {
		err = a.d.Library.AddTags(ids, name)
	}
	a.tagErr(err)
}

func (a *App) hostsAllHave(ids []model.ID, name string) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		h, ok := a.d.Library.Get(id)
		if !ok || !containsTag(h.Tags, name) {
			return false
		}
	}
	return true
}

func containsTag(tags []string, name string) bool {
	return slices.ContainsFunc(tags, func(t string) bool { return strings.EqualFold(t, name) })
}

func (a *App) connectHosts(hosts []model.Host, title string, tabs bool) {
	var ids []string
	var last *workspace.Block
	for _, h := range hosts {
		b, err := a.d.Model.OpenHost(h, false)
		if err != nil {
			a.toast(a.T(kErrOpenHost, h.Name, err))
			continue
		}
		a.remember(h.ID)
		a.applyTagSync(b, h)
		ids = append(ids, string(b.ID))
		last = b
	}
	if last == nil {
		return
	}
	a.saveSidebar()
	if tabs {
		a.tagView = &tagView{title: title, ids: ids, active: len(ids) - 1}
	} else {
		a.tagView = nil
	}
	a.focusBlock(last)
}

func (a *App) filterByTag(name string) {
	a.tagFilter = []string{name}
	a.tagMatchAll = false
	a.sidebarCollapsed = false
}

func (a *App) tagActions(t model.Tag) []paletteItem {
	name := t.Name
	sub := a.T(kPalTagSub, len(a.d.Library.HostsByTag(name)))
	sec := a.T(kPalTags)
	syncTitle := a.T(kPalSyncTag, name)
	if a.tagSync[name] {
		syncTitle = a.T(kPalUnsyncTag, name)
	}
	return []paletteItem{
		{id: "tiles:" + name, section: sec, title: a.T(kPalConnectTiles, name), sub: sub, run: func() {
			a.connectHosts(a.d.Library.HostsByTag(name), name, false)
		}},
		{id: "tabs:" + name, section: sec, title: a.T(kPalConnectTabs, name), sub: sub, run: func() {
			a.connectHosts(a.d.Library.HostsByTag(name), name, true)
		}},
		{id: "filter:" + name, section: sec, title: a.T(kPalFilterTag, name), sub: sub, run: func() {
			a.filterByTag(name)
		}},
		{id: "sync:" + name, section: sec, title: syncTitle, sub: sub, run: func() {
			a.setTagSync(name, !a.tagSync[name])
		}},
	}
}

func (a *App) tagErr(err error) {
	if err == nil {
		return
	}
	switch {
	case errors.Is(err, hostlib.ErrTagExists):
		a.toast(a.T(kTagExists))
	case errors.Is(err, hostlib.ErrTagName):
		a.toast(a.T(kTagNameEmpty))
	default:
		a.toast(err.Error())
	}
}

func (a *App) noteTagRenamed(old, newName string) {
	if a.collapsedGroups[old] {
		delete(a.collapsedGroups, old)
		a.collapsedGroups[newName] = true
	}
	if a.tagSync[old] {
		delete(a.tagSync, old)
		a.tagSync[newName] = true
	}
	for i, t := range a.tagFilter {
		if strings.EqualFold(t, old) {
			a.tagFilter[i] = newName
		}
	}
	if a.tagView != nil && strings.EqualFold(a.tagView.title, old) {
		a.tagView.title = newName
	}
	a.saveSidebar()
}

func (a *App) noteTagGone(name string) {
	if a.collapsedGroups[name] {
		delete(a.collapsedGroups, name)
		a.saveSidebar()
	}
	delete(a.tagSync, name)
	a.tagFilter = slices.DeleteFunc(a.tagFilter, func(t string) bool {
		return strings.EqualFold(t, name)
	})
}

func (a *App) drawTagTabs(c *ui.Context, vp layout.Size) bool {
	if !a.pruneTagView() {
		return false
	}
	tv := a.tagView
	b := a.blockByID(tv.ids[tv.active])
	if b == nil {
		return false
	}
	a.tagTabBar(c, tv, vp.W)
	cell := layout.Rect{Y: tagTabBarH + tagTabGap, W: vp.W, H: max(vp.H-tagTabBarH-tagTabGap, 1)}
	a.block(c, b, cell, true)
	return true
}

func (a *App) pruneTagView() bool {
	tv := a.tagView
	if tv == nil {
		return false
	}
	kept := make([]string, 0, len(tv.ids))
	for _, id := range tv.ids {
		if a.blockByID(id) != nil {
			kept = append(kept, id)
		}
	}
	if len(kept) == 0 {
		a.tagView = nil
		return false
	}
	tv.ids = kept
	if tv.active >= len(kept) {
		tv.active = len(kept) - 1
	}
	return true
}

func (a *App) tagTabBar(c *ui.Context, tv *tagView, width float32) {
	ui.Row(c).Key("tag-tabs").Absolute().Left(areaPad).Top(areaPad).Width(width).Height(tagTabBarH).
		Gap(6).AlignItems(ui.Center).Children(func() {
		if ui.Button(c, a.T(kTagTabsBack)).Height(26).Padding(0, 10).Shrink(0).Clicked() {
			a.tagView = nil
		}
		ui.Text(c, tv.title).Bold().FontSize(12.5).NoWrap().MaxWidth(120).Ellipsis("…").Shrink(0)
		ui.ScrollHorizontal(c).Grow(1).MinWidth(0).Gap(4).AlignItems(ui.Center).Children(func() {
			for i, id := range tv.ids {
				a.tagViewChip(c, tv, i, id)
			}
		})
	})
}

func (a *App) tagViewChip(c *ui.Context, tv *tagView, i int, id string) {
	b := a.blockByID(id)
	if b == nil {
		return
	}
	active := i == tv.active
	chip := ui.Row(c).Key("tagtab:"+id).Height(26).Padding(0, 10).Radius(10).Cursor(ui.CursorPointer).
		Focusable().Role(ui.RoleTab).AccessSelected(active).Label(a.T(kTagTab, b.Name))
	if active {
		chip.Background(a.tk.Surface).Border(1, a.tk.BorderStrong)
	} else {
		chip.Background(a.tk.Surface3)
	}
	chip.Children(func() {
		ui.Text(c, b.Name).FontSize(12).Bold().NoWrap()
	})
	if chip.Clicked() {
		tv.active = i
		a.d.Model.Focus(b)
		a.focusBlock(b)
	}
}

func (a *App) blockByID(id string) *workspace.Block {
	for _, b := range a.d.Model.Blocks() {
		if string(b.ID) == id {
			return b
		}
	}
	return nil
}

func (a *App) tagsPage(c *ui.Context) {
	stats, _ := a.d.Library.TagStats()
	if len(stats) == 0 {
		a.caption(c, a.T(kTagsEmpty))
		return
	}
	for i, st := range stats {
		a.tagManagerRow(c, i, len(stats), st)
	}
}

func (a *App) tagManagerRow(c *ui.Context, i, n int, st hostlib.TagStat) {
	name := st.Tag.Name
	ui.Column(c).Key("tag-row:"+name).Gap(8).Shrink(0).Padding(8, 0).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			a.recolorTag(c, name)
			ui.Text(c, name).FontSize(13.5).Bold().Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			ui.Text(c, a.tagHostCount(st.Hosts)).FontSize(12).TextColor(a.tk.Text3).NoWrap()
		})
		if a.settings.renaming == name {
			a.renameTagRow(c, name)
			return
		}
		if a.settings.mergeFrom == name {
			a.mergeTagRow(c, name)
			return
		}
		if a.settings.confirmDelete == name {
			a.deleteTagRow(c, name)
			return
		}
		a.tagManagerActions(c, i, n, name)
	})
}

func (a *App) tagHostCount(n int) string {
	if n == 1 {
		return a.T(kTagHostOne)
	}
	return a.T(kTagHosts, n)
}

func (a *App) recolorTag(c *ui.Context, name string) {
	b := ui.Button(c, "").Label(a.T(kTagRecolor, name)).Size(22, 22).Padding(0).Radius(11)
	b.Children(func() { dot(c, a.tagColor(name), 10) })
	if b.Clicked() {
		if _, err := a.d.Library.CycleTagColor(name); err != nil {
			a.tagErr(err)
		}
	}
}

func (a *App) tagManagerActions(c *ui.Context, i, n int, name string) {
	ui.Row(c).Gap(6).Wrap().Children(func() {
		up := ui.Button(c, "").Label(a.T(kTagMoveUp, name)).Size(28, 28).Padding(0).Disabled(i == 0)
		up.Children(func() { ui.Icon(c, iconUp).FontSize(14).TextColor(a.tk.Text2) })
		if up.Clicked() {
			a.tagErr(a.d.Library.MoveTag(name, -1))
		}
		down := ui.Button(c, "").Label(a.T(kTagMoveDown, name)).Size(28, 28).Padding(0).Disabled(i == n-1)
		down.Children(func() { ui.Icon(c, iconDown).FontSize(14).TextColor(a.tk.Text2) })
		if down.Clicked() {
			a.tagErr(a.d.Library.MoveTag(name, 1))
		}
		if ui.Button(c, a.T(kTagRenameWord)).Label(a.T(kTagRename, name)).Height(28).Padding(0, 10).Clicked() {
			a.settings.renaming = name
			a.settings.renameText = name
			a.settings.mergeFrom = ""
			a.settings.confirmDelete = ""
		}
		if ui.Button(c, a.T(kTagMergeWord)).Label(a.T(kTagMerge, name)).Height(28).Padding(0, 10).Disabled(n < 2).Clicked() {
			a.settings.mergeFrom = name
			a.settings.renaming = ""
			a.settings.confirmDelete = ""
		}
		if ui.Button(c, a.T(kTagDeleteWord)).Label(a.T(kTagDelete, name)).Height(28).Padding(0, 10).Clicked() {
			a.settings.confirmDelete = name
			a.settings.renaming = ""
			a.settings.mergeFrom = ""
		}
	})
}

func (a *App) renameTagRow(c *ui.Context, name string) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		in := ui.TextInput(c, &a.settings.renameText).Label(a.T(kTagRenameLabel, name)).Grow(1)
		save := in.Submitted()
		if ui.Button(c, a.T(kTagRenameSave)).Height(28).Clicked() {
			save = true
		}
		if ui.Button(c, a.T(kCancel)).Height(28).Clicked() {
			a.settings.renaming = ""
			return
		}
		if !save {
			return
		}
		newName, err := a.d.Library.RenameTag(name, a.settings.renameText)
		if err != nil {
			a.tagErr(err)
			return
		}
		a.noteTagRenamed(name, newName)
		a.settings.renaming = ""
	})
}

func (a *App) mergeTagRow(c *ui.Context, name string) {
	var opts []string
	for _, t := range a.d.Library.Tags() {
		if !strings.EqualFold(t.Name, name) {
			opts = append(opts, t.Name)
		}
	}
	sel := ""
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		pick := ui.Select(c, &sel, append([]string{""}, opts...)).Label(a.T(kTagMergeInto, name)).Grow(1)
		if pick.Changed() && sel != "" {
			if err := a.d.Library.MergeTags(name, sel); err != nil {
				a.tagErr(err)
			} else {
				a.noteTagGone(name)
			}
			a.settings.mergeFrom = ""
		}
		if ui.Button(c, a.T(kCancel)).Height(28).Clicked() {
			a.settings.mergeFrom = ""
		}
	})
}

func (a *App) deleteTagRow(c *ui.Context, name string) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.T(kTagDeleteAsk, name)).FontSize(12.5).Grow(1).MinWidth(0)
		if ui.Button(c, a.T(kTagDelete, name)).Height(28).Clicked() {
			if err := a.d.Library.DeleteTag(name); err != nil {
				a.tagErr(err)
			} else {
				a.noteTagGone(name)
			}
			a.settings.confirmDelete = ""
		}
		if ui.Button(c, a.T(kCancel)).Height(28).Clicked() {
			a.settings.confirmDelete = ""
		}
	})
}

func (a *App) tagSuggestions(c *ui.Context) {
	q := strings.TrimSpace(a.sheet.newTag)
	if q == "" {
		return
	}
	low := strings.ToLower(q)
	shown := 0
	ui.Column(c).Gap(2).Children(func() {
		for _, t := range a.d.Library.Tags() {
			if shown >= 6 || !strings.Contains(strings.ToLower(t.Name), low) || containsTag(a.sheet.tags, t.Name) {
				continue
			}
			shown++
			a.suggestionRow(c, t.Name)
		}
	})
}

func (a *App) suggestionRow(c *ui.Context, name string) {
	row := ui.Row(c).Key("suggest:"+name).Height(26).Padding(0, 8).Gap(6).Radius(8).
		Background(a.tk.Surface3).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).
		Label(a.T(kTagUse, name))
	row.Children(func() {
		dot(c, a.tagColor(name), 7)
		ui.Text(c, name).FontSize(12).Bold()
	})
	if row.Clicked() {
		a.addSheetTag(name)
	}
}

func (a *App) addSheetTag(name string) {
	name = a.d.Library.CanonicalTag(name)
	if name == "" || containsTag(a.sheet.tags, name) {
		a.sheet.newTag = ""
		return
	}
	a.sheet.tags = append(a.sheet.tags, name)
	a.sheet.newTag = ""
}
