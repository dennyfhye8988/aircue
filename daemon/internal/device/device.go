// Package device controls phones: one Device per phone owns its tunnel, lock and WDA.
package device

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/nicorobinreal/airswipe/daemon/internal/apple"
	"github.com/nicorobinreal/airswipe/daemon/internal/config"
	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/phone"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

const (
	homeScreen   = "com.apple.springboard"
	passcodeHint = "If the phone asks, enter the passcode to allow UI Automation"
)

// Event is one line of progress.
type Event struct {
	Step   string       `json:"step,omitempty"`
	Status string       `json:"status"` // start, ok, skip, fail, info or done
	MS     int64        `json:"ms,omitempty"`
	Detail string       `json:"detail,omitempty"`
	Error  *fault.Error `json:"error,omitempty"`
}

type stepFunc func(name string, limit time.Duration, f func(context.Context) (detail string, skipped bool, err error)) error

// UpOptions for Up.
type UpOptions struct {
	Wait   bool // wait for another computer to finish
	Return bool // go back afterwards to the app the owner was in
}

// State is what status shows.
type State struct {
	State     string       `json:"state"` // down, starting or up
	Since     *time.Time   `json:"since,omitempty"`
	LastError *fault.Error `json:"last_error,omitempty"`
}

// Device controls one phone.
type Device struct {
	info    registry.Device
	reg     registry.Registry
	cfg     config.Config
	connect connector
	log     *slog.Logger

	op chan struct{} // held by the one operation that may change the connection

	mu       sync.Mutex
	cur      *active            // nil unless WDA is up
	ending   *active            // ended, but not released yet
	graceful bool               // how to release ending
	cancelUp context.CancelFunc // nil unless an up is in progress
	spare    link               // tunnel kept for a quick restart
	spareEnd *time.Timer
	lastErr  *fault.Error
}

// active is a phone under control.
type active struct {
	ctx      context.Context // ends when control of the phone ends
	cancel   context.CancelFunc
	link     link
	lease    lease
	driver   driver
	apps     appWatch // nil if it isn't needed
	returnTo string   // the owner's app; "" means the Home Screen
	goBack   bool
	since    time.Time

	// guarded by Device.mu
	requests int
	lastUse  time.Time
}

func (a *active) lost() bool {
	if a.lease == nil {
		return false
	}
	select {
	case <-a.lease.Lost():
		return true
	default:
		return false
	}
}

func newDevice(info registry.Device, reg registry.Registry, cfg config.Config, connect connector, log *slog.Logger) *Device {
	return &Device{info: info, reg: reg, cfg: cfg, connect: connect, log: log.With("device", info.UDID), op: make(chan struct{}, 1)}
}

// State returns the live state.
func (d *Device) State() State {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := State{State: "down", LastError: d.lastErr}
	switch {
	case d.cur != nil:
		since := d.cur.since
		s.State, s.Since = "up", &since
	case d.cancelUp != nil:
		s.State = "starting"
	}
	return s
}

// Busy reports whether the daemon must stay alive for this phone.
func (d *Device) Busy() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cur != nil || d.ending != nil || d.cancelUp != nil || len(d.op) > 0
}

