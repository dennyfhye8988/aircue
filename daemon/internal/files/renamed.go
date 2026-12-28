package files

import (
	"os"
	"path/filepath"
	"strings"
)

// Up to 0.4.4, aircue was called airswipe.
const newName, oldName = "aircue", "airswipe"

// Folder returns the folder "aircue" in parent. If there is only one with the old name, it is moved first, and a link
// stays in its place for older versions. If it can't be moved, such as a volume of a container, it is used where it is.
// The CLI has the same rules, in paths.ts, and either can be first.
func Folder(parent string) string {
	path, old := filepath.Join(parent, newName), filepath.Join(parent, oldName)
	if exists(path) || !exists(old) {
		return path
	}
	if to, err := os.Readlink(old); err == nil && (to == newName || to == path) {
		return path // moved earlier, and deleted since
	}
	if err := os.Rename(old, path); err == nil {
		_ = os.Symlink(newName, old)
	} else if !exists(path) { // it exists if the CLI was faster
		return old
	}
	return path
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// OldEnv makes settings with the old name work, such as AIRSWIPE_MASTER. The new name wins.
func OldEnv() {
	for _, pair := range os.Environ() {
		name, value, _ := strings.Cut(pair, "=")
		if rest, ok := strings.CutPrefix(name, "AIRSWIPE_"); ok {
			if _, set := os.LookupEnv("AIRCUE_" + rest); !set {
				_ = os.Setenv("AIRCUE_"+rest, value)
			}
		}
	}
}
