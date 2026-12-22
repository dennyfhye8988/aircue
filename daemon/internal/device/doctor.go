package device

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/nicorobinreal/airswipe/daemon/internal/apple"
	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/network"
	"github.com/nicorobinreal/airswipe/daemon/internal/phone"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

// Check is one line of a doctor report.
type Check struct {
	Name   string     `json:"name"`
	Status string     `json:"status"` // ok, warn or fail
	Detail string     `json:"detail,omitempty"`
	Fix    string     `json:"fix,omitempty"`
	Code   fault.Code `json:"code,omitempty"` // why it failed
}

func failed(name string, err error) Check {
	e := fault.From(err)
	return Check{Name: name, Status: "fail", Detail: e.Message, Fix: e.Fix, Code: e.Code}
}

// Inspection is what doctor reads from the phone.
type Inspection struct {
	ImageMounted bool
	DevModeOff   bool   // false if the phone didn't say
	Build        string // of the installed WDA; "" if it isn't installed
	BuildErr     error
	LockTaken    bool
	LockOwner    string
	LockErr      error
}

func (l *phoneLink) Inspect(ctx context.Context) Inspection {
	i := Inspection{ImageMounted: l.DiskImageMounted()}
	on, err := l.DeveloperMode(withTimeout(ctx, 10*time.Second))
	i.DevModeOff = err == nil && !on
	i.Build, i.BuildErr = l.InstalledBuild(ctx, l.dev.WDABundleID)
	var owner *phone.Owner
	i.LockTaken, owner, i.LockErr = l.LockHolder(ctx)
	if owner != nil {
		i.LockOwner = owner.Host
	}
	return i
}