// Up takes the phone and starts WDA. If WDA is already up, it does nothing. If it fails, or
// ctx ends, the phone is released.
func (d *Device) Up(ctx context.Context, opts UpOptions, emit func(Event)) (err error) {
	select {
	case d.op <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-d.op }()
	d.finishEnding()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	d.mu.Lock()
	if d.cur != nil {
		d.cur.lastUse = time.Now()
		d.mu.Unlock()
		emit(Event{Step: "ready", Status: "skip", Detail: "already up"})
		return nil
	}
	d.cancelUp = cancel
	l := d.takeSpare()
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		d.cancelUp = nil
		d.lastErr = nil
		if err != nil {
			d.lastErr = fault.From(err)
		}
		d.mu.Unlock()
	}()

	a := &active{link: l, goBack: opts.Return}
	a.ctx, a.cancel = context.WithCancel(context.Background())
	step := func(name string, limit time.Duration, f func(context.Context) (string, bool, error)) error {
		emit(Event{Step: name, Status: "start"})
		start := time.Now()
		stepCtx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		detail, skipped, err := f(stepCtx)
		e := Event{Step: name, Status: "ok", MS: time.Since(start).Milliseconds(), Detail: detail}
		if skipped {
			e.Status = "skip"
		}
		if err != nil && ctx.Err() != nil {
			err = fault.New(fault.Internal, "stopped before it was done", "")
			if a.lost() {
				err = fault.New(fault.Lost, "the phone stopped answering", "try again")
			}
		}
		if err != nil {
			e.Status, e.Error = "fail", fault.At(name, err)
			err = e.Error
		}
		emit(e)
		d.log.Info("step", "step", name, "status", e.Status, "ms", e.MS)
		return err
	}

	defer func() {
		if err != nil {
			d.teardown(a, false)
		}
	}()

	if l != nil {
		if _, err := l.Locked(withTimeout(ctx, 3*time.Second)); err != nil { // the old tunnel died
			_ = l.Close()
			a.link = nil
		} else {
			emit(Event{Step: "tunnel", Status: "skip", Detail: "still open"})
		}
	}
	if a.link == nil {
		if l, err = d.connect(ctx, d.info, step); err != nil {
			return err
		}
		a.link = l
	}
	lockLimit := 60 * time.Second // the lock itself gives up after 45 s
	if opts.Wait {
		lockLimit = 24 * time.Hour
	}
	if err := step("lock", lockLimit, func(ctx context.Context) (_ string, _ bool, err error) {
		a.lease, err = a.link.AcquireLock(ctx, opts.Wait)
		return "", false, err
	}); err != nil {
		return err
	}
	// From here another computer may take over if the phone stops answering, so stop then.
	go func() {
		select {
		case <-a.lease.Lost():
			cancel()
		case <-ctx.Done():
		}
	}()
	if locked, err := a.link.Locked(withTimeout(ctx, 10*time.Second)); err == nil && locked {
		return fault.At("lock", lockedError())
	}
	if err := step("ddi", 120*time.Second, a.link.PrepareImage); err != nil {
		return err
	}
	assumed := false // that the right WDA is installed, because it was last time
	if err := step("install", 180*time.Second, func(ctx context.Context) (string, bool, error) {
		if pin, ok := a.link.KnownWDA(); ok {
			assumed = true
			return fmt.Sprintf("version %d, as last time", pin), true, nil
		}
		return a.link.PrepareWDA(ctx)
	}); err != nil {
		return err
	}
	if err := step("apps", 10*time.Second, func(ctx context.Context) (string, bool, error) {
		if !opts.Return && len(d.cfg.Apps.Blocked) == 0 {
			return "", true, nil
		}
		w, err := a.link.WatchApps(ctx)
		if err == nil {
			a.apps = w
			if !opts.Return {
				return "", false, nil
			}
			a.returnTo, err = d.ownersApp(w)
		}
		if err == nil || (a.apps == nil && len(d.cfg.Apps.Blocked) > 0) {
			return "", false, err
		}
		a.goBack = false
		return "can't tell which app is open, so it won't be reopened afterwards", false, nil
	}); err != nil {
		return err
	}
	start := func(stepCtx context.Context) (string, bool, error) {
		var err error
		a.driver, err = a.link.StartWDA(stepCtx, func() {
			emit(Event{Step: "ready", Status: "info", Detail: passcodeHint})
		})
		if err != nil && stepCtx.Err() == context.DeadlineExceeded && ctx.Err() == nil {
			err = fault.Wrap(fault.NeedsHuman, err, "WDA did not start", "unlock the phone, try again and enter the passcode when it asks")
		}
		return "", false, err
	}
	err = step("ready", 75*time.Second, func(stepCtx context.Context) (string, bool, error) {
		detail, skipped, err := start(stepCtx)
		if err == nil || !assumed || stepCtx.Err() != nil {
			return detail, skipped, err
		}
		// Perhaps WDA was removed since last time. Check that now, and try again if it was.
		_, installed, checkErr := a.link.PrepareWDA(stepCtx)
		if checkErr != nil {
			return "", false, checkErr
		}
		if installed {
			return detail, skipped, err
		}
		_, _, err = start(stepCtx)
		return "after installing WDA again", false, err
	})
	if err != nil {
		return err
	}

	a.since = time.Now()
	a.lastUse = a.since
	d.mu.Lock()
	d.cur = a
	d.mu.Unlock()
	go d.supervise(a)
	return nil
}

