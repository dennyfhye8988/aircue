package files

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFolder(t *testing.T) {
	read := func(t *testing.T, path string) string {
		raw, err := os.ReadFile(filepath.Join(path, "key"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	put := func(t *testing.T, path, text string) {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "key"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("nothing there", func(t *testing.T) {
		dir := t.TempDir()
		if got := Folder(dir); got != dir+"/aircue" || exists(got) || exists(dir+"/airswipe") {
			t.Fatal(got)
		}
	})
	t.Run("moves the old one once, and older versions still find it", func(t *testing.T) {
		dir := t.TempDir()
		put(t, dir+"/airswipe", "mine")
		for range 2 {
			if got := Folder(dir); got != dir+"/aircue" || read(t, got) != "mine" || read(t, dir+"/airswipe") != "mine" {
				t.Fatal(got)
			}
		}
		if to, _ := os.Readlink(dir + "/airswipe"); to != "aircue" {
			t.Fatal(to)
		}
		if err := os.RemoveAll(dir + "/aircue"); err != nil {
			t.Fatal(err)
		}
		if got := Folder(dir); got != dir+"/aircue" || exists(got) {
			t.Fatal("made a link to itself", got)
		}
	})
	t.Run("leaves both alone if both exist", func(t *testing.T) {
		dir := t.TempDir()
		put(t, dir+"/airswipe", "old")
		put(t, dir+"/aircue", "new")
		if got := Folder(dir); read(t, got) != "new" || read(t, dir+"/airswipe") != "old" {
			t.Fatal(got)
		}
	})
	t.Run("a link to somewhere else", func(t *testing.T) {
		dir := t.TempDir()
		put(t, dir+"/dotfiles/a", "mine")
		if err := os.Symlink("dotfiles/a", dir+"/airswipe"); err != nil {
			t.Fatal(err)
		}
		if got := Folder(dir); got != dir+"/aircue" || read(t, got) != "mine" {
			t.Fatal(got)
		}
	})
	t.Run("uses the old one if it can't be moved", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root can move everything")
		}
		dir := t.TempDir()
		put(t, dir+"/airswipe", "mine")
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Chmod(dir, 0o700) }()
		if got := Folder(dir); got != dir+"/airswipe" {
			t.Fatal(got)
		}
	})
}

func TestOldEnv(t *testing.T) {
	t.Setenv("AIRSWIPE_MASTER", "old")
	t.Setenv("AIRSWIPE_NETWORK", "old")
	t.Setenv("AIRCUE_NETWORK", "new")
	t.Setenv("AIRCUE_MASTER", "")
	_ = os.Unsetenv("AIRCUE_MASTER")
	OldEnv()
	if os.Getenv("AIRCUE_MASTER") != "old" || os.Getenv("AIRCUE_NETWORK") != "new" {
		t.Fatal(os.Getenv("AIRCUE_MASTER"), os.Getenv("AIRCUE_NETWORK"))
	}
}
