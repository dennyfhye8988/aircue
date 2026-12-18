// Package setup connects a new phone to this computer: over the cable, then over Tailscale.
package setup

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"github.com/danielpaulus/go-ios/ios"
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

// Companion installs the companion app over the cable if it is missing or older, and gives it a
// pairing key of its own, so it can reach the phone's developer services by itself. That key
// stays on the phone; this computer's own key is not touched.
func Companion(ctx context.Context, reg registry.Registry, udid string) error {
	d, err := find(udid)
	if err != nil {
		return err
	}
	file := reg.CompanionPath()
	app, err := phone.ReadSignedApp(file)
	if err != nil {
		return fault.Wrap(fault.WDANotSigned, err, "there is no usable signed companion app here", "run `airswipe signing renew`")
	}
	if build, err := installedBuild(d, app.BundleID); err != nil {
		return err
	} else if build != app.Build {
		c, err := zipconduit.New(d)
		if err != nil {
			return err
		}
		err = c.SendFile(file)
		c.Close()
		if err != nil {
			return fmt.Errorf("install the companion app: %w", err)
		}
	}
	// Development-signed, so its whole container is open over the cable.
	afcc, err := house_arrest.New(d, app.BundleID)
	if err != nil {
		return fmt.Errorf("open the companion app's files: %w", err)
	}
	defer afcc.Close()
	if info, err := afcc.Stat(companionPairing); err == nil && info.Size > 0 {
		return nil // paired before. A new install has an empty container.
	}
	identifier := strings.ToUpper(uuid.New().String())
	key, err := pair(ctx, d, identifier, "airswipe setup")
	if err != nil {
		return err
	}
	raw, err := rpPairingFile(identifier, key)
	if err != nil {
		return err
	}
	_ = afcc.MkDir(path.Dir(companionPairing)) // usually there already
	if err := afcc.WriteToFile(bytes.NewReader(raw), companionPairing); err != nil {
		_ = afcc.Remove(companionPairing) // so the next run pairs again
		return fmt.Errorf("save the companion app's pairing key: %w", err)
	}
	return nil
}

// rpPairingFile is a key in the idevice library's RPPairing format: the raw Ed25519 keys and the identifier.
func rpPairingFile(identifier string, key []byte) ([]byte, error) {
	return plist.Marshal(map[string]any{
		"identifier":  identifier,
		"private_key": key,
		"public_key":  []byte(ed25519.NewKeyFromSeed(key).Public().(ed25519.PublicKey)),
	}, plist.XMLFormat)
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
