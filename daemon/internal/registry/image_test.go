package registry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFetch(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path == "/gone" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("image"))
	}))
	defer srv.Close()
	dir := filepath.Join(t.TempDir(), "image")
	get := func(name, sum string) error {
		return fetch(context.Background(), srv.URL, map[string]string{name: sum}, dir)
	}
	good := checksum([]byte("image"))

	for range 2 {
		if err := get("a", good); err != nil {
			t.Fatal(err)
		}
	}
	if asked != 1 {
		t.Errorf("asked %d times for one file", asked)
	}
	// Such as Xcode's image, which an older version synced here.
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := get("a", good); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "a")); string(raw) != "image" {
		t.Errorf("kept %q", raw)
	}
	if err := get("b", checksum([]byte("else"))); err == nil {
		t.Error("accepted a file with another checksum")
	}
	if _, err := os.Stat(filepath.Join(dir, "b")); err == nil {
		t.Error("saved a file with another checksum")
	}
	if err := get("gone", good); err == nil {
		t.Error("accepted an error page")
	}
}

func TestConfiguredImage(t *testing.T) {
	r := Registry{Dir: t.TempDir()}
	if dir, err := r.FetchImage(context.Background(), "/mine"); err != nil || dir != "/mine" {
		t.Errorf("%s, %v", dir, err)
	}
	if r.ImageDir("") != filepath.Join(r.Dir, "image") {
		t.Error("wrong default folder")
	}
}

// The companion app is built with its own list of the same files.
func TestSameImageAsCompanion(t *testing.T) {
	raw, err := os.ReadFile("../../../companion/build.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "ddi="+imageURL+"\n") {
		t.Error("another address")
	}
	for name, sum := range imageFiles {
		if !strings.Contains(string(raw), name+" "+sum+"\n") {
			t.Errorf("another %s", name)
		}
	}
}
