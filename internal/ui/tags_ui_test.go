package ui_test

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/zdva/tako/internal/model"
)

func TestTags_FilterGroupingAndPalette(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.addHost("web-01", "prod")
	h.addHost("db-01", "data")
	h.addHost("gpu-01", "gpu", "prod")
	h.addHost("loose")
	h.tt.Frame()
	if h.tt.HasText("Tag sync") || h.tt.HasText("Tag sync on") {
		t.Fatal("tag sync is shown before any host is connected")
	}
	if got := countText(h, "gpu-01"); got != 2 {
		t.Fatalf("gpu-01 is listed %d times, want it under both tags", got)
	}
	h.shot("sidebar-tags")

	h.click("Filter prod")
	h.tt.Frame()
	if h.tt.HasText("db-01") || h.tt.HasText("loose") {
		t.Fatalf("any-match kept other hosts: %v", h.tt.Texts())
	}
	if !h.tt.HasText("web-01") || !h.tt.HasText("gpu-01") {
		t.Fatal("prod hosts were hidden")
	}
	h.click("All tags")
	h.tt.Frame()
	h.click("Filter gpu")
	h.tt.Frame()
	if h.tt.HasText("web-01") || !h.tt.HasText("gpu-01") {
		t.Fatalf("all-match = %v", h.tt.Texts())
	}
	h.click("Clear filters")
	h.tt.Frame()
	h.click("Filter Untagged")
	h.tt.Frame()
	if h.tt.HasText("web-01") || !h.tt.HasText("loose") {
		t.Fatalf("untagged filter = %v", h.tt.Texts())
	}
	h.click("Clear filters")
	h.click("All hosts")
	h.tt.Frame()
	if got := countText(h, "gpu-01"); got != 1 {
		t.Fatalf("flat list shows gpu-01 %d times", got)
	}

	h.press("palette")
	h.waitText("Commands")
	h.tt.Type("#data")
	h.waitText("Filter by data")
	h.click("Filter by data")
	h.tt.Frame()
	if h.tt.HasText("web-01") || !h.tt.HasText("db-01") {
		t.Fatalf("palette filter = %v", h.tt.Texts())
	}
}

func TestTags_CollapsedGroupSurvivesRestart(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.addHost("web-01", "prod")
	h.tt.Frame()
	h.click("prod")
	h.tt.Frame()
	if h.tt.HasText("web-01") {
		t.Fatal("clicking the group did not collapse it")
	}
	h.restart()
	if h.tt.HasText("web-01") {
		t.Fatal("the folded group was open after restart")
	}
	h.click("prod")
	h.waitText("web-01")
}

func TestTags_ManagerRenameRecolorReorderDelete(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.addHost("web-01", "prod")
	h.addHost("gpu-01", "gpu")
	h.press("settings")
	h.waitText("Appearance")
	h.click("Tags")
	h.waitText("1 host")
	h.shot("tag-manager")

	before := h.app.Library.TagColor("prod")
	h.click("Recolor prod")
	h.tt.Frame()
	if got := h.app.Library.TagColor("prod"); got == "" || got == before {
		t.Fatalf("color %q did not change from %q", got, before)
	}
	h.click("Move gpu up")
	h.tt.Frame()
	if names := tagNames(h); names[0] != "gpu" || names[1] != "prod" {
		t.Fatalf("order = %v", names)
	}
	h.click("Rename prod")
	h.waitText("Save name")
	h.replaceField("New name for prod", "production")
	h.click("Save name")
	h.waitText("production")
	web := hostByName(t, h, "web-01")
	if !slices.Equal(web.Tags, []string{"production"}) {
		t.Fatalf("rename did not reach the host: %v", web.Tags)
	}
	h.click("Delete gpu")
	h.waitText("Delete gpu from every host?")
	h.click("Delete gpu")
	h.tt.Frame()
	gpu := hostByName(t, h, "gpu-01")
	if gpu.Tags != nil || h.app.Library.TagColor("gpu") != "" {
		t.Fatalf("gpu tag remains: %v color %q", gpu.Tags, h.app.Library.TagColor("gpu"))
	}
}

