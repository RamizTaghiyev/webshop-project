package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveOpenRemove(t *testing.T) {
	l, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("hello ", 200)
	s, err := l.Save("files/p1/f1.zip", strings.NewReader(body), 10_000)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(body))
	if s.Size != int64(len(body)) || s.SHA256 != hex.EncodeToString(sum[:]) || len(s.Head) != 512 {
		t.Fatalf("saved = %+v", s)
	}
	f, err := l.Open("files/p1/f1.zip")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(f)
	f.Close()
	if string(got) != body {
		t.Fatal("content mismatch")
	}
	if err := l.Remove("files/p1/f1.zip"); err != nil {
		t.Fatal(err)
	}
	if err := l.Remove("files/p1/f1.zip"); err != nil {
		t.Fatal("second remove:", err)
	}
}

func TestSaveLimits(t *testing.T) {
	dir := t.TempDir()
	l, _ := NewLocal(dir)
	if _, err := l.Save("media/p/a.png", strings.NewReader("12345"), 4); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("too large: %v", err)
	}
	if _, err := l.Save("media/p/a.png", strings.NewReader(""), 4); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "media", "p"))
	if len(entries) != 0 {
		t.Fatalf("left files behind: %v", entries)
	}
}

func TestValidKey(t *testing.T) {
	for key, want := range map[string]bool{
		"media/p1/f1.png":    true,
		"seed/media/x-y.png": true,
		"../etc/passwd":      false,
		"/abs/x.png":         false,
		"media/../x.png":     false,
		"media/p1/f1":        false,
		"media//f1.png":      false,
		"media/p1/f 1.png":   false,
	} {
		if ValidKey(key) != want {
			t.Errorf("ValidKey(%q) = %v", key, !want)
		}
	}
}
