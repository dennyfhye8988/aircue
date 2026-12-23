package device

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/nicorobinreal/airswipe/daemon/internal/apple"
	"github.com/nicorobinreal/airswipe/daemon/internal/config"
	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/phone"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

type fakeSigner struct{ signed, forced int }

func (*fakeSigner) Pin() (int, error) { return 5, nil }
func (s *fakeSigner) Sign(_ context.Context, _ string, force bool) (apple.Signed, error) {
	s.signed++
	if force {
		s.forced++
	}
	return apple.Signed{File: "app.ipa"}, nil
}

func (s *fakeSigner) Fit([]phone.Profile, string) (apple.Fit, error) { return apple.Fit{}, nil }

func TestInstall(t *testing.T) {
	for name, c := range map[string]struct {
		pin    int
		locked bool
		up     bool
		code   fault.Code // "" if it installs
	}{
		"missing":      {},
		"older":        {pin: 4},
		"same version": {pin: 5},
		"newer":        {pin: 6, code: fault.VersionMismatch},
		"locked":       {locked: true, code: fault.NeedsHuman},
		"in use":       {up: true, code: fault.Busy},
	} {
		t.Run(name, func(t *testing.T) {
			f, s := newFake(t), &fakeSigner{}
			var cfg config.Config
			cfg.Timeouts.WDAIdle.Duration = time.Minute
			d := newDevice(registry.Device{UDID: "00000000-TEST"}, registry.Registry{Dir: t.TempDir()}, cfg, f.connect, slog.New(slog.DiscardHandler))
			f.pin = c.pin
			if c.up {
				if err := d.Up(t.Context(), UpOptions{}, func(Event) {}); err != nil {
					t.Fatal(err)
				}
				defer d.Close(t.Context())
			}
			f.locked = c.locked
			err := d.Install(t.Context(), s, f.connect, true, func(Event) {})
			if c.code == "" {
				if err != nil || len(f.installed) != 1 || s.forced != 1 {
					t.Fatalf("err %v, installed %v, forced %d", err, f.installed, s.forced)
				}
			} else if err == nil || fault.From(err).Code != c.code || len(f.installed) != 0 || s.signed != 0 {
				t.Fatalf("err %v, installed %v, signed %d", err, f.installed, s.signed)
			}
			if !c.up && f.held {
				t.Error("the phone's lock was kept")
			}
		})
	}
}

func TestOpen(t *testing.T) {
	f := newFake(t)
	var cfg config.Config
	cfg.Timeouts.WDAIdle.Duration = time.Minute
	d := newDevice(registry.Device{UDID: "00000000-TEST", WDABundleID: "app"}, registry.Registry{Dir: t.TempDir()}, cfg, f.connect, slog.New(slog.DiscardHandler))
	open := func() error { return d.Open(t.Context(), f.connect) }

	f.locked = true
	if err := open(); err == nil || fault.From(err).Code != fault.NeedsHuman || len(f.launched) != 0 {
		t.Fatalf("locked: %v, launched %v", err, f.launched)
	}
	f.locked = false
	f.startErr = fault.New(fault.NeedsHuman, "not trusted", "trust it")
	if err := open(); err == nil || fault.From(err).Fix != "trust it" || f.held {
		t.Fatalf("not trusted: %v, kept the lock: %v", err, f.held)
	}
	f.startErr = nil
	if err := open(); err != nil || len(f.launched) != 2 || f.launched[1] != "app" || f.held {
		t.Fatalf("%v, launched %v, kept the lock: %v", err, f.launched, f.held)
	}
	// In use, the app is open already.
	if err := d.Up(t.Context(), UpOptions{}, func(Event) {}); err != nil {
		t.Fatal(err)
	}
	defer d.Close(t.Context())
	if err := open(); err != nil || len(f.launched) != 2 {
		t.Fatalf("in use: %v, launched %v", err, f.launched)
	}
}

func TestFixLag(t *testing.T) {
	f := newFake(t)
	var cfg config.Config
	cfg.Timeouts.WDAIdle.Duration = time.Minute
	d := newDevice(registry.Device{UDID: "00000000-TEST"}, registry.Registry{Dir: t.TempDir()}, cfg, f.connect, slog.New(slog.DiscardHandler))
	defer d.Close(t.Context())
	check := func(want bool) {
		t.Helper()
		if cleared, err := d.FixLag(t.Context(), f.connect); err != nil || cleared != want {
			t.Errorf("cleared %v, %v", cleared, err)
		}
	}
	f.overlay = true
	check(true)
	check(false)
	if err := d.Up(t.Context(), UpOptions{}, func(Event) {}); err != nil {
		t.Fatal(err)
	}
	f.overlay = true
	check(true)
	if d.Info(); d.cur == nil {
		t.Error("it ended control of the phone")
	}
}
