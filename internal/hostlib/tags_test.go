package hostlib

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zdva/tako/internal/model"
	"github.com/zdva/tako/internal/store"
)

func TestLibrary_FilterAnyAllAndUntagged(t *testing.T) {
	t.Parallel()
	l, _, _ := open(t)
	for _, h := range []model.Host{
		host("web", "prod"),
		host("gpu", "gpu", "prod"),
		host("loose"),
	} {
		if _, err := l.Add(h); err != nil {
			t.Fatal(err)
		}
	}
	names := func(q Query) string {
		t.Helper()
		var out []string
		for _, g := range l.Arrange(q) {
			out = append(out, g.Tag.Name+":"+strings.Join(hostNames(g.Hosts), ","))
		}
		return strings.Join(out, " ")
	}
	if got := names(Query{Tags: []string{"prod", "gpu"}}); got != "prod:web,gpu gpu:gpu" {
		t.Errorf("any = %q", got)
	}
	if got := names(Query{Tags: []string{"prod", "gpu"}, All: true}); got != "prod:gpu gpu:gpu" {
		t.Errorf("all = %q", got)
	}
	if got := names(Query{Tags: []string{Untagged}}); got != ":loose" {
		t.Errorf("untagged = %q", got)
	}
	if got := names(Query{Tags: []string{Untagged, "prod"}, All: true}); got != "" {
		t.Errorf("untagged and prod = %q, want nothing", got)
	}
	stats, untagged := l.TagStats()
	if untagged != 1 || len(stats) != 2 || stats[0].Hosts != 2 || stats[1].Hosts != 1 {
		t.Errorf("stats = %+v untagged %d", stats, untagged)
	}
}

