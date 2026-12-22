package device

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/tunnel"

	"github.com/nicorobinreal/airswipe/daemon/internal/apple"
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
	// KnownWDA returns the signed build if it was on the phone last time. It doesn't ask the phone.
	KnownWDA() (build string, ok bool)
	WatchApps(ctx context.Context) (appWatch, error)
	StartWDA(ctx context.Context, onSlow func()) (driver, error)
	// AirswipePins returns the versions of the airswipe apps on the phone, by bundle ID.
	AirswipePins(ctx context.Context) (map[string]int, error)
	// Launch opens an app without controlling the phone.
	Launch(ctx context.Context, bundleID string) error
	Install(ctx context.Context, file string) error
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
	signer  signer
}

// NewConnector returns the connector for real phones.
func NewConnector(cfg config.Config, reg registry.Registry, version string, sign *apple.Signer) connector {
	return func(ctx context.Context, d registry.Device, step stepFunc) (link, error) {
		var (
			dial tunnel.DialFunc
			rec  phone.Record
			addr string
		)
		err := step("resolve", 5*time.Second, func(ctx context.Context) (string, bool, error) {
			if !d.Remote() {
				return "", false, fault.New(fault.NotConfigured, "this phone only has the apps, without remote access", "to add it, put the phone on the cable and run `airswipe device onboard --remote`")
			}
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
		return &phoneLink{Session: s, dev: d, reg: reg, cfg: cfg, version: version, signer: sign}, nil
	}
}

// CableFirst returns a connector that uses the cable if the phone is on it, and otherwise Tailscale.
func CableFirst(cfg config.Config, reg registry.Registry, version string, sign *apple.Signer) connector {
	remote := NewConnector(cfg, reg, version, sign)
	return func(ctx context.Context, d registry.Device, step stepFunc) (link, error) {
		all, _ := ios.ListDevices() // without the cable's service there is no cable
		for _, entry := range all.DeviceList {
			if entry.Properties.ConnectionType != "USB" || entry.Properties.SerialNumber != d.UDID {
				continue
			}
			var s *phone.Session
			err := step("tunnel", 15*time.Second, func(ctx context.Context) (string, bool, error) {
				var err error
				if s, err = phone.ConnectUSB(ctx, entry); err != nil {
					err = fault.Wrap(fault.TunnelFailed, err, "can't connect over the cable", "unlock the phone, and tap Trust if it asks")
				}
				return "cable", false, err
			})
			if err != nil {
				return nil, err
			}
			return &phoneLink{Session: s, dev: d, reg: reg, cfg: cfg, version: version, signer: sign}, nil
		}
		if !d.Remote() {
			return nil, fault.New(fault.Unreachable, "the phone isn't on the cable, and this computer has no remote access to it", "connect the phone with a cable")
		}
		return remote(ctx, d, step)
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
		return "", true, nil // iOS mounts it only in Developer Mode, and a change of that restarts the phone
	}
	if on, err := l.DeveloperMode(withTimeout(ctx, 10*time.Second)); err == nil && !on {
		return "", false, developerModeError()
	}
	dir, err := l.reg.FetchImage(ctx, l.cfg.ImageDir)
	if err == nil {
		err = l.MountDiskImage(ctx, dir)
	}
	if err != nil {
		return "", false, fault.Wrap(fault.Internal, err, "can't install Apple's developer disk image", "check that this computer has internet, and that the phone is unlocked and has iOS 26.4 or later")
	}
	return "mounted", false, nil
}

func developerModeError() *fault.Error {
	return fault.New(fault.NeedsHuman, "Developer Mode is off", "on the iPhone, turn it on under Settings > Privacy & Security > Developer Mode. The phone restarts; then unlock it and confirm. If the setting is missing, run `airswipe device onboard` on the master")
}

func (l *phoneLink) PrepareWDA(ctx context.Context) (string, bool, error) {
	if apple.BundleID(l.reg.Dir) != "" {
		return prepareSigned(ctx, l, l.signer, l.dev, func(state string) { _ = l.reg.SaveInstalled(l.dev, state) })
	}
	file := l.reg.WDAPath()
	app, err := phone.ReadSignedApp(file)
	if err != nil {
		return "", false, fault.Wrap(fault.WDANotSigned, err, "there is no usable signed WDA here", renewFix)
	}
	installed, err := l.InstalledBuild(ctx, app.BundleID)
	if err != nil {
		return "", false, err
	}
	install, err := needsInstall(app, l.dev, installed, time.Now())
	if err != nil {
		return "", false, err
	}
	if install {
		if err := l.Install(ctx, file); err != nil {
			return "", false, err
		}
	}
	companion, err := l.prepareCompanion(ctx)
	if err != nil {
		return "", false, err
	}
	install = install || companion
	_ = l.reg.SaveInstalled(l.dev, app.Build) // only saves time
	return "build " + app.Build, !install, nil
}

// prepareCompanion installs the companion app if it is missing or older. Without a signed file
// here, as on computers that synced from an older master, it does nothing.
func (l *phoneLink) prepareCompanion(ctx context.Context) (installed bool, err error) {
	file := l.reg.CompanionPath()
	app, err := phone.ReadSignedApp(file)
	if err != nil {
		return false, nil
	}
	build, err := l.InstalledBuild(ctx, app.BundleID)
	if err != nil || build == app.Build || time.Now().After(app.Expires) ||
		!slices.ContainsFunc(app.UDIDs, func(u string) bool { return strings.EqualFold(u, l.dev.UDID) }) {
		return false, err
	}
	if err := l.Install(ctx, file); err != nil {
		return false, fault.Wrap(fault.Internal, err, "can't install the companion app", "try again")
	}
	return true, nil
}

func (l *phoneLink) KnownWDA() (string, bool) {
	if id := apple.BundleID(l.reg.Dir); id != "" {
		pin, err := l.signer.Pin()
		return strconv.Itoa(pin), err == nil && knownSigned(l.reg.Installed(l.dev), id, pin)
	}
	app, err := phone.ReadSignedApp(l.reg.WDAPath())
	if err != nil {
		return "", false
	}
	install, err := needsInstall(app, l.dev, l.reg.Installed(l.dev), time.Now())
	return app.Build, err == nil && !install
}

// needsInstall compares the signed file with the installed build. It fails if the phone
// wouldn't start the app, even if that is already installed.
func needsInstall(app phone.SignedApp, dev registry.Device, installed string, now time.Time) (bool, error) {
	switch {
	case strings.Contains(app.BundleID, "WebDriverAgent"): // signed by an older airswipe
		return false, fault.New(fault.WDANotSigned, "the signed app here is WebDriverAgent, which the airswipe app replaces", renewFix)
	case app.BundleID != dev.WDABundleID: // signed again since this phone was looked up
		return false, fault.New(fault.WDANotSigned, "the signed WDA just changed", "try again")
	case now.After(app.Expires):
		return false, fault.New(fault.SignatureExpired, "the signed WDA expired on "+app.Expires.Format(time.DateOnly), renewFix)
	case installed == app.Build:
		return false, nil
	case !slices.ContainsFunc(app.UDIDs, func(u string) bool { return strings.EqualFold(u, dev.UDID) }):
		return false, fault.New(fault.WDANotSigned, "the signed WDA doesn't cover this phone", renewFix)
	}
	return true, nil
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
		return nil, phone.ExplainLaunch(err)
	}
	// Only once it runs: iOS starts its app again with one listener, for this test.
	if err := l.EndOverlay(withTimeout(ctx, 5*time.Second)); err != nil {
		slog.Warn("can't clear old touch listeners", "device", l.dev.UDID, "error", err.Error())
	}
	return w, nil
}