func TestTags_BatchSelectAndAutocomplete(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.addHost("web-01", "prod")
	h.addHost("db-01", "data")
	h.addHost("gpu-01", "gpu", "prod")
	h.tt.Frame()
	if err := h.tt.ClickWith(ui.Cmd, "web-01"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	if err := h.tt.ClickWith(ui.Shift, "db-01"); err != nil {
		t.Fatal(err)
	}
	h.waitText("3 selected")
	h.shot("batch-tags")
	if err := h.tt.RightClick("db-01"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	if err := h.tt.ChooseMenuItem("Tags", "gpu"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	for _, name := range []string{"web-01", "gpu-01", "db-01"} {
		if !slices.Contains(hostByName(t, h, name).Tags, "gpu") {
			t.Fatalf("%s did not gain gpu: %v", name, hostByName(t, h, name).Tags)
		}
	}

	if err := h.tt.RightClick("db-01"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	if err := h.tt.ChooseMenuItem("Edit"); err != nil {
		t.Fatal(err)
	}
	h.waitText("Save and connect")
	h.typeInto("Add tag", "PROD")
	h.waitText("Use tag prod")
	h.tt.Key(0, ui.KeyEnter)
	h.tt.Frame()
	h.click("Save and connect")
	h.waitFor("prod folded onto db-01", func() bool {
		return slices.Contains(hostByName(t, h, "db-01").Tags, "prod")
	})
	if slices.Contains(hostByName(t, h, "db-01").Tags, "PRO") {
		t.Fatal("PROD was stored as its own tag")
	}
}

func TestTags_ConnectSyncAndTabs(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.addHost("web-01", "prod")
	h.addHost("web-02", "prod")
	h.tt.Frame()
	if h.tt.HasText("Tag sync") {
		t.Fatal("tag sync is shown before the hosts are connected")
	}
	if err := h.tt.RightClick("prod"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	if err := h.tt.ChooseMenuItem("Open all 2 hosts", "As tiled blocks"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		h.waitText("Trust and connect")
		h.click("Trust and connect")
		h.tt.Advance(time.Second)
		h.tt.Frame()
	}
	h.waitFor("two blocks", func() bool { return h.connected(2) && len(h.app.Model.Blocks()) == 2 })
	h.waitText("Tag sync")
	h.shot("connect-tag")
	h.click("Sync prod")
	h.tt.Frame()
	if h.app.Model.SyncedCount() != 2 || !h.tt.HasText("Tag sync on") {
		t.Fatalf("tag sync count %d, screen %v", h.app.Model.SyncedCount(), h.tt.Texts())
	}
	h.press("palette")
	h.waitText("Commands")
	h.tt.Type("prod")
	h.waitText("Stop syncing hosts tagged prod")
	h.click("Stop syncing hosts tagged prod")
	h.tt.Frame()
	if h.app.Model.SyncedCount() != 0 || !h.tt.HasText("Tag sync") || h.tt.HasText("Tag sync on") {
		t.Fatalf("palette did not turn tag sync off: count %d, screen %v", h.app.Model.SyncedCount(), h.tt.Texts())
	}
	h.click("Sync prod")
	h.tt.Frame()

	if err := h.tt.RightClick("prod"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	if err := h.tt.ChooseMenuItem("Open all 2 hosts", "As tabs"); err != nil {
		t.Fatal(err)
	}
	h.waitText("Show the grid")
	h.shot("connect-tag-tabs")
	h.click("Show the grid")
	h.waitGone("Show the grid")

	h.press("palette")
	h.waitText("Commands")
	h.tt.Type("prod")
	h.waitText("Connect prod as tiles")
	h.click("Connect prod as tabs")
	h.waitText("Show the grid")
}

func countText(h *harness, s string) int {
	n := 0
	for _, got := range h.tt.Texts() {
		if got == s {
			n++
		}
	}
	return n
}

func tagNames(h *harness) []string {
	var names []string
	for _, t := range h.app.Library.Tags() {
		names = append(names, t.Name)
	}
	return names
}

func hostByName(t *testing.T, h *harness, name string) model.Host {
	t.Helper()
	for _, host := range h.app.Library.Hosts() {
		if host.Name == name {
			return host
		}
	}
	t.Fatalf("no host %s", name)
	return model.Host{}
}
