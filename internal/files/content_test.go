package files_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zdva/tako/internal/files"
	"github.com/zdva/tako/internal/transfer"
)

func TestReadFile_KeepsBinaryBytesAndMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.bin")
	body := []byte{'a', 0, 'b'}
	if err := os.WriteFile(path, body, 0o444); err != nil {
		t.Fatal(err)
	}
	got, err := files.ReadFile(t.Context(), transfer.Local(), path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Data) != string(body) || got.Size != int64(len(body)) {
		t.Fatalf("content = %q size %d", got.Data, got.Size)
	}
	if got.Mode.Perm()&0o222 != 0 {
		t.Fatalf("mode = %v, want no write bits", got.Mode)
	}
	if !files.IsBinary(got.Data) {
		t.Fatal("a NUL was treated as text")
	}
}

func TestIsImageName_KnownExtensionsOnly(t *testing.T) {
	for _, name := range []string{"a.PNG", "b.jpg", "c.jpeg", "d.gif", "e.webp", "f.svg"} {
		if !files.IsImageName(name) {
			t.Errorf("%s should be an image", name)
		}
	}
	for _, name := range []string{"a.txt", "b.go", "c.png.bak", "Makefile"} {
		if files.IsImageName(name) {
			t.Errorf("%s should not be an image", name)
		}
	}
}
