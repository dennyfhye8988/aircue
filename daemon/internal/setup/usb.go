// Package setup connects a new phone to this computer: over the cable, then over Tailscale.
package setup

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"time"

	"github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/afc"
	"github.com/danielpaulus/go-ios/ios/amfi"
	"github.com/danielpaulus/go-ios/ios/house_arrest"
	"github.com/danielpaulus/go-ios/ios/imagemounter"
	"github.com/danielpaulus/go-ios/ios/installationproxy"
	"github.com/danielpaulus/go-ios/ios/tunnel"
	"github.com/danielpaulus/go-ios/ios/zipconduit"
	"github.com/google/uuid"
	"howett.net/plist"

	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/phone"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

// USBPhone is a phone on the cable.
type USBPhone struct {
	UDID          string `json:"udid"`
	Name          string `json:"name,omitempty"`
	IOS           string `json:"ios,omitempty"`
	Trusted       bool   `json:"trusted"` // the phone trusts this computer
	Locked        bool   `json:"locked"`
	DeveloperMode bool   `json:"developer_mode"`
}

// List returns the phones on the cable. The rest of an untrusted phone's fields are unknown.
func List() ([]USBPhone, error) {
	all, err := ios.ListDevices()
	if err != nil {
		return nil, fmt.Errorf("can't list the phones on the cable: %w", err)
	}
	out := []USBPhone{}
	for _, d := range all.DeviceList {
		if d.Properties.ConnectionType == "USB" {
			out = append(out, describe(d))
		}
	}
	return out, nil
}

func describe(d ios.DeviceEntry) USBPhone {
	p := USBPhone{UDID: d.Properties.SerialNumber}
	values, err := ios.GetValuesPlist(d)
	if err != nil {
		return p // not trusted yet, or restarting
	}
	p.Trusted = true
	p.Name, _ = values["DeviceName"].(string)
	p.IOS, _ = values["ProductVersion"].(string)
	p.Locked, _ = values["PasswordProtected"].(bool)
	p.DeveloperMode, _ = imagemounter.IsDevModeEnabled(d)
	return p
}

func find(udid string) (ios.DeviceEntry, error) {
	all, err := ios.ListDevices()
	if err != nil {
		return ios.DeviceEntry{}, err
	}
	for _, d := range all.DeviceList {
		if d.Properties.SerialNumber == udid && d.Properties.ConnectionType == "USB" {
			return d, nil
		}
	}
	return ios.DeviceEntry{}, fault.New(fault.Unreachable, "the phone isn't on the cable", "plug it in")
}

// RevealDeveloperMode makes the Developer Mode switch appear in Settings.
func RevealDeveloperMode(udid string) error {
	d, err := find(udid)
	if err != nil {
		return err
	}
	c, err := amfi.New(d)
	if err != nil {
		return err
	}
	defer c.Close()
	return c.RevealDevMode()
}

// Pair makes a new key, registers it on the phone over the cable and saves it. It keeps the
// identifier of an earlier record, so the phone replaces that key and its copies stop working.
func Pair(ctx context.Context, reg registry.Registry, udid string) error {
	d, err := find(udid)
	if err != nil {
		return err
	}
	rec := phone.Record{HostIdentifier: strings.ToUpper(uuid.New().String()), UDID: udid}
	if old, err := phone.LoadRecord(reg.PairingPath(registry.Device{UDID: udid})); err == nil {
		rec.HostIdentifier = old.HostIdentifier
	}
	name, _ := os.Hostname()
	// Saved only once the phone has accepted it, so a failure keeps the old record.
	if rec.HostPrivateKey, err = pair(ctx, d, rec.HostIdentifier, name); err != nil {
		return err
	}
	return phone.SaveRecord(reg.PairingPath(registry.Device{UDID: udid}), rec)
}

// pair registers a new key for the identifier on the phone, and returns the key.
func pair(ctx context.Context, d ios.DeviceEntry, identifier, name string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	conn, err := ios.ConnectToService(d, tunnel.PairService)
	if err != nil {
		return nil, fmt.Errorf("open the pairing service: %w", err)
	}
	defer conn.Close()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	err = tunnel.Pair(ctx, conn.Conn(), tunnel.HostIdentity{Identifier: identifier, PrivateKey: key}, name, nil)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fault.New(fault.NeedsHuman, "the phone did not answer the pairing request", "unlock the phone and try again")
	}
	if err != nil {
		return nil, err
	}
	return key, nil
}

// companionPairing is where the companion app reads its own pairing key, in its container.
const companionPairing = "Documents/pairing.plist"

// Save adds the phone to this computer's phones, or renames it. Remote access stays as it is.
func Save(reg registry.Registry, udid, alias string) (registry.Device, error) {
	all, err := reg.List()
	if err != nil {
		return registry.Device{}, err
	}
	d := registry.Device{UDID: udid, Port: registry.PairingPort}
	for _, known := range all {
		if known.UDID == udid {
			d = known
		}
	}
	d.Alias = alias
	return d, reg.Save(d)
}

