package share

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nicorobinreal/airswipe/daemon/internal/config"
	"github.com/nicorobinreal/airswipe/daemon/internal/network"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

func caller(user int64, tags ...string) network.Caller {
	var c network.Caller
	c.UserProfile.ID, c.Node.Tags = user, tags
	return c
}

func TestAllowed(t *testing.T) {
	tags := []string{"tag:ios-runner"}
	owner := network.Peer{UserID: 7}
	for name, c := range map[string]struct {
		caller network.Caller
		self   network.Peer
		want   bool
	}{
		"same user":                  {caller(7), owner, true},
		"other user":                 {caller(8), owner, false},
		"allowed tag":                {caller(99, "tag:x", "tag:ios-runner"), owner, true},
		"other tag":                  {caller(99, "tag:devvm"), owner, false},
		"other tag, same user ID":    {caller(7, "tag:devvm"), owner, false},
		"unknown user":               {caller(0), network.Peer{}, false},
		"tagged master, same 'user'": {caller(7), network.Peer{UserID: 7, Tags: []string{"tag:x"}}, false},
	} {
		if got := allowed(c.caller, c.self, tags); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// setup returns a master with one phone, its server, and an empty follower.
func setup(t *testing.T) (master, image string, h *handler, srv *httptest.Server, f *Follower) {
	master, image = t.TempDir(), t.TempDir()
	write(t, master+"/devices/00001111-A.json", `{"udid":"00001111-A","ip":"100.1.1.1"}`)
	write(t, master+"/pairing/00001111-A.json", "key")
	write(t, master+"/devices/00003333-C.json", `{"udid":"00003333-C"}`) // only the apps, so not shared
	write(t, master+"/pairing/00003333-C.json", "key")
	write(t, master+"/wda/WebDriverAgent.ipa", "left by an older version, so not shared")
	write(t, image+"/BuildManifest.plist", "image")
	write(t, image+"/Firmware/a.trustcache", "cache")
	write(t, image+"/.DS_Store", "junk")
	reg := registry.Registry{Dir: master}
	h = &handler{
		files: func() (map[string]string, error) { return sources(reg, image) },
		whois: func(context.Context, string) (network.Caller, error) { return caller(7), nil },
		self:  network.Peer{UserID: 7, TailscaleIPs: []string{"100.1.1.9"}},
		log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	srv = httptest.NewServer(h)
	t.Cleanup(srv.Close)
	h.listen = srv.Listener.Addr().String()
	f = NewFollower(config.Config{Master: "mac"}, registry.Registry{Dir: t.TempDir()})
	return
}

func TestSync(t *testing.T) {
	master, image, _, srv, f := setup(t)
	pull := func() Result {
		t.Helper()
		r, err := f.pull(context.Background(), srv.Client(), srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if !f.Due() {
		t.Error("never synced, so it is due")
	}
	if r := pull(); r.Phones != 1 || len(r.Updated) != 4 || len(r.Removed) != 0 {
		t.Fatalf("%+v", r)
	}
	key := filepath.Join(f.reg.Dir, "pairing", "00001111-A.json")
	if info, err := os.Stat(key); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v, %v", info, err)
	}
	if f.reg.ImageDir("") != filepath.Join(f.reg.Dir, "image") {
		t.Error("the synced image is not used")
	}
	if r := pull(); len(r.Updated)+len(r.Removed) != 0 {
		t.Fatalf("nothing changed, but %+v", r)
	}
	write(t, master+"/pairing/00001111-A.json", "new key")
	write(t, master+"/devices/00002222-B.json", `{"udid":"00002222-B","ip":"100.1.1.2"}`)
	_ = os.Remove(filepath.Join(image, "Firmware", "a.trustcache"))
	if r := pull(); len(r.Updated) != 2 || len(r.Removed) != 1 || r.Phones != 2 {
		t.Fatalf("%+v", r)
	}
	if raw, _ := os.ReadFile(key); string(raw) != "new key" {
		t.Errorf("got %s", raw)
	}
	_ = os.Remove(master + "/devices/00001111-A.json") // removed on the master
	if pull(); !errors.Is(func() error { _, err := os.Stat(key); return err }(), os.ErrNotExist) {
		t.Error("kept the key of a removed phone")
	}
}

func TestServerRefuses(t *testing.T) {
	_, _, h, srv, _ := setup(t)
	status := func(path string, change func(*http.Request)) int {
		r, _ := http.NewRequest("GET", srv.URL+path, nil)
		if change != nil {
			change(r)
		}
		resp, err := srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	key := "/v1/files/pairing/00001111-A.json"
	if s := status(key, nil); s != 200 {
		t.Fatalf("got %d", s)
	}
	if s := status(key, func(r *http.Request) { r.Host = "evil.example:7300" }); s != 403 {
		t.Errorf("DNS rebinding: got %d", s)
	}
	for _, p := range []string{"/v1/files/state/sync.json", "/v1/files/../config.toml", "/v1/files/pairing/..%2f..%2fx", "/v1/files/image/.DS_Store", "/"} {
		if s := status(p, nil); s != 404 {
			t.Errorf("%s: got %d", p, s)
		}
	}
	h.whois = func(context.Context, string) (network.Caller, error) { return caller(8), nil }
	if s := status(key, nil); s != 403 {
		t.Errorf("other user: got %d", s)
	}
	h.whois = func(context.Context, string) (network.Caller, error) { return caller(7), errors.New("unknown") }
	if s := status(key, nil); s != 403 {
		t.Errorf("unknown caller: got %d", s)
	}
	h.whois = func(context.Context, string) (network.Caller, error) { return caller(7), nil }
	h.self.TailscaleIPs = []string{"127.0.0.1"}
	if s := status(key, nil); s != 403 {
		t.Errorf("itself: got %d", s)
	}
}

func TestFollowerRefusesBadMaster(t *testing.T) {
	const imageFile = "image/BuildManifest.plist"
	for name, file := range map[string]File{
		"outside":     {Path: "../evil", SHA256: "x"},
		"old master":  {Path: "wda/WebDriverAgent.ipa"},
		"config":      {Path: "state/sync.json"},
		"hidden dir":  {Path: "image/../../evil"},
		"wrong hash":  {Path: "pairing/00001111-A.json", Size: 4, SHA256: "00"},
		"too large":   {Path: imageFile, Size: maxFile + 1},
		"longer body": {Path: imageFile, Size: 1, SHA256: "ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/manifest" {
					_ = json.NewEncoder(w).Encode(Manifest{Version: 1, Files: []File{file}})
					return
				}
				_, _ = io.WriteString(w, "aaaa")
			}))
			defer srv.Close()
			dir := t.TempDir()
			write(t, dir+"/pairing/00002222-B.json", "old")
			f := NewFollower(config.Config{Master: "mac"}, registry.Registry{Dir: dir})
			if _, err := f.pull(context.Background(), srv.Client(), srv.URL); err == nil {
				t.Fatal("accepted")
			}
			if raw, _ := os.ReadFile(dir + "/pairing/00002222-B.json"); string(raw) != "old" {
				t.Error("changed files although the sync failed")
			}
			left, _ := os.ReadDir(dir)
			if len(left) != 1 {
				t.Errorf("left files behind: %v", left)
			}
		})
	}
}

func TestMasterKeepsItsPhones(t *testing.T) {
	dir := t.TempDir()
	write(t, dir+"/devices/00001111-A.json", `{"udid":"00001111-A","ip":"100.1.1.1"}`)
	f := NewFollower(config.Config{Master: "mac"}, registry.Registry{Dir: dir})
	if _, err := f.Pull(context.Background(), false); err == nil || !strings.Contains(err.Error(), "phones of its own") {
		t.Fatalf("got %v", err)
	}
}

func TestFindMaster(t *testing.T) {
	s := network.Status{Peer: map[string]network.Peer{
		"a": {DNSName: "mac.tail1.ts.net.", TailscaleIPs: []string{"100.1.1.1"}},
		"b": {DNSName: "linux.tail1.ts.net.", TailscaleIPs: []string{"100.1.1.2"}},
	}}
	for name, want := range map[string]string{"mac": "100.1.1.1", "MAC.tail1.ts.net": "100.1.1.1", "100.1.1.2": "100.1.1.2", "100.1.1.3": "", "192.168.1.2": "", "other": ""} {
		if got, err := findMaster(s, name); got != want || (err == nil) != (want != "") {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}
}
