package device

import (
	"context"
	"log/slog"
	"testing"

	"github.com/nicorobinreal/airswipe/daemon/internal/config"
	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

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
