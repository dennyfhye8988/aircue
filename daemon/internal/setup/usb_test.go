package setup

import (
	"bytes"
	"crypto/ed25519"
	"testing"

	"howett.net/plist"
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
