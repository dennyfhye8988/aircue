package setup

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/danielpaulus/go-ios/ios/tunnel"

	"github.com/nicorobinreal/airswipe/daemon/internal/config"
	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/network"
	"github.com/nicorobinreal/airswipe/daemon/internal/phone"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

// Link finds the phone in Tailscale by connecting to the iPhones there with the phone's own
// pairing record, and saves it. Only the right phone accepts that record.
func Link(ctx context.Context, cfg config.Config, reg registry.Registry, udid, alias string) (registry.Device, error) {
	rec, err := phone.LoadRecord(reg.PairingPath(registry.Device{UDID: udid}))
	if err != nil {
		return registry.Device{}, fault.Wrap(fault.NotConfigured, err, "no usable pairing record", "pair the phone first")
	}
	status, statusErr := network.ReadStatus(ctx)
	dial, _, err := network.Dialer(cfg.Network, status, statusErr)
	if err != nil {
		return registry.Device{}, err
	}
	var tried []string
	rejected := false
	for _, p := range status.Peer {
		ip := p.IPv4()
		if p.OS != "iOS" || !p.Online || ip == "" {
			continue
		}
		dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		s, err := phone.Connect(dialCtx, dial, ip, registry.PairingPort, rec)
		cancel()
		if err == nil {
			_ = s.Close()
			d := registry.Device{UDID: udid, Alias: alias, TailscaleID: p.ID, IP: ip, Port: registry.PairingPort}
			return d, reg.Save(d)
		}
		rejected = rejected || errors.Is(err, tunnel.ErrPairingRejected)
		tried = append(tried, p.HostName)
	}
	switch {
	case len(tried) == 0:
		return registry.Device{}, fault.New(fault.Unreachable, "no iPhone is online in Tailscale", "open the Tailscale app on the phone, sign in and connect")
	case rejected:
		// A reachable phone refused: either this phone needs pairing again, or it is another one.
		return registry.Device{}, fault.New(fault.PairingRejected, "no iPhone in Tailscale accepted the pairing record", "pair the phone again")
	}
	return registry.Device{}, fault.New(fault.Unreachable,
		fmt.Sprintf("the iPhone is online in Tailscale, but its pairing service doesn't answer (tried: %s)", strings.Join(tried, ", ")),
		"unlock the phone and check that it is on Wi-Fi; if it still fails, check that the Tailscale access rules allow TCP ports 49152-65535")
}