// ownersApp returns the app on screen, or "" for the Home Screen.
func (d *Device) ownersApp(w appWatch) (string, error) {
	running, err := w.Running()
	if err != nil {
		return "", err
	}
	app := ""
	for _, id := range running {
		if isHome(id) || id == d.info.WDABundleID {
			continue
		}
		if app != "" {
			return "", errors.New("several apps are open")
		}
		app = id
	}
	return app, nil
}

// isHome recognises the Home Screen, including the process that draws its widgets.
func isHome(id string) bool {
	return id == homeScreen || strings.HasPrefix(id, "com.apple.chrono.")
}

func lockedError() *fault.Error {
	return fault.New(fault.NeedsHuman, "the phone is locked", "unlock the phone and try again")
}

// supervise ends control when the phone is lost, WDA quits or nobody uses it.
func (d *Device) supervise(a *active) {
	idle := d.cfg.Timeouts.WDAIdle.Duration
	tick := time.NewTicker(min(time.Second, idle/4))
	defer tick.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-a.lease.Lost():
			d.end(a, 0, fault.New(fault.Lost, "the phone stopped answering", "start it again"))
			return
		case <-a.driver.Done():
			d.end(a, 0, fault.New(fault.Lost, "WDA stopped by itself", "start it again"))
			return
		case <-tick.C:
			if d.end(a, idle, nil) {
				return
			}
		}
	}
}

// end stops control of a, unless someone else already did. With unusedFor, it does so only if
// nobody used the phone for that long, and then releases it gracefully. Requests fail at
// once; releasing waits for its turn. It reports whether control has ended.
func (d *Device) end(a *active, unusedFor time.Duration, reason *fault.Error) bool {
	d.mu.Lock()
	if d.cur != a {
		d.mu.Unlock()
		return true
	}
	if unusedFor > 0 && (a.requests > 0 || time.Since(a.lastUse) < unusedFor) {
		d.mu.Unlock()
		return false
	}
	d.cur, d.ending, d.graceful = nil, a, reason == nil
	a.cancel()
	if reason != nil {
		d.lastErr = reason
		d.log.Warn("ended", "code", reason.Code, "reason", reason.Message)
	} else {
		d.log.Info("ended", "reason", "idle")
	}
	d.mu.Unlock()
	d.op <- struct{}{}
	defer func() { <-d.op }()
	d.finishEnding()
	return true
}

// finishEnding releases a phone that end gave up, unless that is done. The caller holds d.op.
// A start that gets its turn before end does must do this first, or it would wait for a lock
// that we hold ourselves.
func (d *Device) finishEnding() {
	d.mu.Lock()
	a, graceful := d.ending, d.graceful
	d.mu.Unlock()
	if a == nil {
		return
	}
	d.teardown(a, graceful)
	d.mu.Lock()
	d.ending = nil
	d.mu.Unlock()
}

// Down stops WDA and releases the phone. It also stops an up in progress.
func (d *Device) Down(ctx context.Context) error {
	d.mu.Lock()
	if d.cancelUp != nil {
		d.cancelUp()
	}
	d.mu.Unlock()
	select {
	case d.op <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-d.op }()
	d.finishEnding()
	d.mu.Lock()
	a := d.cur
	d.cur = nil
	d.mu.Unlock()
	if a != nil {
		d.teardown(a, true)
	}
	return nil
}