func TestLibrary_RenameMergeDeleteReorder(t *testing.T) {
	t.Parallel()
	l, _, _ := open(t)
	web, err := l.Add(host("web", "prod"))
	if err != nil {
		t.Fatal(err)
	}
	gpu, err := l.Add(host("gpu", "gpu", "prod"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Add(host("db", "data")); err != nil {
		t.Fatal(err)
	}
	color := l.TagColor("prod")
	got, err := l.RenameTag("PROD", "production")
	if err != nil || got != "production" {
		t.Fatalf("rename = %q, %v", got, err)
	}
	if _, err := l.RenameTag("production", "gpu"); !errors.Is(err, ErrTagExists) {
		t.Fatalf("rename onto an existing tag: %v", err)
	}
	web, _ = l.Get(web.ID)
	gpu, _ = l.Get(gpu.ID)
	if !slices.Equal(web.Tags, []string{"production"}) || !slices.Equal(gpu.Tags, []string{"gpu", "production"}) {
		t.Fatalf("after rename web %v gpu %v", web.Tags, gpu.Tags)
	}
	if l.TagColor("production") != color {
		t.Fatalf("color = %q, want %q", l.TagColor("production"), color)
	}
	if err := l.MergeTags("gpu", "production"); err != nil {
		t.Fatal(err)
	}
	gpu, _ = l.Get(gpu.ID)
	if !slices.Equal(gpu.Tags, []string{"production"}) || l.TagColor("gpu") != "" {
		t.Fatalf("after merge tags %v, gpu color %q", gpu.Tags, l.TagColor("gpu"))
	}
	if err := l.DeleteTag("data"); err != nil {
		t.Fatal(err)
	}
	db, ok := l.Get(mustID(t, l, "db"))
	if !ok || db.Tags != nil {
		t.Fatalf("deleted tag still on host: %+v", db.Tags)
	}
	if _, err := l.Add(host("a", "zeta")); err != nil {
		t.Fatal(err)
	}
	l.ReorderTags([]string{"zeta", "production"})
	var order []string
	for _, tag := range l.Tags() {
		order = append(order, tag.Name)
	}
	if strings.Join(order, ",") != "zeta,production" {
		t.Fatalf("order = %v", order)
	}
	if err := l.MoveTag("production", -1); err != nil {
		t.Fatal(err)
	}
	order = order[:0]
	for _, tag := range l.Tags() {
		order = append(order, tag.Name)
	}
	if strings.Join(order, ",") != "production,zeta" {
		t.Fatalf("after move = %v", order)
	}
}

func TestLibrary_TagCaseFoldsToOneTag(t *testing.T) {
	t.Parallel()
	l, _, _ := open(t)
	first, err := l.Add(host("a", "Prod", "prod", " Prod "))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(first.Tags, []string{"Prod"}) {
		t.Fatalf("first tags = %v", first.Tags)
	}
	second, err := l.Add(host("b", "PROD"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(second.Tags, []string{"Prod"}) || len(l.Tags()) != 1 {
		t.Fatalf("second %v, library tags %+v", second.Tags, l.Tags())
	}
	if err := l.AddTags([]model.ID{second.ID}, "prod"); err != nil {
		t.Fatal(err)
	}
	second, _ = l.Get(second.ID)
	if !slices.Equal(second.Tags, []string{"Prod"}) {
		t.Fatalf("adding the same tag again = %v", second.Tags)
	}
	ids := []model.ID{first.ID, second.ID}
	if err := l.AddTags(ids, "gpu"); err != nil {
		t.Fatal(err)
	}
	if err := l.RemoveTags(ids[:1], "GPU"); err != nil {
		t.Fatal(err)
	}
	first, _ = l.Get(first.ID)
	second, _ = l.Get(second.ID)
	if slices.Contains(first.Tags, "gpu") || !slices.Contains(second.Tags, "gpu") {
		t.Fatalf("batch edit first %v second %v", first.Tags, second.Tags)
	}
}

func TestLibrary_OldFileLoadsAndCaseDuplicatesFold(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "hosts.json")
	const original = `{
  "version": 1,
  "hosts": [
    {"id": "h_1", "name": "web", "addr": "10.0.0.1", "user": "u", "tags": ["prod", "gpu"]}
  ],
  "tags": [
    {"name": "prod", "color": "#A36E16"},
    {"name": "gpu", "color": "#0C8F99"}
  ]
}
`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Open(store.Doc{Path: path}, nil, func(err error) { t.Errorf("save: %v", err) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	got, ok := l.Get("h_1")
	if !ok || !slices.Equal(got.Tags, []string{"prod", "gpu"}) {
		t.Fatalf("loaded tags = %v, %v", got.Tags, ok)
	}
	l.Flush()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != original {
		t.Fatalf("canonical file was rewritten:\n%s", data)
	}

	folded := filepath.Join(dir, "folded.json")
	const mixed = `{
  "version": 1,
  "hosts": [
    {"id": "h_1", "name": "web", "addr": "10.0.0.1", "user": "u", "tags": ["Prod"]},
    {"id": "h_2", "name": "db", "addr": "10.0.0.2", "user": "u", "tags": ["prod", "PROD"]}
  ],
  "tags": [
    {"name": "Prod", "color": "#A36E16"},
    {"name": "prod", "color": "#000000"}
  ]
}
`
	if err := os.WriteFile(folded, []byte(mixed), 0o600); err != nil {
		t.Fatal(err)
	}
	l2, err := Open(store.Doc{Path: folded}, nil, func(err error) { t.Errorf("save: %v", err) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l2.Close)
	if tags := l2.Tags(); len(tags) != 1 || tags[0].Name != "Prod" || tags[0].Color != "#A36E16" {
		t.Fatalf("folded tags = %+v", tags)
	}
	db, ok := l2.Get("h_2")
	if !ok || !slices.Equal(db.Tags, []string{"Prod"}) {
		t.Fatalf("folded host tags = %v", db.Tags)
	}
}

func TestLibrary_RecentOrderAndFlatList(t *testing.T) {
	t.Parallel()
	l, _, _ := open(t)
	var ids []model.ID
	for _, name := range []string{"a", "b", "c"} {
		h, err := l.Add(host(name, "prod"))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, h.ID)
	}
	flat := l.Arrange(Query{By: GroupFlat})
	if len(flat) != 1 || strings.Join(hostNames(flat[0].Hosts), ",") != "a,b,c" {
		t.Fatalf("flat = %+v", hostNames(flat[0].Hosts))
	}
	recent := l.Arrange(Query{By: GroupRecent, Recent: []model.ID{ids[1], ids[2]}})
	if got := strings.Join(hostNames(recent[0].Hosts), ","); got != "b,c,a" {
		t.Fatalf("recent = %s", got)
	}
}

func mustID(t *testing.T, l *Library, name string) model.ID {
	t.Helper()
	for _, h := range l.Hosts() {
		if h.Name == name {
			return h.ID
		}
	}
	t.Fatalf("no host %s", name)
	return ""
}

func TestLibrary_UpdateFoldsCase(t *testing.T) {
	t.Parallel()
	l, _, _ := open(t)
	a, err := l.Add(host("a", "prod"))
	if err != nil {
		t.Fatal(err)
	}
	a.Tags = append(a.Tags, "PROD")
	if got := l.CanonicalTag("PROD"); got != "prod" {
		t.Fatalf("before update canonical %q", got)
	}
	if err := l.Update(a); err != nil {
		t.Fatal(err)
	}
	a, _ = l.Get(a.ID)
	if !slices.Equal(a.Tags, []string{"prod"}) || len(l.Tags()) != 1 {
		t.Fatalf("tags %v library %+v", a.Tags, l.Tags())
	}
}
