package files

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/zdva/tako/internal/transfer"
	"github.com/zdva/tako/internal/transport"
)

// MaxOpenBytes is the most the editor will load. Larger files are left to
// the transfer queue. It is not a setting.
const MaxOpenBytes = 8 << 20

// Errors callers branch on. Wrap them with %w.
var (
	// ErrTooLarge means the file is over [MaxOpenBytes] (or the limit passed
	// to [OpenText]).
	ErrTooLarge = errors.New("file is larger than the editor limit")
	// ErrBinary means the file contains a NUL or is not valid UTF-8.
	ErrBinary = errors.New("file is not UTF-8 text")
	// ErrConflict means the file on disk is not the version that was opened.
	ErrConflict = errors.New("file changed since it was opened")
)

// ConflictError is a failed save whose hash did not match. Have is the hash
// on disk now (empty when the file is gone); Want is the hash the save
// expected.
type ConflictError struct {
	Path       string
	Have, Want string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("saving %s: %s", e.Path, ErrConflict.Error())
}

// Is makes errors.Is(err, ErrConflict) true.
func (e *ConflictError) Is(target error) bool { return target == ErrConflict }

// Text is a file the editor can show.
type Text struct {
	// Data is the file's bytes as text, line endings included.
	Data string
	// Hash is the hex SHA-256 of Data.
	Hash string
}

// OpenText reads path from ep when it is UTF-8 text no larger than limit.
// A non-positive limit means [MaxOpenBytes]. A directory, a file over the
// limit, a NUL and any byte sequence that is not valid UTF-8 are refused
// before a buffer is built from Data.
func OpenText(ctx context.Context, ep transfer.Endpoint, path string, limit int64) (Text, error) {
	if limit <= 0 {
		limit = MaxOpenBytes
	}
	if err := context.Cause(ctx); err != nil {
		return Text{}, fmt.Errorf("opening %s: %w", path, err)
	}
	sys := ep.FS()
	info, err := sys.Stat(path)
	if err != nil {
		return Text{}, fmt.Errorf("opening %s: %w", path, err)
	}
	if info.IsDir() {
		return Text{}, fmt.Errorf("opening %s: %w", path, errNotFile)
	}
	if info.Size() > limit {
		return Text{}, fmt.Errorf("opening %s: %w", path, ErrTooLarge)
	}
	f, err := sys.Open(path)
	if err != nil {
		return Text{}, fmt.Errorf("opening %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	data, err := readLimit(f, limit)
	if err != nil {
		return Text{}, fmt.Errorf("opening %s: %w", path, err)
	}
	if bytesBinary(data) {
		return Text{}, fmt.Errorf("opening %s: %w", path, ErrBinary)
	}
	return Text{Data: string(data), Hash: sum(data)}, nil
}

var errNotFile = errors.New("not a file")

func readLimit(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}
	return data, nil
}

func bytesBinary(data []byte) bool {
	return bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data)
}

func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// SaveText writes text to path when the file's hash is still expected.
// An empty expected hash creates a file that is not there yet; any other
// mismatch, including a file that disappeared, returns a [ConflictError]
// and leaves the file untouched. The bytes are written to a temporary file
// in the same directory and renamed into place. text is written as it is,
// line endings included.
func SaveText(ctx context.Context, ep transfer.Endpoint, path, text, expected string) (string, error) {
	if err := context.Cause(ctx); err != nil {
		return "", fmt.Errorf("saving %s: %w", path, err)
	}
	if err := expectHash(ctx, ep, path, expected); err != nil {
		return "", err
	}
	sys := ep.FS()
	tmp, err := tempPath(sys, path)
	if err != nil {
		return "", fmt.Errorf("saving %s: %w", path, err)
	}
	if err := writeNew(sys, tmp, text); err != nil {
		_ = sys.Remove(tmp)
		return "", fmt.Errorf("saving %s: %w", path, err)
	}
	if err := sys.Rename(tmp, path); err != nil {
		_ = sys.Remove(tmp)
		return "", fmt.Errorf("saving %s: %w", path, err)
	}
	return sum([]byte(text)), nil
}

// expectHash returns a [ConflictError] when path is not the version expected.
func expectHash(ctx context.Context, ep transfer.Endpoint, path, expected string) error {
	have, err := ep.Hash(ctx, path)
	switch {
	case err == nil && have == expected:
		return nil
	case err == nil:
		return &ConflictError{Path: path, Have: have, Want: expected}
	case missing(err) && expected == "":
		return nil
	case missing(err):
		return &ConflictError{Path: path, Want: expected}
	default:
		return fmt.Errorf("saving %s: %w", path, err)
	}
}

func tempPath(sys transport.FS, path string) (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("temporary name: %w", err)
	}
	name := ".tako-edit-" + hex.EncodeToString(buf[:])
	return sys.Join(parentOf(sys, path), name), nil
}

// parentOf is the directory holding path, in the file system's own spelling.
func parentOf(sys transport.FS, path string) string {
	parent := sys.Join(path, "..")
	if parent == "" || parent == path {
		return path
	}
	return parent
}

func writeNew(sys transport.FS, name, text string) error {
	f, err := sys.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	_, werr := io.WriteString(f, text)
	cerr := f.Close()
	if werr != nil {
		return werr
	}
	return cerr
}

// missing reports a file that is not there. SFTP often says only "no such
// file", which is not [fs.ErrNotExist].
func missing(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not exist") || strings.Contains(msg, "no such file")
}