// Doctor checks everything that up needs. It changes nothing on the phone.
func (d *Device) Doctor(ctx context.Context) []Check {
	if !d.info.Remote() {
		return []Check{{Name: "remote", Status: "ok", Detail: "off: the phone only has the apps"}, fileCheck(d.reg, nil)}
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	checks := tailscaleChecks(ctx, d.info)

	d.mu.Lock()
	a := d.cur
	d.mu.Unlock()
	var l link
	if a != nil {
		l = a.link
		checks = append(checks, Check{Name: "connection", Status: "ok", Detail: "WDA is running"})
	} else {
		select {
		case d.op <- struct{}{}:
		case <-ctx.Done():
			return append(checks, failed("connection", fault.New(fault.Busy, "the phone is being started or stopped", "try again")))
		}
		defer func() { <-d.op }()
		d.finishEnding()
		start := time.Now()
		var err error
		l, err = d.connect(ctx, d.info, func(name string, limit time.Duration, f func(context.Context) (string, bool, error)) error {
			ctx, cancel := context.WithTimeout(ctx, limit)
			defer cancel()
			_, _, err := f(ctx)
			return err
		})
		if err != nil {
			return append(checks, failed("connection", err), fileCheck(d.reg, nil))
		}
		defer l.Close()
		checks = append(checks, Check{Name: "connection", Status: "ok", Detail: fmt.Sprintf("%d ms", time.Since(start).Milliseconds())})
	}

	locked, err := l.Locked(ctx)
	switch {
	case err != nil:
		checks = append(checks, failed("unlocked", err))
	case locked:
		checks = append(checks, failed("unlocked", lockedError()))
	default:
		checks = append(checks, Check{Name: "unlocked", Status: "ok"})
	}

	i := l.Inspect(ctx)
	switch {
	case i.LockErr != nil:
		checks = append(checks, failed("lock", i.LockErr))
	case i.LockTaken && a != nil:
		checks = append(checks, Check{Name: "lock", Status: "ok", Detail: "held by this computer"})
	case i.LockTaken:
		who := i.LockOwner
		if who == "" {
			who = "an unknown computer"
		}
		checks = append(checks, Check{Name: "lock", Status: "warn", Detail: "held by " + who, Code: fault.Busy, Fix: "wait until it is done; after a crash the phone frees the lock in about 30 s"})
	default:
		checks = append(checks, Check{Name: "lock", Status: "ok", Detail: "free"})
	}

	if i.DevModeOff {
		checks = append(checks, failed("developer mode", developerModeError()))
	}
	image := Check{Name: "disk image", Status: "ok", Detail: "mounted"}
	if !i.ImageMounted {
		image.Detail = "not mounted; the next start installs it"
		if _, err := os.Stat(filepath.Join(d.cfg.ImageDir, "BuildManifest.plist")); err != nil && d.cfg.ImageDir != "" {
			image = Check{Name: "disk image", Status: "fail", Detail: "not mounted, and there is no image in " + d.cfg.ImageDir, Fix: "run `airswipe config unset image_dir`", Code: fault.NotConfigured}
		}
	}
	checks = append(checks, image)
	if i.BuildErr != nil {
		return append(checks, failed("WDA", i.BuildErr))
	}
	return append(checks, fileCheck(d.reg, &i.Build))
}

func tailscaleChecks(ctx context.Context, info registry.Device) []Check {
	status, err := network.ReadStatus(ctx)
	if err != nil {
		return []Check{failed("tailscale", fault.New(fault.NotConfigured, err.Error(), "start Tailscale and sign in"))}
	}
	p, ok := status.Find(info)
	switch {
	case !ok:
		return []Check{{Name: "tailscale", Status: "warn", Detail: "the phone isn't in this computer's Tailscale list", Fix: "check the Tailscale app on the phone, and the access rules"}}
	case !p.Online:
		return []Check{{Name: "tailscale", Status: "warn", Detail: "the phone is offline in Tailscale", Fix: "open the Tailscale app on the phone and connect"}}
	}
	return []Check{{Name: "tailscale", Status: "ok", Detail: "the phone is online"}}
}

// fileCheck compares the signed WDA on this computer with the installed build. installed is nil
// if the phone couldn't be asked.
func fileCheck(reg registry.Registry, installed *string) Check {
	if apple.BundleID(reg.Dir) != "" {
		return signedCheck(reg)
	}
	c := Check{Name: "WDA", Status: "ok"}
	app, err := phone.ReadSignedApp(reg.WDAPath())
	have := installed != nil && *installed != ""
	switch {
	case err != nil && have:
		c.Detail = "build " + *installed + " is installed; there is no signed file here to check its expiry date"
	case err != nil && installed == nil:
		c.Status, c.Detail = "warn", "no signed file here"
	case err != nil:
		c = Check{Name: "WDA", Status: "fail", Detail: "not installed, and no signed file here", Fix: renewFix, Code: fault.WDANotSigned}
	case time.Now().After(app.Expires):
		c = Check{Name: "WDA", Status: "fail", Detail: "the signature expired on " + app.Expires.Format(time.DateOnly), Fix: renewFix, Code: fault.SignatureExpired}
	default:
		c.Detail = "build " + app.Build + ", valid until " + app.Expires.Format(time.DateOnly)
		if time.Until(app.Expires) < 30*24*time.Hour {
			c.Status, c.Fix = "warn", renewFix
		}
		if installed != nil && *installed != app.Build {
			c.Detail += "; the next start installs it"
		}
	}
	return c
}

// signedCheck is about signing with an Apple account. The next start renews the app itself, so only
// what a person has to renew counts.
func signedCheck(reg registry.Registry) Check {
	const month = 30 * 24 * time.Hour
	login, cert, err := apple.Expiry(reg.Dir)
	if err != nil {
		return failed("signing", err)
	}
	first, what := login, "the Apple login"
	if cert.Before(first) {
		first, what = cert, "the signing certificate"
	}
	c := Check{Name: "signing", Status: "ok", Detail: what + " is valid until " + first.Format(time.DateOnly)}
	if time.Until(first) < month {
		c.Status, c.Fix = "warn", "run `airswipe login` on the master"
	}
	if time.Now().After(first) {
		c.Status, c.Detail, c.Code = "fail", what+" expired on "+first.Format(time.DateOnly), fault.SignatureExpired
	}
	return c
}
