package setup

import (
	"testing"

	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

func TestSaveKeepsRemoteAccess(t *testing.T) {
	reg := registry.Registry{Dir: t.TempDir()}
	if d, err := Save(reg, "00001111-A", "one"); err != nil || d.Remote() {
		t.Fatalf("new phone: %+v, %v", d, err)
	}
	remote := registry.Device{UDID: "00001111-A", Alias: "one", TailscaleID: "n1", IP: "100.1.1.1", Port: registry.PairingPort}
	if err := reg.Save(remote); err != nil {
		t.Fatal(err)
	}
	remote.Alias = "two"
	if d, err := Save(reg, "00001111-A", "two"); err != nil || d != remote {
		t.Fatalf("got %+v, %v", d, err)
	}
	if _, err := Save(reg, "00002222-B", "two"); err == nil {
		t.Error("gave two phones the same name")
	}
}
