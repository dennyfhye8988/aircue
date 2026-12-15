package server

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Unix socket paths must be short, so t.TempDir is no use on macOS.
func shortDir(t *testing.T) string {
	dir, err := os.MkdirTemp("/tmp", "xt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func TestListen(t *testing.T) {
	path := filepath.Join(shortDir(t), "x", "d.sock")
	_, closeFirst, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Listen(path); !errors.Is(err, ErrRunning) {
		t.Fatalf("second daemon: %v", err)
	}
	closeFirst()
	if err := os.WriteFile(path, nil, 0o600); err != nil { // left over from a crash
		t.Fatal(err)
	}
	_, closeAgain, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	closeAgain()
}

func TestListenRefusesUnsafeFolders(t *testing.T) {
	dir := shortDir(t)
	open, link := filepath.Join(dir, "open"), filepath.Join(dir, "link")
	if err := os.Mkdir(open, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "good"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "good"), link); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{open, link} {
		if _, _, err := Listen(filepath.Join(d, "d.sock")); err == nil {
			t.Fatalf("accepted %s", d)
		}
	}
}

func TestLogBufferKeepsLatest(t *testing.T) {
	var b LogBuffer
	for i := range keepLines + 5 {
		fmt.Fprintf(&b, "%d\n", i)
	}
	if got := bytes.Count(b.Bytes(), []byte("\n")); got != keepLines || !bytes.HasPrefix(b.Bytes(), []byte("5\n")) {
		t.Fatalf("%d lines", got)
	}
}
