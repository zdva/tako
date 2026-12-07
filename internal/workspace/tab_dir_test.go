package workspace

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"

	"github.com/zdva/tako/internal/inputbus"
	"github.com/zdva/tako/internal/model"
	"github.com/zdva/tako/internal/session"
)

// localShells skips where a POSIX shell's working directory cannot be read
// back from the process. The assertions below are the ones that fail if
// Duplicate trusts only OSC 7, or if New tab follows the current folder.
func localShells(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the local shell's directory is read from the process")
	}
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("/bin/sh is not available")
	}
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("ENV", "")
	t.Setenv("BASH_ENV", "")
}

func newLocalModel(t *testing.T) *Model {
	t.Helper()
	bus := inputbus.New(t.Context())
	t.Cleanup(bus.Close)
	// Exit callbacks arrive on the terminal's goroutine. Running them inline
	// would edit the model while Close does. They are not needed here.
	m := New(Deps{
		Ctx:        t.Context(),
		Bus:        bus,
		NewSession: func(model.Host) *session.Session { return nil },
		Host:       func(model.ID) (model.Host, bool) { return model.Host{}, false },
		Theme:      terminal.LightTheme,
		Post:       func(func()) {},
	})
	t.Cleanup(m.Close)
	return m
}

func TestLocalTabs_NewTabStartsAtHome(t *testing.T) {
	localShells(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	here := t.TempDir()
	m := newLocalModel(t)
	b, err := m.OpenLocal(here)
	if err != nil {
		t.Fatal(err)
	}
	tab := b.ActiveTab()
	waitLocalCwd(t, tab, here)
	if err := m.AddTab(b); err != nil {
		t.Fatal(err)
	}
	fresh := b.ActiveTab()
	if fresh == tab {
		t.Fatal("AddTab did not open a tab")
	}
	if fresh.startDir != "" {
		t.Fatalf("new tab recorded %q; it must start at the machine default", fresh.startDir)
	}
	waitLocalCwd(t, fresh, home)
	if cwd, ok := fresh.local.Cwd(); ok && sameLocalDir(cwd, here) {
		t.Fatalf("new tab started in the current folder %q", cwd)
	}
}

func TestLocalTabs_DuplicateUsesTheProcessDirectoryWhenOSC7IsAbsent(t *testing.T) {
	localShells(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := t.TempDir()
	m := newLocalModel(t)
	b, err := m.OpenLocal("")
	if err != nil {
		t.Fatal(err)
	}
	tab := b.ActiveTab()
	waitLocalCwd(t, tab, home)
	waitLocalPrompt(t, tab)
	if reported := tab.Term.Dir(); reported != "" {
		t.Fatalf("shell reported %q; this test needs a shell that does not send OSC 7", reported)
	}
	tab.Term.Send([]byte("cd " + quoteSh(elsewhere) + "\r"))
	waitLocalCwd(t, tab, elsewhere)
	if reported := tab.Term.Dir(); reported != "" {
		t.Fatalf("cd was reported as %q; the missing-OSC-7 fallback was not tested", reported)
	}
	if got := tab.Dir(); got != "" {
		t.Fatalf("Dir() = %q without OSC 7 or a start directory; want empty (the old duplicate would go home)", got)
	}
	if got := tab.shellDir(); !sameLocalDir(got, elsewhere) {
		t.Fatalf("shellDir = %q, want %q", got, elsewhere)
	}
	if err := m.DuplicateTab(b); err != nil {
		t.Fatal(err)
	}
	dup := b.ActiveTab()
	if dup == tab {
		t.Fatal("DuplicateTab did not open a tab")
	}
	waitLocalCwd(t, dup, elsewhere)
	if cwd, ok := dup.local.Cwd(); ok && sameLocalDir(cwd, home) {
		t.Fatal("duplicate started at home even though the process directory was known")
	}
}

func TestLocalTabs_DuplicatePrefersOSC7OverTheProcessDirectory(t *testing.T) {
	localShells(t)
	here := t.TempDir()
	reported := t.TempDir()
	m := newLocalModel(t)
	b, err := m.OpenLocal(here)
	if err != nil {
		t.Fatal(err)
	}
	tab := b.ActiveTab()
	waitLocalCwd(t, tab, here)
	feedOSC7(t, tab, reported)
	if cwd, ok := tab.local.Cwd(); !ok || !sameLocalDir(cwd, here) {
		t.Fatalf("process cwd = %q (ok %v), want to stay in %q", cwd, ok, here)
	}
	if got := tab.shellDir(); !sameLocalDir(got, reported) {
		t.Fatalf("shellDir = %q, want the OSC 7 path %q", got, reported)
	}
	if err := m.DuplicateTab(b); err != nil {
		t.Fatal(err)
	}
	waitLocalCwd(t, b.ActiveTab(), reported)
}

func TestShellDir_FallsBackToTheStartDirectory(t *testing.T) {
	tab := &Tab{startDir: "/srv/app"}
	if got := tab.shellDir(); got != "/srv/app" {
		t.Fatalf("shellDir = %q", got)
	}
	if got := (&Tab{}).shellDir(); got != "" {
		t.Fatalf("unknown directory = %q", got)
	}
}

func feedOSC7(t *testing.T, tab *Tab, dir string) {
	t.Helper()
	tab.Term.Feed([]byte("\x1b]7;file://localhost" + dir + "\x07"))
	if got := tab.Dir(); !sameLocalDir(got, dir) && got != dir {
		t.Fatalf("Dir() = %q, want %q", got, dir)
	}
}

func waitLocalCwd(t *testing.T, tab *Tab, want string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	var last string
	var ok bool
	for time.Now().Before(deadline) {
		last, ok = tab.local.Cwd()
		if ok && sameLocalDir(last, want) {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("cwd = %q (ok %v), want %q; screen %q", last, ok, want, tab.Term.Text())
}

// termSeq matches a control sequence a shell prints while starting.
var termSeq = regexp.MustCompile(`\x1b(?:\[[0-9;?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[^[\]])`)

func waitLocalPrompt(t *testing.T, tab *Tab) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		s := termSeq.ReplaceAllString(tab.Term.Text(), "")
		s = strings.TrimRight(s, " \t\r\n")
		if s != "" {
			switch s[len(s)-1] {
			case '$', '%', '#', '>':
				return
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("no shell prompt: %q", tab.Term.Text())
}

func sameLocalDir(a, b string) bool {
	ar, errA := filepath.EvalSymlinks(a)
	br, errB := filepath.EvalSymlinks(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return ar == br
}

func quoteSh(p string) string {
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}