// teardown releases whatever a holds. The caller holds d.op. With graceful, it returns to the
// owner's app if asked to, and keeps the tunnel for a while.
func (d *Device) teardown(a *active, graceful bool) {
	a.cancel()
	if graceful && a.goBack && a.driver != nil {
		d.returnToOwner(a)
	}
	if a.apps != nil {
		a.apps.Close()
	}
	var err error
	if a.driver != nil {
		err = errors.Join(err, a.driver.Stop())
	}
	if a.lease != nil {
		err = errors.Join(err, a.lease.Release())
	}
	if err != nil {
		d.log.Warn("release", "error", err)
	}
	if a.link == nil {
		return
	}
	if !graceful || err != nil {
		_ = a.link.Close()
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	l := a.link
	d.spare = l
	d.spareEnd = time.AfterFunc(d.cfg.Timeouts.TunnelGrace.Duration, func() {
		d.mu.Lock()
		mine := d.spare == l
		if mine {
			d.spare = nil
		}
		d.mu.Unlock()
		if mine {
			_ = l.Close()
		}
	})
}

func (d *Device) returnToOwner(a *active) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var locked bool
	if err := a.driver.Call(ctx, http.MethodGet, "/wda/locked", nil, &locked); err != nil || locked {
		return
	}
	var err error
	if a.returnTo == "" || d.blocked(a.returnTo) {
		err = a.driver.Call(ctx, http.MethodPost, "/wda/homescreen", struct{}{}, nil)
	} else {
		err = a.driver.Call(ctx, http.MethodPost, "/wda/apps/launchUnattached", map[string]string{"bundleId": a.returnTo}, nil)
	}
	if err != nil {
		d.log.Warn("could not return to the owner's app")
	}
}

// takeSpare returns the kept tunnel, if any. The caller holds d.mu.
func (d *Device) takeSpare() link {
	l := d.spare
	if l != nil {
		d.spareEnd.Stop()
		d.spare = nil
	}
	return l
}

// Close releases the phone and closes its tunnel.
func (d *Device) Close(ctx context.Context) {
	_ = d.Down(ctx)
	d.mu.Lock()
	l := d.takeSpare()
	d.mu.Unlock()
	if l != nil {
		_ = l.Close()
	}
}

// withTimeout is for short calls where leaving the timer to expire is fine.
func withTimeout(ctx context.Context, t time.Duration) context.Context {
	c, cancel := context.WithTimeout(ctx, t)
	context.AfterFunc(c, cancel)
	return c
}

// Manager has one Device per known phone.
type Manager struct {
	reg     registry.Registry
	cfg     config.Config
	connect connector
	log     *slog.Logger

	mu      sync.Mutex
	devices map[string]*Device
}

func NewManager(reg registry.Registry, cfg config.Config, connect connector, log *slog.Logger) *Manager {
	return &Manager{reg: reg, cfg: cfg, connect: connect, log: log, devices: map[string]*Device{}}
}

// Get returns the phone called name.
func (m *Manager) Get(name string) (*Device, error) {
	info, err := m.reg.Find(name)
	if err != nil {
		return nil, err
	}
	return m.get(info), nil
}

func (m *Manager) get(info registry.Device) *Device {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.devices[info.UDID]
	if d == nil || (d.info != info && !d.Busy()) { // the phone's file changed
		if d != nil {
			go d.Close(context.Background())
		}
		d = newDevice(info, m.reg, m.cfg, m.connect, m.log)
		m.devices[info.UDID] = d
	}
	return d
}

// Info is a known phone and its state.
type Info struct {
	UDID   string `json:"udid"`
	Alias  string `json:"alias,omitempty"`
	IP     string `json:"ip,omitempty"`
	Remote bool   `json:"remote"` // false: the phone only has the app
	State
	SignedWDA *SignedWDA `json:"signed_wda,omitempty"` // the signed file on this computer
}

type SignedWDA struct {
	Build   string    `json:"build"`
	Expires time.Time `json:"expires"`
}

func (d *Device) Info() Info {
	i := Info{UDID: d.info.UDID, Alias: d.info.Alias, IP: d.info.IP, Remote: d.info.Remote(), State: d.State()}
	if app, err := phone.ReadSignedApp(apple.SignedPath(d.reg.Dir)); err == nil {
		i.SignedWDA = &SignedWDA{Build: app.Build, Expires: app.Expires}
	}
	return i
}

func (m *Manager) List() ([]Info, error) {
	all, err := m.reg.List()
	if err != nil {
		return nil, err
	}
	out := make([]Info, 0, len(all))
	for _, r := range all {
		out = append(out, m.get(r).Info())
	}
	return out, nil
}

// Busy reports whether any phone is in use.
func (m *Manager) Busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.devices {
		if d.Busy() {
			return true
		}
	}
	return false
}

// Close releases every phone.
func (m *Manager) Close(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var wg sync.WaitGroup
	for _, d := range m.devices {
		wg.Go(func() { d.Close(ctx) })
	}
	wg.Wait()
}
