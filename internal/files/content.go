package files

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/zdva/tako/internal/transfer"
)

// Content is a file small enough to show in the file manager. Data keeps
// the bytes as they are on disk, including a NUL or bytes that are not
// UTF-8. Hash is the hex SHA-256 of Data. Size is len(Data). Mode is the
// mode Stat reported, which may be zero when the file system does not say.
type Content struct {
	Data []byte
	Hash string
	Size int64
	Mode fs.FileMode
}

// ReadFile reads path from ep when it is no larger than limit. A
// non-positive limit means [MaxOpenBytes]. A directory and a file over the
// limit are refused. The bytes are not checked for text: [OpenText] does
// that for the editor buffer.
func ReadFile(ctx context.Context, ep transfer.Endpoint, path string, limit int64) (Content, error) {
	if limit <= 0 {
		limit = MaxOpenBytes
	}
	if err := context.Cause(ctx); err != nil {
		return Content{}, fmt.Errorf("opening %s: %w", path, err)
	}
	sys := ep.FS()
	info, err := sys.Stat(path)
	if err != nil {
		return Content{}, fmt.Errorf("opening %s: %w", path, err)
	}
	if info.IsDir() {
		return Content{}, fmt.Errorf("opening %s: %w", path, errNotFile)
	}
	if info.Size() > limit {
		return Content{}, fmt.Errorf("opening %s: %w", path, ErrTooLarge)
	}
	f, err := sys.Open(path)
	if err != nil {
		return Content{}, fmt.Errorf("opening %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	data, err := readLimit(f, limit)
	if err != nil {
		return Content{}, fmt.Errorf("opening %s: %w", path, err)
	}
	return Content{Data: data, Hash: sum(data), Size: int64(len(data)), Mode: info.Mode()}, nil
}

// IsBinary reports a file the text editor will not open: it contains a
// NUL, or it is not valid UTF-8. A NUL is valid UTF-8 and is still binary.
func IsBinary(data []byte) bool { return bytesBinary(data) }

// IsImageName reports a file the file manager shows as a picture, by its
// extension: png, jpg, jpeg, gif, webp and svg.
func IsImageName(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return true
	default:
		return false
	}
}
