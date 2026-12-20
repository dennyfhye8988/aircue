package device

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/nicorobinreal/airswipe/daemon/internal/config"
	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/phone"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

func TestNeedsInstall(t *testing.T) {
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	valid, expired := now.Add(time.Hour), now.Add(-time.Hour)
	dev := registry.Device{UDID: "PHONE", WDABundleID: "wda"}
	for name, c := range map[string]struct {
		id, installed string
		expires       time.Time
		phones        []string
		install       bool
		code          fault.Code
	}{
		"missing":                   {"wda", "", valid, []string{"phone"}, true, ""},
		"another build":             {"wda", "1", valid, []string{"PHONE"}, true, ""},
		"installed":                 {"wda", "2", valid, []string{"PHONE"}, false, ""},
		"expired":                   {"wda", "1", expired, []string{"PHONE"}, false, fault.SignatureExpired},
		"expired, though installed": {"wda", "2", expired, []string{"PHONE"}, false, fault.SignatureExpired},
		"another phone":             {"wda", "1", valid, []string{"OTHER"}, false, fault.WDANotSigned},
		"another app":               {"new", "2", valid, []string{"PHONE"}, false, fault.WDANotSigned},
		"WebDriverAgent":            {"com.x.WebDriverAgentRunner", "1", valid, []string{"PHONE"}, false, fault.WDANotSigned},
	} {
		app := phone.SignedApp{BundleID: c.id, Build: "2", Expires: c.expires, UDIDs: c.phones}
		install, err := needsInstall(app, dev, c.installed, now)
		var code fault.Code
		if err != nil {
			code = fault.From(err).Code
		}
		if install != c.install || code != c.code {
			t.Errorf("%s: got %v, %v", name, install, err)
		}
	}
}

func TestDeveloperModeOff(t *testing.T) {
	f := newFake(t)
	f.devModeOff = true
	d := newDevice(registry.Device{UDID: "PHONE", IP: "100.1.1.1"}, registry.Registry{}, config.Config{}, f.connect, slog.New(slog.DiscardHandler))
	err := d.Up(context.Background(), UpOptions{}, func(Event) {})
	if err == nil || fault.From(err).Code != fault.NeedsHuman || f.held {
		t.Fatalf("got %v, lock held: %v", err, f.held)
	}
	for _, c := range d.Doctor(context.Background()) {
		if c.Name == "developer mode" && c.Status == "fail" {
			return
		}
	}
	t.Fatal("doctor doesn't report it")
}
