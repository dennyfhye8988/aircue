// Package phone connects to an iPhone through its pairing port and holds the lock that
// keeps other computers off it.
package phone

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/nicorobinreal/airswipe/daemon/internal/files"
)

// Record is a pairing record. It gives developer access to the phone: never log it.
type Record struct {
	// HostIdentifier is the identifier used when pairing. It must be stored: working it
	// out again from the computer's name breaks when that name changes.
	HostIdentifier string `json:"host_identifier"`
	HostPrivateKey []byte `json:"host_private_key"` // 32-byte Ed25519 seed, base64 in JSON
	UDID           string `json:"udid"`
}

// LoadRecord reads a pairing record. It refuses files that other users can read.
func LoadRecord(path string) (Record, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Record{}, fmt.Errorf("pairing record: %w", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return Record{}, fmt.Errorf("pairing record %s is readable by other users; run: chmod 600 %s", path, path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Record{}, fmt.Errorf("pairing record: %w", err)
	}
	var r Record
	if err := json.Unmarshal(raw, &r); err != nil {
		return Record{}, errors.New("pairing record is not valid JSON") // don't echo its contents
	}
	if r.HostIdentifier == "" || len(r.HostPrivateKey) != 32 || r.UDID == "" {
		return Record{}, errors.New("pairing record is incomplete")
	}
	return r, nil
}

// SaveRecord writes a pairing record that only this user can read.
func SaveRecord(path string, r Record) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return files.Write(path, raw)
}
