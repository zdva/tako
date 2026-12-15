package hostlib

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/zdva/tako/internal/model"
)

// How a sidebar lists hosts.
const (
	// GroupByTag lists each host under every tag it carries.
	GroupByTag GroupMode = iota
	// GroupFlat lists each host once, in library order.
	GroupFlat
	// GroupRecent lists each host once, most recently opened first.
	GroupRecent
)

// GroupMode chooses [Library.Arrange].
type GroupMode int

// Errors from tag operations.
var (
	// ErrTagName means the tag name is empty.
	ErrTagName = errors.New("tag name is empty")
	// ErrTagNotFound means the tag is not in the library.
	ErrTagNotFound = errors.New("tag not found")
	// ErrTagExists means another tag already has that name, ignoring case.
	ErrTagExists = errors.New("a tag with this name already exists")
)

// Query is a sidebar listing: text search, tag chips, and a grouping.
type Query struct {
	// Text is matched as [Library.Search] matches.
	Text string
	// Tags are the selected chips. [Untagged] selects hosts with no tags.
	// Empty selects every host that matches Text.
	Tags []string
	// All requires every selected chip; otherwise any chip is enough.
	All bool
	// By chooses the grouping. The zero value is [GroupByTag].
	By GroupMode
	// Recent is host IDs, newest first, used when By is [GroupRecent].
	Recent []model.ID
}

// TagStat is one tag and how many hosts carry it.
type TagStat struct {
	Tag   model.Tag
	Hosts int
}

// Arrange lists hosts for the sidebar. In [GroupByTag] a host with several
// tags appears under each of them. Groups follow tag order; untagged is last.
func (l *Library) Arrange(q Query) []Group {
	hosts := filterHosts(l.Search(q.Text), q)
	l.mu.RLock()
	tags := slices.Clone(l.tags)
	l.mu.RUnlock()
	switch q.By {
	case GroupFlat:
		return oneGroup(hosts)
	case GroupRecent:
		return oneGroup(orderByRecent(hosts, q.Recent))
	default:
		return groupByTags(tags, hosts)
	}
}

// TagStats counts hosts per tag, in tag order, plus the untagged count.
func (l *Library) TagStats() (stats []TagStat, untagged int) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	stats = make([]TagStat, len(l.tags))
	for i, t := range l.tags {
		stats[i].Tag = t
	}
	for _, h := range l.hosts {
		if len(h.Tags) == 0 {
			untagged++
			continue
		}
		for _, name := range h.Tags {
			if i := tagIndex(l.tags, name); i >= 0 {
				stats[i].Hosts++
			}
		}
	}
	return stats, untagged
}

// HostsByTag returns the hosts that carry name. [Untagged] returns hosts
// with no tags.
func (l *Library) HostsByTag(name string) []model.Host {
	var out []model.Host
	for _, h := range l.Hosts() {
		if name == Untagged {
			if len(h.Tags) == 0 {
				out = append(out, h)
			}
			continue
		}
		if hasTag(h.Tags, name) {
			out = append(out, h)
		}
	}
	return out
}

// CanonicalTag returns the stored spelling of name, or the trimmed name when
// the library has no tag that matches ignoring case. An empty name stays empty.
// It does not create a tag.
func (l *Library) CanonicalTag(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	if i := tagIndex(l.tags, name); i >= 0 {
		return l.tags[i].Name
	}
	return name
}

// RenameTag renames old to new on the tag and on every host. Matching ignores
// case. Renaming onto a different existing tag fails with [ErrTagExists];
// merging is separate. The stored spelling is returned.
func (l *Library) RenameTag(from, to string) (string, error) {
	name, changed, err := l.renameTag(from, to)
	if changed {
		l.changed()
	}
	return name, err
}

// MergeTags moves every host from src onto dst and deletes src. Matching
// ignores case.
func (l *Library) MergeTags(src, dst string) error {
	changed, err := l.mergeTags(src, dst)
	if changed {
		l.changed()
	}
	return err
}

