package apple

import (
	"testing"
	"time"

	"github.com/nicorobinreal/airswipe/daemon/internal/phone"
)

func TestNeedsProfile(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	cert := []byte("cert")
	good := func() phone.Profile {
		p := phone.Profile{UUID: "u", ExpirationDate: now.Add(6 * 24 * time.Hour), ProvisionedDevices: []string{"PHONE-1"}, DeveloperCertificates: [][]byte{cert}}
		p.Entitlements.AppID = "T.app"
		return p
	}
	for name, c := range map[string]struct {
		change      func(*phone.Profile)
		new, usable bool
	}{
		"good":          {func(*phone.Profile) {}, false, true},
		"none":          {func(p *phone.Profile) { *p = phone.Profile{} }, true, false},
		"expired":       {func(p *phone.Profile) { p.ExpirationDate = now }, true, false},
		"soon":          {func(p *phone.Profile) { p.ExpirationDate = now.Add(47 * time.Hour) }, true, true},
		"other phone":   {func(p *phone.Profile) { p.ProvisionedDevices = []string{"PHONE-2"} }, true, false},
		"other cert":    {func(p *phone.Profile) { p.DeveloperCertificates = [][]byte{[]byte("old")} }, true, false},
		"other app":     {func(p *phone.Profile) { p.Entitlements.AppID = "T.other" }, true, false},
		"lower case ID": {func(p *phone.Profile) { p.ProvisionedDevices = []string{"phone-1"} }, false, true},
	} {
		p := good()
		c.change(&p)
		why, usable := needsProfile(p, "T.app", "PHONE-1", cert, now)
		if (why != "") != c.new || usable != c.usable {
			t.Errorf("%s: %q, usable %v", name, why, usable)
		}
	}
}
