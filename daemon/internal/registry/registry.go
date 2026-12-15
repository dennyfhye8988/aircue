// Package registry reads the phones this computer knows.
package registry

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
)

// Device is devices/<udid>.json.
type Device struct {
	UDID        string `json:"udid"`
	Alias       string `json:"alias,omitempty"`
	TailscaleID string `json:"tailscale_id,omitempty"` // stable; the IP can change
	IP          string `json:"ip"`                     // last known Tailscale IP
	Port        int    `json:"port"`                   // pairing port
	WDABundleID string `json:"wda_bundle_id"`
}

type Registry struct{ Dir string }

var udidPattern = regexp.MustCompile(`^[0-9A-Za-z-]{8,64}$`)

func (r Registry) PairingPath(d Device) string {
	return filepath.Join(r.Dir, "pairing", d.UDID+".json")
}

// WDAPath is the signed WDA: an .ipa, or an .app folder.
func (r Registry) WDAPath() string {
	ipa := filepath.Join(r.Dir, "wda", "WebDriverAgent.ipa")
	if _, err := os.Stat(ipa); err == nil {
		return ipa
	}
	return filepath.Join(r.Dir, "wda", "WebDriverAgent.app")
}

func (r Registry) List() ([]Device, error) {
	files, err := filepath.Glob(filepath.Join(r.Dir, "devices", "*.json"))
	if err != nil {
		return nil, err
	}
	devices := []Device{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		d := Device{Port: 49152}
		if err := json.Unmarshal(raw, &d); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if !udidPattern.MatchString(d.UDID) || d.UDID+".json" != filepath.Base(f) {
			return nil, fmt.Errorf("%s: the udid is invalid or doesn't match the file name", f)
		}
		if d.IP == "" || d.WDABundleID == "" {
			return nil, errors.New(f + ": ip and wda_bundle_id are required")
		}
		devices = append(devices, d)
	}
	return devices, nil
}

// Find returns the phone with this alias, UDID or unique start of a UDID.
func (r Registry) Find(name string) (Device, error) {
	all, err := r.List()
	if err != nil {
		return Device{}, err
	}
	var matches []Device
	for _, d := range all {
		if d.UDID == name || (d.Alias != "" && d.Alias == name) {
			return d, nil
		}
		if name != "" && strings.HasPrefix(d.UDID, name) {
			matches = append(matches, d)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return Device{}, fault.New(fault.Usage, fmt.Sprintf("no phone called %q", name), "run `airswipe status` to see all phones")
	}
	return Device{}, fault.New(fault.Usage, fmt.Sprintf("%q matches several phones", name), "use more of the UDID, or an alias")
}