// DeleteTag removes the tag and strips it from every host. The hosts stay.
func (l *Library) DeleteTag(name string) error {
	changed, err := l.deleteTag(name)
	if changed {
		l.changed()
	}
	return err
}

// ReorderTags puts the named tags first, in the given order. Names the
// library does not know are skipped. Tags that were not named stay at the
// end, in their previous order.
func (l *Library) ReorderTags(names []string) {
	if l.reorderTags(names) {
		l.changed()
	}
}

// MoveTag swaps a tag with its neighbor. delta is -1 or +1. Moving past
// either end does nothing.
func (l *Library) MoveTag(name string, delta int) error {
	changed, err := l.moveTag(name, delta)
	if changed {
		l.changed()
	}
	return err
}

// CycleTagColor advances the tag to the next palette color and returns it.
func (l *Library) CycleTagColor(name string) (string, error) {
	color, changed, err := l.cycleTagColor(name)
	if changed {
		l.changed()
	}
	return color, err
}

// AddTags adds name to each host, creating the tag when it is new. A name
// that matches an existing tag ignoring case uses the stored spelling.
func (l *Library) AddTags(ids []model.ID, name string) error {
	changed, err := l.addTags(ids, name)
	if changed {
		l.changed()
	}
	return err
}

// RemoveTags strips name from each host. The tag itself stays, so other
// hosts can keep it.
func (l *Library) RemoveTags(ids []model.ID, name string) error {
	changed, err := l.removeTags(ids, name)
	if changed {
		l.changed()
	}
	return err
}

func (l *Library) renameTag(from, to string) (string, bool, error) {
	to = strings.TrimSpace(to)
	if to == "" {
		return "", false, fmt.Errorf("renaming tag: %w", ErrTagName)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	fromI := tagIndex(l.tags, from)
	if fromI < 0 {
		return "", false, fmt.Errorf("renaming tag: %w", ErrTagNotFound)
	}
	if toI := tagIndex(l.tags, to); toI >= 0 && toI != fromI {
		return "", false, fmt.Errorf("renaming tag: %w", ErrTagExists)
	}
	old := l.tags[fromI].Name
	if old == to {
		return old, false, nil
	}
	l.tags[fromI].Name = to
	for i := range l.hosts {
		l.hosts[i].Tags = replaceTag(l.hosts[i].Tags, old, to)
	}
	return to, true, nil
}

func (l *Library) mergeTags(src, dst string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	srcI := tagIndex(l.tags, src)
	dstI := tagIndex(l.tags, dst)
	if srcI < 0 || dstI < 0 {
		return false, fmt.Errorf("merging tags: %w", ErrTagNotFound)
	}
	if srcI == dstI {
		return false, fmt.Errorf("merging tags: %w", ErrTagExists)
	}
	from, onto := l.tags[srcI].Name, l.tags[dstI].Name
	for i := range l.hosts {
		l.hosts[i].Tags = mergeTag(l.hosts[i].Tags, from, onto)
	}
	l.tags = slices.Delete(l.tags, srcI, srcI+1)
	return true, nil
}

func (l *Library) deleteTag(name string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := tagIndex(l.tags, name)
	if i < 0 {
		return false, fmt.Errorf("deleting tag: %w", ErrTagNotFound)
	}
	gone := l.tags[i].Name
	l.tags = slices.Delete(l.tags, i, i+1)
	for hi := range l.hosts {
		l.hosts[hi].Tags = dropTag(l.hosts[hi].Tags, gone)
	}
	return true, nil
}

func (l *Library) reorderTags(names []string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	rest := slices.Clone(l.tags)
	next := make([]model.Tag, 0, len(l.tags))
	for _, name := range names {
		i := tagIndex(rest, name)
		if i < 0 {
			continue
		}
		next = append(next, rest[i])
		rest = slices.Delete(rest, i, i+1)
	}
	next = append(next, rest...)
	if tagsEqual(next, l.tags) {
		return false
	}
	l.tags = next
	return true
}

func (l *Library) moveTag(name string, delta int) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := tagIndex(l.tags, name)
	if i < 0 {
		return false, fmt.Errorf("moving tag: %w", ErrTagNotFound)
	}
	j := i + delta
	if delta == 0 || j < 0 || j >= len(l.tags) {
		return false, nil
	}
	l.tags[i], l.tags[j] = l.tags[j], l.tags[i]
	return true, nil
}

