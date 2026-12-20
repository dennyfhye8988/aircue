package setup

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"testing"

	"github.com/danielpaulus/go-ios/ios/tunnel"
	"howett.net/plist"

	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

func TestRPPairingFile(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	raw, err := rpPairingFile("ABC", key)
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Identifier string `plist:"identifier"`
		Private    []byte `plist:"private_key"`
		Public     []byte `plist:"public_key"`
	}
	if _, err := plist.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	public := ed25519.NewKeyFromSeed(key).Public().(ed25519.PublicKey)
	if f.Identifier != "ABC" || !bytes.Equal(f.Private, key) || !bytes.Equal(f.Public, public) {
		t.Fatal("the file doesn't hold the keys and identifier")
	}
}

func TestCheckCompanionKey(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	good, err := rpPairingFile("ABC", key)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name       string
		raw        []byte
		answer     error
		works      bool
		identifier string
	}{
		{"accepted", good, nil, true, "ABC"},
		{"refused", good, tunnel.ErrPairingRejected, false, "ABC"},
		{"other failure", good, errors.New("broken"), false, "ABC"},
		{"damaged file", []byte("nonsense"), nil, false, ""},
	} {
		works, identifier := checkCompanionKey(c.raw, func(id tunnel.HostIdentity) error {
			if id.Identifier != "ABC" || !bytes.Equal(id.PrivateKey, key) {
				t.Errorf("%s: tried another key than the one in the file", c.name)
			}
			return c.answer
		})
		if works != c.works || identifier != c.identifier {
			t.Errorf("%s: works %v, identifier %q", c.name, works, identifier)
		}
	}
}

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
