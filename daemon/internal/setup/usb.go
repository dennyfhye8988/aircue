// Package setup connects a new phone to this computer: over the cable, then over Tailscale.
package setup

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/amfi"
	"github.com/danielpaulus/go-ios/ios/imagemounter"
	"github.com/danielpaulus/go-ios/ios/tunnel"
	"github.com/google/uuid"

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
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	conn, err := ios.ConnectToService(d, tunnel.PairService)
	if err != nil {
		return fmt.Errorf("open the pairing service: %w", err)
	}
	defer conn.Close()
	rec := phone.Record{
		HostIdentifier: strings.ToUpper(uuid.New().String()),
		HostPrivateKey: make([]byte, 32),
		UDID:           udid,
	}
	if old, err := phone.LoadRecord(reg.PairingPath(registry.Device{UDID: udid})); err == nil {
		rec.HostIdentifier = old.HostIdentifier
	}
	if _, err := rand.Read(rec.HostPrivateKey); err != nil {
		return err
	}
	name, _ := os.Hostname()
	// Saved only once the phone has accepted it, so a failure keeps the old record.
	err = tunnel.Pair(ctx, conn.Conn(), tunnel.HostIdentity{Identifier: rec.HostIdentifier, PrivateKey: rec.HostPrivateKey}, name, nil)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fault.New(fault.NeedsHuman, "the phone did not answer the pairing request", "unlock the phone and try again")
	}
	if err != nil {
		return err
	}
	return phone.SaveRecord(reg.PairingPath(registry.Device{UDID: udid}), rec)
}