func (l *Library) cycleTagColor(name string) (string, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := tagIndex(l.tags, name)
	if i < 0 {
		return "", false, fmt.Errorf("recoloring tag: %w", ErrTagNotFound)
	}
	cur := l.tags[i].Color
	next := tagPalette[0]
	for n, c := range tagPalette {
		if strings.EqualFold(c, cur) {
			next = tagPalette[(n+1)%len(tagPalette)]
			break
		}
	}
	l.tags[i].Color = next
	return next, true, nil
}

func (l *Library) addTags(ids []model.ID, name string) (bool, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return false, fmt.Errorf("adding tag: %w", ErrTagName)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if i := tagIndex(l.tags, name); i >= 0 {
		name = l.tags[i].Name
	}
	changed := false
	for _, id := range ids {
		hi := slices.IndexFunc(l.hosts, func(h model.Host) bool { return h.ID == id })
		if hi < 0 || hasTag(l.hosts[hi].Tags, name) {
			continue
		}
		l.hosts[hi].Tags = append(l.hosts[hi].Tags, name)
		changed = true
	}
	if changed {
		l.ensureTagsLocked([]string{name})
	}
	return changed, nil
}

func (l *Library) removeTags(ids []model.ID, name string) (bool, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return false, fmt.Errorf("removing tag: %w", ErrTagName)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	changed := false
	for _, id := range ids {
		hi := slices.IndexFunc(l.hosts, func(h model.Host) bool { return h.ID == id })
		if hi < 0 || !hasTag(l.hosts[hi].Tags, name) {
			continue
		}
		l.hosts[hi].Tags = dropTag(l.hosts[hi].Tags, name)
		changed = true
	}
	return changed, nil
}

// canonicalizeLocked folds h's tags onto the stored spellings and drops
// blanks and case-only duplicates. The caller holds l.mu.
func (l *Library) canonicalizeLocked(h *model.Host) {
	var out []string
	for _, raw := range h.Tags {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if i := tagIndex(l.tags, name); i >= 0 {
			name = l.tags[i].Name
		}
		if hasTag(out, name) {
			continue
		}
		out = append(out, name)
	}
	if slices.Equal(h.Tags, out) {
		return
	}
	if len(out) == 0 {
		h.Tags = nil
		return
	}
	h.Tags = out
}

// foldLoaded merges tags that differ only by case and rewrites host tag
// lists onto the surviving spelling. It reports whether anything changed.
func (l *Library) foldLoaded() bool {
	tags, tagChanged := foldTagList(l.tags)
	if tagChanged {
		l.tags = tags
	}
	hostChanged := false
	for i := range l.hosts {
		before := slices.Clone(l.hosts[i].Tags)
		l.canonicalizeLocked(&l.hosts[i])
		if !slices.Equal(before, l.hosts[i].Tags) {
			hostChanged = true
		}
	}
	return tagChanged || hostChanged
}

