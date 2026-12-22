package parts

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestPath(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("AIRSWIPE_CACHE", cache)
	t.Setenv("TEST_PART", "")
	version := func(content string) *part {
		return &part{files: fstest.MapFS{"files/tool": {Data: []byte(content)}}, name: "tool", env: "TEST_PART", mode: 0o700}
	}
	check := func(p *part, content string) string {
		t.Helper()
		path, err := p.path()
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(path)
		info, _ := os.Stat(path)
		if string(raw) != content || info.Mode().Perm() != 0o700 {
			t.Fatalf("%s has %q, mode %v", path, raw, info.Mode())
		}
		return path
	}
	one, two := version("one"), version("two!")
	first := check(one, "one")
	_ = os.WriteFile(first, []byte("o"), 0o700) // damaged
	check(one, "one")
	_ = os.WriteFile(filepath.Join(cache, "parts", "0123456789abcdef-other"), nil, 0o600)
	check(two, "two!")
	if _, err := os.Stat(first); err == nil {
		t.Error("the old version's file is still there")
	}
	check(one, "one") // a service of the old version still runs
	if left, _ := os.ReadDir(filepath.Join(cache, "parts")); len(left) != 2 {
		t.Errorf("left: %v", left)
	}
	t.Setenv("TEST_PART", "/elsewhere")
	if path, _ := one.path(); path != "/elsewhere" {
		t.Error(path)
	}
	t.Setenv("TEST_PART", "")
	if _, err := (&part{files: fstest.MapFS{}, name: "tool"}).path(); err == nil {
		t.Error("a missing part gives no error")
	}
}