// Apps installs the airswipe app and its companion over the cable if they are missing or older.
// It gives the companion a pairing key of its own, so it can reach the phone's developer services
// by itself. That key stays on the phone; this computer's own key is not touched. A key from
// before is tested, and replaced if the phone doesn't confirm it, as after a change of the
// passcode. It reports whether it replaced one.
func Apps(ctx context.Context, reg registry.Registry, udid string) (replaced bool, err error) {
	d, err := find(udid)
	if err != nil {
		return false, err
	}
	runner, err := installApp(d, reg.WDAPath(), "airswipe")
	if err != nil {
		return false, err
	}
	_ = reg.SaveInstalled(registry.Device{UDID: udid}, runner.Build) // only saves time
	app, err := installApp(d, reg.CompanionPath(), "companion")
	if err != nil {
		return false, err
	}
	// Development-signed, so its whole container is open over the cable.
	afcc, err := house_arrest.New(d, app.BundleID)
	if err != nil {
		return false, fmt.Errorf("open the companion app's files: %w", err)
	}
	defer afcc.Close()
	identifier := ""
	if info, err := afcc.Stat(companionPairing); err == nil && info.Size > 0 { // a new install has an empty container
		raw, err := readFile(afcc, companionPairing)
		if err != nil {
			return false, fmt.Errorf("read the companion app's pairing key: %w", err)
		}
		works, old := checkCompanionKey(raw, func(id tunnel.HostIdentity) error { return verify(ctx, d, id) })
		if works {
			return false, nil
		}
		identifier, replaced = old, true
	}
	if identifier == "" {
		identifier = strings.ToUpper(uuid.New().String())
	}
	key, err := pair(ctx, d, identifier, "airswipe setup")
	if err != nil {
		return false, err
	}
	raw, err := rpPairingFile(identifier, key)
	if err != nil {
		return false, err
	}
	_ = afcc.MkDir(path.Dir(companionPairing)) // usually there already
	if err := afcc.WriteToFile(bytes.NewReader(raw), companionPairing); err != nil {
		_ = afcc.Remove(companionPairing) // so the next run pairs again
		return false, fmt.Errorf("save the companion app's pairing key: %w", err)
	}
	return replaced, nil
}

// Image mounts Apple's developer disk image over the cable, unless it is mounted already. The
// airswipe app needs it to run. It is gone after a restart of the phone; then the companion app
// or this computer mounts it again.
//
// This goes through a tunnel, as from iOS 26.4 the image is installed as a cryptex, and the
// service for that isn't offered over the cable directly. iOS 17.4 and later offer a tunnel there.
func Image(ctx context.Context, dir, udid string) error {
	d, err := find(udid)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	s, err := phone.ConnectUSB(ctx, d)
	if err != nil {
		return fmt.Errorf("open a tunnel over the cable: %w", err)
	}
	defer s.Close()
	if s.DiskImageMounted() {
		return nil
	}
	if err := s.MountDiskImage(ctx, dir); err != nil {
		return fault.Wrap(fault.Internal, err, "can't mount Apple's developer disk image", "check that this computer has internet and that the phone is unlocked")
	}
	return nil
}

func readFile(c *afc.Client, name string) ([]byte, error) {
	f, err := c.Open(name, afc.READ_ONLY)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// checkCompanionKey reports whether the phone confirms the key in the companion's pairing file.
// If not, it returns the key's identifier, so that a new key replaces it on the phone, or "" if
// the file is damaged. Any failure counts: over the cable a new key costs nothing.
func checkCompanionKey(raw []byte, verify func(tunnel.HostIdentity) error) (works bool, identifier string) {
	var f pairingFile
	if _, err := plist.Unmarshal(raw, &f); err != nil || f.Identifier == "" || len(f.PrivateKey) != ed25519.SeedSize {
		return false, ""
	}
	return verify(tunnel.HostIdentity{Identifier: f.Identifier, PrivateKey: f.PrivateKey}) == nil, f.Identifier
}

// verify asks the phone over the cable whether it accepts a pairing key.
func verify(ctx context.Context, d ios.DeviceEntry, id tunnel.HostIdentity) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := ios.ConnectToService(d, tunnel.PairService)
	if err != nil {
		return fmt.Errorf("open the pairing service: %w", err)
	}
	defer conn.Close()
	return tunnel.Verify(ctx, conn.Conn(), id)
}

// pairingFile is a key in the idevice library's RPPairing format: the raw Ed25519 keys and the identifier.
type pairingFile struct {
	Identifier string `plist:"identifier"`
	PrivateKey []byte `plist:"private_key"`
	PublicKey  []byte `plist:"public_key"`
}

func rpPairingFile(identifier string, key []byte) ([]byte, error) {
	public := ed25519.NewKeyFromSeed(key).Public().(ed25519.PublicKey)
	return plist.Marshal(pairingFile{Identifier: identifier, PrivateKey: key, PublicKey: public}, plist.XMLFormat)
}

// installApp installs a signed app over the cable, unless the phone has that build.
func installApp(d ios.DeviceEntry, file, name string) (phone.SignedApp, error) {
	app, err := phone.ReadSignedApp(file)
	if err != nil {
		return app, fault.Wrap(fault.WDANotSigned, err, "there is no usable signed "+name+" app here", "run `airswipe signing renew`")
	}
	build, err := installedBuild(d, app.BundleID)
	if err != nil || build == app.Build {
		return app, err
	}
	c, err := zipconduit.New(d)
	if err != nil {
		return app, err
	}
	defer c.Close()
	if err := c.SendFile(file); err != nil {
		return app, fmt.Errorf("install the %s app: %w", name, err)
	}
	return app, nil
}

func installedBuild(d ios.DeviceEntry, bundleID string) (string, error) {
	c, err := installationproxy.New(d)
	if err != nil {
		return "", err
	}
	defer c.Close()
	apps, err := c.BrowseUserApps()
	if err != nil {
		return "", err
	}
	for _, a := range apps {
		if a.CFBundleIdentifier() == bundleID {
			return fmt.Sprint(a[installationproxy.CFBundleVersion]), nil
		}
	}
	return "", nil
}