func foldTagList(in []model.Tag) ([]model.Tag, bool) {
	var out []model.Tag
	changed := false
	for _, t := range in {
		t.Name = strings.TrimSpace(t.Name)
		if t.Name == "" {
			changed = true
			continue
		}
		if tagIndex(out, t.Name) >= 0 {
			changed = true
			continue
		}
		out = append(out, t)
	}
	if !changed && slices.Equal(out, in) {
		return in, false
	}
	if !changed {
		for i := range out {
			if out[i] != in[i] {
				changed = true
				break
			}
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func filterHosts(hosts []model.Host, q Query) []model.Host {
	if len(q.Tags) == 0 {
		return hosts
	}
	return slices.DeleteFunc(hosts, func(h model.Host) bool {
		return !tagsMatch(h, q.Tags, q.All)
	})
}

func tagsMatch(h model.Host, names []string, all bool) bool {
	has := func(name string) bool {
		if name == Untagged {
			return len(h.Tags) == 0
		}
		return hasTag(h.Tags, name)
	}
	if all {
		return !slices.ContainsFunc(names, func(name string) bool { return !has(name) })
	}
	return slices.ContainsFunc(names, has)
}

func oneGroup(hosts []model.Host) []Group {
	if len(hosts) == 0 {
		return nil
	}
	return []Group{{Hosts: hosts}}
}

func orderByRecent(hosts []model.Host, recent []model.ID) []model.Host {
	if len(recent) == 0 || len(hosts) < 2 {
		return hosts
	}
	rank := make(map[model.ID]int, len(recent))
	for i, id := range recent {
		rank[id] = i
	}
	missing := len(recent)
	slices.SortStableFunc(hosts, func(a, b model.Host) int {
		ra, okA := rank[a.ID]
		rb, okB := rank[b.ID]
		if !okA {
			ra = missing
		}
		if !okB {
			rb = missing
		}
		return cmp.Compare(ra, rb)
	})
	return hosts
}

func groupByTags(tags []model.Tag, hosts []model.Host) []Group {
	index := make(map[string]int, len(tags))
	groups := make([]Group, 0, len(tags))
	for _, tag := range tags {
		index[tag.Name] = len(groups)
		groups = append(groups, Group{Tag: tag})
	}
	for _, h := range hosts {
		if len(h.Tags) == 0 {
			groups = placeHost(groups, index, Untagged, h)
			continue
		}
		for _, name := range h.Tags {
			groups = placeHost(groups, index, name, h)
		}
	}
	groups = slices.DeleteFunc(groups, func(g Group) bool { return len(g.Hosts) == 0 })
	slices.SortStableFunc(groups, func(a, b Group) int {
		return cmp.Compare(boolInt(a.Tag.Name == Untagged), boolInt(b.Tag.Name == Untagged))
	})
	return groups
}

func placeHost(groups []Group, index map[string]int, name string, h model.Host) []Group {
	gi, ok := index[name]
	if !ok {
		gi = len(groups)
		index[name] = gi
		groups = append(groups, Group{Tag: model.Tag{Name: name}})
	}
	groups[gi].Hosts = append(groups[gi].Hosts, h)
	return groups
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func tagIndex(tags []model.Tag, name string) int {
	name = strings.TrimSpace(name)
	return slices.IndexFunc(tags, func(t model.Tag) bool {
		return strings.EqualFold(t.Name, name)
	})
}

func hasTag(tags []string, name string) bool {
	return slices.ContainsFunc(tags, func(t string) bool {
		return strings.EqualFold(t, name)
	})
}

func replaceTag(tags []string, old, newName string) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		if strings.EqualFold(t, old) {
			t = newName
		}
		if t != "" && !hasTag(out, t) {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mergeTag(tags []string, src, dst string) []string {
	if !hasTag(tags, src) {
		return tags
	}
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		if strings.EqualFold(t, src) {
			t = dst
		}
		if !hasTag(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func dropTag(tags []string, name string) []string {
	out := slices.DeleteFunc(slices.Clone(tags), func(t string) bool {
		return strings.EqualFold(t, name)
	})
	if len(out) == 0 {
		return nil
	}
	return out
}

func tagsEqual(a, b []model.Tag) bool {
	return slices.EqualFunc(a, b, func(x, y model.Tag) bool { return x == y })
}
