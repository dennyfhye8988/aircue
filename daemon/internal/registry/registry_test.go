package registry

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFind(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "devices"), 0o700); err != nil {
		t.Fatal(err)
	}
	add := func(file, body string) {
		if err := os.WriteFile(filepath.Join(dir, "devices", file), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	add("00001111-A.json", `{"udid":"00001111-A","alias":"main","ip":"100.1.1.1"}`)
	add("00001111-B.json", `{"udid":"00001111-B","ip":"100.1.1.2"}`)
	r := Registry{dir}
	for name, want := range map[string]string{"main": "00001111-A", "00001111-B": "00001111-B", "00001111": "", "nope": "", "": ""} {
		d, err := r.Find(name)
		if d.UDID != want || (err == nil) != (want != "") {
			t.Errorf("%q: got %q, %v", name, d.UDID, err)
		}
	}
	if d, _ := r.Find("main"); d.Port != 49152 {
		t.Errorf("port %d", d.Port)
	}
	add("evil.json", `{"udid":"../../evil","ip":"100.1.1.3"}`)
	if _, err := r.List(); err == nil {
		t.Error("accepted a path as UDID")
	}
}

func TestSaveAndRemove(t *testing.T) {
	r := Registry{t.TempDir()}
	d := Device{UDID: "00001111-A", Alias: "main", IP: "100.1.1.1", Port: PairingPort}
	if err := r.Save(d); err != nil {
		t.Fatal(err)
	}
	if got, err := r.Find("main"); err != nil || got != d {
		t.Fatalf("got %+v, %v", got, err)
	}
	if !d.Remote() {
		t.Error("a phone with an address has remote access")
	}
	apps := Device{UDID: "00003333-C", Alias: "apps", Port: PairingPort}
	if err := r.Save(apps); err != nil {
		t.Fatal(err)
	}
	if got, err := r.Find("apps"); err != nil || got != apps || got.Remote() {
		t.Fatalf("got %+v, %v", got, err)
	}
	if err := r.Remove(apps); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Device{{UDID: "00002222-B", Alias: "main"}, {UDID: "00002222-B", Alias: "my phone"}, {UDID: "../../evil"}} {
		bad.IP = "100.1.1.2"
		if err := r.Save(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if err := r.Remove(d); err != nil {
		t.Fatal(err)
	}
	if all, err := r.List(); err != nil || len(all) != 0 {
		t.Fatalf("got %v, %v", all, err)
	}
}
