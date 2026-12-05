package files_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zdva/tako/internal/files"
	"github.com/zdva/tako/internal/transfer"
	"github.com/zdva/tako/internal/transport"
)

func TestOpenText_ReadsUTF8AndKeepsLineEndings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	body := "a\r\nb\r\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := files.OpenText(t.Context(), transfer.Local(), path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Data != body {
		t.Fatalf("data = %q", got.Data)
	}
	if got.Hash != sum([]byte(body)) {
		t.Fatalf("hash = %s", got.Hash)
	}
}

func TestOpenText_RejectsBinaryNULAndInvalidUTF8(t *testing.T) {
	dir := t.TempDir()
	for _, body := range [][]byte{{'a', 0, 'b'}, {0xff, 0xfe, 'x'}} {
		path := filepath.Join(dir, hex.EncodeToString(body))
		if err := os.WriteFile(path, body, 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := files.OpenText(t.Context(), transfer.Local(), path, files.MaxOpenBytes)
		if !errors.Is(err, files.ErrBinary) {
			t.Fatalf("OpenText(%q) = %v, want binary", body, err)
		}
	}
}

func TestOpenText_RejectsOverTheLimitWithoutReadingItAll(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.txt")
	if err := os.WriteFile(path, bytes.Repeat([]byte("abc"), 40), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := files.OpenText(t.Context(), transfer.Local(), path, 8)
	if !errors.Is(err, files.ErrTooLarge) {
		t.Fatalf("err = %v, want too large", err)
	}
}

func TestOpenText_RejectsADirectory(t *testing.T) {
	dir := t.TempDir()
	_, err := files.OpenText(t.Context(), transfer.Local(), dir, 0)
	if err == nil || errors.Is(err, files.ErrBinary) {
		t.Fatalf("err = %v", err)
	}
}

func TestOpenText_Canceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := files.OpenText(ctx, transfer.Local(), filepath.Join(t.TempDir(), "nope"), 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestSaveText_PreservesLineEndingsAndLeavesNoPartFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	original := "a\r\nb\r\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	opened, err := files.OpenText(t.Context(), transfer.Local(), path, 0)
	if err != nil {
		t.Fatal(err)
	}
	next := "a\r\nchanged\r\n"
	sum, err := files.SaveText(t.Context(), transfer.Local(), path, next, opened.Hash)
	if err != nil {
		t.Fatal(err)
	}
	if sum != hashOf(next) {
		t.Fatalf("returned hash = %s", sum)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != next {
		t.Fatalf("saved = %q", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tako-part") || strings.HasPrefix(e.Name(), ".tako-edit-") {
			t.Fatalf("left %s behind", e.Name())
		}
	}
}

func TestSaveText_ConflictLeavesTheFileUntouched(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	opened, err := files.OpenText(t.Context(), transfer.Local(), path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = files.SaveText(t.Context(), transfer.Local(), path, "three", opened.Hash)
	var conflict *files.ConflictError
	if !errors.As(err, &conflict) || !errors.Is(err, files.ErrConflict) {
		t.Fatalf("err = %v, want a conflict", err)
	}
	if conflict.Want != opened.Hash || conflict.Have == opened.Hash || conflict.Have == "" {
		t.Fatalf("conflict = %+v", conflict)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "two" {
		t.Fatalf("file = %q, want the disk version", got)
	}
	// Overwrite is a save that expects the hash now on disk.
	if _, err := files.SaveText(t.Context(), transfer.Local(), path, "three", conflict.Have); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(path)
	if err != nil || string(got) != "three" {
		t.Fatalf("after overwrite: %q, %v", got, err)
	}
}

func TestSaveText_MissingFileWithAHashIsAConflict(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gone.txt")
	_, err := files.SaveText(t.Context(), transfer.Local(), path, "x", "abc")
	if !errors.Is(err, files.ErrConflict) {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("created the file anyway: %v", statErr)
	}
}

func TestSaveText_CreatesWhenNothingIsExpected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.txt")
	if _, err := files.SaveText(t.Context(), transfer.Local(), path, "hi\n", ""); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "hi\n" {
		t.Fatalf("created = %q, %v", got, err)
	}
}

func TestSaveText_RemoteWindowsPathsUseFSJoin(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	notePath := filepath.Join(work, "note.txt")
	if err := os.WriteFile(notePath, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	sys := &winFS{root: root, base: transfer.Local().FS()}
	ep := hashFS{fs: sys}
	virtual := `C:\work\note.txt`
	opened, err := files.OpenText(t.Context(), ep, virtual, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := files.SaveText(t.Context(), ep, virtual, "new\r\n", opened.Hash); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(notePath)
	if err != nil || string(got) != "new\r\n" {
		t.Fatalf("saved = %q, %v", got, err)
	}
	for _, p := range sys.writes {
		if !strings.HasPrefix(p, `C:\work\`) || strings.Contains(p, ".tako-part") {
			t.Fatalf("wrote %q, want a same-directory temp via Join", p)
		}
		if strings.Contains(p, "/") {
			t.Fatalf("wrote %q with a slash; Join should keep backslashes", p)
		}
	}
	if len(sys.writes) == 0 {
		t.Fatal("SaveText did not create a temp file")
	}
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func hashOf(s string) string { return sum([]byte(s)) }

// hashFS hashes by reading the file, the way a remote endpoint does when
// it cannot run sha256sum.
type hashFS struct{ fs transport.FS }

func (e hashFS) FS() transport.FS { return e.fs }

func (e hashFS) Hash(_ context.Context, path string) (string, error) {
	f, err := e.fs.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// winFS is a remote file system whose paths use backslashes. Operations are
// translated onto base, which is a real directory; the paths the caller
// passes are kept so a test can see that Join was used.
type winFS struct {
	base   transport.FS
	root   string
	writes []string
}

func (w *winFS) toOS(p string) string {
	p = strings.TrimPrefix(p, `C:`)
	p = strings.ReplaceAll(p, `\`, string(os.PathSeparator))
	p = strings.TrimPrefix(p, string(os.PathSeparator))
	if p == "" {
		return w.root
	}
	return filepath.Join(w.root, p)
}

func (w *winFS) Join(elem ...string) string {
	var parts []string
	for _, e := range elem {
		for p := range strings.SplitSeq(e, `\`) {
			switch p {
			case "", ".":
			case "..":
				if len(parts) > 0 {
					parts = parts[:len(parts)-1]
				}
			default:
				parts = append(parts, p)
			}
		}
	}
	if len(parts) == 0 {
		return `\`
	}
	return strings.Join(parts, `\`)
}

func (w *winFS) Open(name string) (transport.File, error) { return w.base.Open(w.toOS(name)) }

func (w *winFS) OpenFile(name string, flag int) (transport.File, error) {
	if flag&os.O_WRONLY != 0 || flag&os.O_RDWR != 0 {
		w.writes = append(w.writes, name)
	}
	return w.base.OpenFile(w.toOS(name), flag)
}

func (w *winFS) Stat(name string) (os.FileInfo, error) { return w.base.Stat(w.toOS(name)) }

func (w *winFS) ReadDir(name string) ([]os.FileInfo, error) { return w.base.ReadDir(w.toOS(name)) }

func (w *winFS) MkdirAll(name string) error { return w.base.MkdirAll(w.toOS(name)) }

func (w *winFS) Remove(name string) error { return w.base.Remove(w.toOS(name)) }

func (w *winFS) Rename(oldName, newName string) error {
	return w.base.Rename(w.toOS(oldName), w.toOS(newName))
}

func (w *winFS) Home() (string, error) { return `C:\`, nil }

func (w *winFS) Close() error { return nil }
