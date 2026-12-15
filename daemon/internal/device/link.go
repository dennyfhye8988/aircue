package device

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/danielpaulus/go-ios/ios/tunnel"

	"github.com/nicorobinreal/airswipe/daemon/internal/config"
	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/network"
	"github.com/nicorobinreal/airswipe/daemon/internal/phone"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
	"github.com/nicorobinreal/airswipe/daemon/internal/wda"
)

// link is a tunnel to a phone. Tests replace it with a fake phone.
type link interface {
	Locked(ctx context.Context) (bool, error)
	AcquireLock(ctx context.Context, wait bool) (lease, error)
	// The prepare steps report what they did, or skipped=true if nothing was needed.
	PrepareImage(ctx context.Context) (detail string, skipped bool, err error)
	PrepareWDA(ctx context.Context) (detail string, skipped bool, err error)
	WatchApps(ctx context.Context) (appWatch, error)
	StartWDA(ctx context.Context, onSlow func()) (driver, error)
	Inspect(ctx context.Context) Inspection
	Dial(ctx context.Context, port int) (net.Conn, error)
	Close() error
}

// appWatch knows which apps are on screen, according to iOS.
type appWatch interface {
	Running() ([]string, error)
	Close()
}

type lease interface {
	Lost() <-chan struct{}
	Release() error
}

type driver interface {
	Done() <-chan struct{}
	Call(ctx context.Context, method, path string, body, out any) error
	Stop() error
}

// connector opens a link. step reports the sub-steps "resolve" and "tunnel".
type connector func(ctx context.Context, d registry.Device, step stepFunc) (link, error)

type phoneLink struct {
	*phone.Session
	dev     registry.Device
	reg     registry.Registry
	cfg     config.Config
	version string
}

// NewConnector returns the connector for real phones.
func NewConnector(cfg config.Config, reg registry.Registry, version string) connector {
	return func(ctx context.Context, d registry.Device, step stepFunc) (link, error) {
		var (
			dial tunnel.DialFunc
			rec  phone.Record
			addr string
		)
		err := step("resolve", 5*time.Second, func(ctx context.Context) (string, bool, error) {
			var err error
			if rec, err = phone.LoadRecord(reg.PairingPath(d)); err != nil {
				return "", false, fault.Wrap(fault.NotConfigured, err, "no usable pairing record", "set up the phone, or sync from the master")
			}
			if rec.UDID != d.UDID {
				return "", false, fault.New(fault.NotConfigured, "the pairing record belongs to another phone", "sync from the master")
			}
			status, statusErr := network.ReadStatus(ctx)
			var mode string
			dial, mode, err = network.Dialer(cfg.Network, status, statusErr)
			addr = status.Address(d)
			return mode, false, err
		})
		if err != nil {
			return nil, err
		}
		var s *phone.Session
		err = step("tunnel", 15*time.Second, func(ctx context.Context) (string, bool, error) {
			var err error
			s, err = phone.Connect(ctx, dial, addr, d.Port, rec)
			switch {
			case errors.Is(err, tunnel.ErrUnreachable):
				err = fault.Wrap(fault.Unreachable, err, "can't reach the phone", "unlock the phone, and check that it is on Wi-Fi with internet and connected to Tailscale")
			case errors.Is(err, tunnel.ErrPairingRejected):
				err = fault.Wrap(fault.PairingRejected, err, "the phone refused this computer's pairing record", "sync from the master, or pair the phone again")
			case err != nil:
				err = fault.Wrap(fault.TunnelFailed, err, "the tunnel failed", "try again")
			}
			return "", false, err
		})
		if err != nil {
			return nil, err
		}
		return &phoneLink{Session: s, dev: d, reg: reg, cfg: cfg, version: version}, nil
	}
}

func (l *phoneLink) AcquireLock(ctx context.Context, wait bool) (lease, error) {
	lock, err := l.Session.AcquireLock(ctx, l.version, wait)
	var busy *phone.BusyError
	if errors.As(err, &busy) {
		return nil, fault.Wrap(fault.Busy, err, "busy", "wait until the other computer is done")
	}
	if err != nil {
		return nil, err
	}
	return lock, nil
}

func (l *phoneLink) PrepareImage(ctx context.Context) (string, bool, error) {
	if l.DiskImageMounted() {
		return "", true, nil
	}
	if err := l.MountDiskImage(ctx, l.cfg.ImageDir); err != nil {
		return "", false, fault.Wrap(fault.Internal, err, "can't mount Apple's developer disk image", "check that the phone has internet and is unlocked; set image_dir if Xcode isn't installed here")
	}
	return "mounted", false, nil
}

func (l *phoneLink) PrepareWDA(ctx context.Context) (string, bool, error) {
	installed, err := l.InstalledBuild(ctx, l.dev.WDABundleID)
	if err != nil {
		return "", false, err
	}
	file := l.reg.WDAPath()
	app, err := phone.ReadSignedApp(file)
	if err != nil {
		if installed != "" {
			return "no signed file here; using the installed build " + installed, true, nil
		}
		return "", false, fault.Wrap(fault.WDANotSigned, err, "WDA isn't installed and there is no usable signed file", renewFix)
	}
	if installed == app.Build {
		return "build " + installed, true, nil
	}
	switch {
	case app.BundleID != l.dev.WDABundleID:
		return "", false, fault.New(fault.WDANotSigned, fmt.Sprintf("the signed WDA has bundle ID %s, not %s", app.BundleID, l.dev.WDABundleID), renewFix)
	case time.Now().After(app.Expires):
		return "", false, fault.New(fault.SignatureExpired, "the signed WDA expired on "+app.Expires.Format(time.DateOnly), renewFix)
	case !slices.ContainsFunc(app.UDIDs, func(u string) bool { return strings.EqualFold(u, l.dev.UDID) }):
		return "", false, fault.New(fault.WDANotSigned, "the signed WDA doesn't cover this phone", renewFix)
	}
	return "build " + app.Build, false, l.Install(ctx, file)
}

const renewFix = "run `airswipe signing renew` on the master, then `airswipe sync` on other computers"

func (l *phoneLink) WatchApps(ctx context.Context) (appWatch, error) {
	w, err := l.Session.WatchApps(ctx)
	if err != nil {
		return nil, err
	}
	return w, nil
}

func (l *phoneLink) StartWDA(ctx context.Context, onSlow func()) (driver, error) {
	w, err := wda.Start(ctx, l.Session, wda.Options{BundleID: l.dev.WDABundleID, OnSlow: onSlow})
	if err != nil {
		return nil, err
	}
	return w, nil
}
