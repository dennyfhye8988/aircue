package phone

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/danielpaulus/go-ios/ios/installationproxy"
	"github.com/danielpaulus/go-ios/ios/instruments"
)

// AppWatch follows which apps are on screen, as reported by iOS. It works without WDA.
type AppWatch struct {
	stop func() error
	list func() (map[string]string, error) // app path to bundle ID

	mu      sync.Mutex
	ids     map[string]string
	running map[string]bool // paths
	err     error
	changed time.Time
}

// WatchApps starts following apps and waits until iOS has reported the open ones.
func (s *Session) WatchApps(ctx context.Context) (*AppWatch, error) {
	list := func() (map[string]string, error) { return s.appIDs() }
	ids, err := within(ctx, list)
	if err != nil {
		return nil, err
	}
	next, stop, err := instruments.ListenAppStateNotifications(s.Device)
	if err != nil {
		return nil, err
	}
	w := newAppWatch(ids, list, stop)
	go w.follow(next)
	for {
		select {
		case <-ctx.Done():
			w.Close()
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
		w.mu.Lock()
		quiet, err := time.Since(w.changed) > 400*time.Millisecond, w.err
		w.mu.Unlock()
		if err != nil {
			w.Close()
			return nil, err
		}
		if quiet {
			return w, nil
		}
	}
}

func newAppWatch(ids map[string]string, list func() (map[string]string, error), stop func() error) *AppWatch {
	return &AppWatch{ids: ids, list: list, stop: stop, running: map[string]bool{}, changed: time.Now()}
}

func (w *AppWatch) follow(next func() (map[string]any, error)) {
	for {
		n, err := next()
		if err != nil {
			w.mu.Lock()
			w.err = err
			w.mu.Unlock()
			return
		}
		app, _ := n["execName"].(string)
		state, _ := n["state_description"].(string)
		w.note(appPath(app), state)
	}
}

func (w *AppWatch) note(app, state string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.changed = time.Now()
	if state == "Running" {
		w.running[app] = true
	} else {
		delete(w.running, app)
	}
}

// Running returns the bundle IDs of the apps on screen. Home Screen widgets and WDA's own
// runner count too. It fails if iOS stopped reporting or an app is unknown.
func (w *AppWatch) Running() ([]string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return nil, w.err
	}
	var out []string
	for app := range w.running {
		id, ok := w.ids[app]
		if !ok { // installed or updated after we read the list
			ids, err := w.list()
			if err != nil {
				return nil, err
			}
			if id, ok = ids[app]; !ok {
				return nil, errors.New("iOS reported an unknown app")
			}
			w.ids = ids
		}
		out = append(out, id)
	}
	return out, nil
}

// Close stops following.
func (w *AppWatch) Close() { _ = w.stop() }

func (s *Session) appIDs() (map[string]string, error) {
	c, err := installationproxy.New(s.Device)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	apps, err := c.BrowseAllApps()
	if err != nil {
		return nil, err
	}
	ids := make(map[string]string, len(apps))
	for _, a := range apps {
		ids[appPath(a.Path())] = a.CFBundleIdentifier()
	}
	return ids, nil
}

// appPath makes paths from different services comparable.
func appPath(p string) string { return strings.TrimSuffix(strings.TrimPrefix(p, "/private"), "/") }
