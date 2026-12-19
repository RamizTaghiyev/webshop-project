// Package storage keeps uploaded files on local disk under one root directory
// (STORAGE_DIR). Files are addressed by a storage key: a slash-separated
// relative path such as "media/<product id>/<file id>.png".
package storage

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

// ErrTooLarge is returned by Save when the content exceeds the size limit.
var ErrTooLarge = errors.New("file too large")

// ErrEmpty is returned by Save for zero-byte content.
var ErrEmpty = errors.New("file is empty")

// keyRe allows only plain relative paths: no "..", no leading slash, no odd characters.
var keyRe = regexp.MustCompile(`^[a-z]+(/[A-Za-z0-9_-]+)*/[A-Za-z0-9_-]+\.[a-z0-9]{1,20}$`)

// ValidKey reports whether key is a well-formed storage key.
func ValidKey(key string) bool { return keyRe.MatchString(key) }

type Local struct {
	root string
}

// NewLocal creates the root directory if needed.
func NewLocal(root string) (*Local, error) {
	if err := os.MkdirAll(root, 0o750); err != nil {
		return nil, fmt.Errorf("storage dir %s: %w", root, err)
	}
	return &Local{root: root}, nil
}

func (l *Local) path(key string) (string, error) {
	if !ValidKey(key) {
		return "", fmt.Errorf("invalid storage key %q", key)
	}
	return filepath.Join(l.root, filepath.FromSlash(key)), nil
}

// Saved describes a stored file.
type Saved struct {
	Size   int64
	SHA256 string // hex
	Head   []byte // the first (up to) 512 bytes, for content sniffing
}

// Save streams r to key, at most maxBytes. It writes to a temporary file and
// renames it into place, so a failed upload never leaves a partial file.
func (l *Local) Save(key string, r io.Reader, maxBytes int64) (Saved, error) {
	dst, err := l.path(key)
	if err != nil {
		return Saved{}, err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return Saved{}, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".upload-*")
	if err != nil {
		return Saved{}, err
	}
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()

	br := bufio.NewReaderSize(r, 4096)
	peek, _ := br.Peek(512)
	head := append([]byte(nil), peek...)

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(br, maxBytes+1))
	if err != nil {
		return Saved{}, err
	}
	if n > maxBytes {
		return Saved{}, ErrTooLarge
	}
	if n == 0 {
		return Saved{}, ErrEmpty
	}
	// Flush to disk before the rename, so a crash can't leave an empty or partial
	// file under a valid key.
	if err := tmp.Sync(); err != nil {
		return Saved{}, err
	}
	if err := tmp.Close(); err != nil {
		return Saved{}, err
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return Saved{}, err
	}
	ok = true
	return Saved{Size: n, SHA256: hex.EncodeToString(h.Sum(nil)), Head: head}, nil
}

// Open opens the file at key for reading.
func (l *Local) Open(key string) (*os.File, error) {
	p, err := l.path(key)
	if err != nil {
		return nil, err
	}
	return os.Open(p)
}

// Remove deletes the file at key; a missing file is not an error.
func (l *Local) Remove(key string) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// mediaKeyRe matches the keys the API creates for preview images:
// media/<product id>/<media id>.<ext>.
var mediaKeyRe = regexp.MustCompile(`^media/[0-9a-f-]{36}/[0-9a-f-]{36}\.(png|jpg|gif|webp)$`)

// IsMediaKey reports whether key names a public preview image.
func IsMediaKey(key string) bool { return mediaKeyRe.MatchString(key) }

// MediaURL is the public URL of a preview image (served by GET /api/media/...);
// nil for keys without a file behind them (e.g. the dev seed's "seed/media/..." placeholders).
func MediaURL(key string) *string {
	if !IsMediaKey(key) {
		return nil
	}
	u := "/api/" + key
	return &u
}
