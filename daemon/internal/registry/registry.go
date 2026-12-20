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
	"github.com/nicorobinreal/airswipe/daemon/internal/files"
	"github.com/nicorobinreal/airswipe/daemon/internal/phone"
)

// Device is devices/<udid>.json.
type Device struct {
	UDID        string `json:"udid"`
	Alias       string `json:"alias,omitempty"`
	TailscaleID string `json:"tailscale_id,omitempty"` // stable; the IP can change
	IP          string `json:"ip,omitempty"`           // last known Tailscale IP; "" without remote access
	Port        int    `json:"port"`                   // pairing port
	WDABundleID string `json:"-"`                      // from the signed WDA; "" if there is none
}

// Remote reports whether this computer can control the phone over Tailscale. Otherwise the
// phone only has the apps.
func (d Device) Remote() bool { return d.IP != "" }

// PairingPort is where iPhones listen for paired computers.
const PairingPort = 49152

type Registry struct{ Dir string }

var (
	udidPattern  = regexp.MustCompile(`^[0-9A-Za-z-]{8,64}$`)
	aliasPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z_-]{0,39}$`)
)

func (r Registry) PairingPath(d Device) string {
	return filepath.Join(r.Dir, "pairing", d.UDID+".json")
}

func (r Registry) installedPath(d Device) string { return filepath.Join(r.Dir, "installed", d.UDID) }

// Installed returns the WDA build that was last seen on the phone, or "".
func (r Registry) Installed(d Device) string {
	raw, _ := os.ReadFile(r.installedPath(d))
	return strings.TrimSpace(string(raw))
}

// SaveInstalled remembers the WDA build on the phone.
func (r Registry) SaveInstalled(d Device, build string) error {
	return files.Write(r.installedPath(d), []byte(build+"\n"))
}

// WDAPath is the signed airswipe app, which stands in for WDA: an .ipa, or an .app folder.
// The file keeps WDA's name, so that older files and computers still work.
func (r Registry) WDAPath() string {
	ipa := filepath.Join(r.Dir, "wda", "WebDriverAgent.ipa")
	if _, err := os.Stat(ipa); err == nil {
		return ipa
	}
	return filepath.Join(r.Dir, "wda", "WebDriverAgent.app")
}

// CompanionPath is the signed companion app ("airswipe setup"), signed with the airswipe app.
func (r Registry) CompanionPath() string { return filepath.Join(r.Dir, "wda", "Companion.ipa") }

// ImageDir is the folder with Apple's developer disk image: the configured one or, on a
// computer without Xcode, the copy from the master.
func (r Registry) ImageDir(configured string) string {
	synced := filepath.Join(r.Dir, "image")
	if _, err := os.Stat(filepath.Join(configured, "BuildManifest.plist")); err != nil {
		if _, err := os.Stat(filepath.Join(synced, "BuildManifest.plist")); err == nil {
			return synced
		}
	}
	return configured
}

func (r Registry) List() ([]Device, error) {
	files, err := filepath.Glob(filepath.Join(r.Dir, "devices", "*.json"))
	if err != nil {
		return nil, err
	}
	bundleID := ""
	if app, err := phone.ReadSignedApp(r.WDAPath()); err == nil {
		bundleID = app.BundleID
	}
	devices := []Device{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		d := Device{Port: PairingPort, WDABundleID: bundleID}
		if err := json.Unmarshal(raw, &d); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if !udidPattern.MatchString(d.UDID) || d.UDID+".json" != filepath.Base(f) {
			return nil, fmt.Errorf("%s: the udid is invalid or doesn't match the file name", f)
		}
		devices = append(devices, d)
	}
	return devices, nil
}

// Save adds or replaces a phone.
func (r Registry) Save(d Device) error {
	all, err := r.List()
	if err != nil {
		return err
	}
	if !udidPattern.MatchString(d.UDID) {
		return fault.New(fault.Usage, "that is not a UDID", "")
	}
	if d.Alias != "" && !aliasPattern.MatchString(d.Alias) {
		return fault.New(fault.Usage, fmt.Sprintf("%q can't be a name", d.Alias), "use letters, digits, - and _")
	}
	for _, other := range all {
		if d.Alias != "" && other.Alias == d.Alias && other.UDID != d.UDID {
			return fault.New(fault.Usage, fmt.Sprintf("another phone is already called %q", d.Alias), "choose another name")
		}
	}
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	return files.Write(filepath.Join(r.Dir, "devices", d.UDID+".json"), append(raw, '\n'))
}

// Remove deletes a phone and its pairing record from this computer.
func (r Registry) Remove(d Device) error {
	for _, f := range []string{r.PairingPath(d), r.installedPath(d), filepath.Join(r.Dir, "devices", d.UDID+".json")} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// ValidUDID reports whether s looks like a UDID, and so is safe in a file name.
func ValidUDID(s string) bool { return udidPattern.MatchString(s) }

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
