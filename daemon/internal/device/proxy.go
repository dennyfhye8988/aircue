package device

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/wda"
)

const maxBody = 32 << 20

// WriteError answers with our error. "value" is for WebDriver libraries.
func WriteError(w http.ResponseWriter, err error) {
	e := fault.From(err)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.HTTPStatus())
	_ = json.NewEncoder(w).Encode(struct {
		*fault.Error
		Value map[string]string `json:"value"`
	}{e, map[string]string{"error": "unknown error", "message": string(e.Code) + ": " + e.Message, "stacktrace": ""}})
}

// begin registers a request, which keeps the phone from being idle.
func (d *Device) begin() (*active, func(), error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	a := d.cur
	if a == nil {
		return nil, nil, notUpError()
	}
	a.requests++
	return a, func() {
		d.mu.Lock()
		a.requests--
		a.lastUse = time.Now()
		d.mu.Unlock()
	}, nil
}

// ServeHTTP sends a request to WDA. The path is WDA's own, or /mjpeg for the video stream.
func (d *Device) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a, done, err := d.begin()
	if err != nil {
		WriteError(w, err)
		return
	}
	defer done()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(a.ctx, cancel)()
	r = r.WithContext(ctx)

	if err := d.guard(a, r); err != nil {
		if a.ctx.Err() != nil {
			err = lostError()
		}
		WriteError(w, err)
		return
	}
	port := wda.Port
	if r.URL.Path == "/mjpeg" {
		port = wda.StreamPort
		r.URL.Path, r.URL.RawPath = "/", ""
		go d.watchStream(ctx, a, cancel)
	}
	proxy := httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(&url.URL{Scheme: "http", Host: "phone"})
			p.Out.Host = "localhost"
		},
		Transport: &http.Transport{
			DisableKeepAlives: true, // WDA's server handles one connection at a time well
			DialContext:       func(ctx context.Context, _, _ string) (net.Conn, error) { return a.link.Dial(ctx, port) },
		},
		FlushInterval: -1,
		ErrorLog:      log.New(io.Discard, "", 0), // errors name URLs, which can hold text
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			if a.ctx.Err() != nil {
				WriteError(w, lostError())
				return
			}
			WriteError(w, fault.New(fault.Lost, "no answer from WDA", "try again, or start it again"))
		},
	}
	proxy.ServeHTTP(w, r)
}

func notUpError() *fault.Error {
	return fault.New(fault.NotUp, "WDA isn't running", "run `airswipe wda up`")
}

func lostError() *fault.Error {
	return fault.New(fault.Lost, "control of the phone ended during the request", "run `airswipe wda up` and start a new session")
}

var (
	// Requests that neither show nor change anything on screen.
	passive = regexp.MustCompile(`^(GET /status|GET (/session/[^/]+)?/wda/locked|(GET|DELETE) /session/[^/]+)$`)
	// Typing: the text may well mention an app's ID.
	typing = regexp.MustCompile(`^POST /session/[^/]+(/element/[^/]+/value|/wda/keys|/wda/element/[^/]+/keyboardInput|/actions|/wda/setPasteboard)$`)
	home   = "POST /wda/homescreen"
)

// guard refuses a request if the phone is locked or the owner blocked the app.
func (d *Device) guard(a *active, r *http.Request) error {
	request := r.Method + " " + r.URL.Path
	if passive.MatchString(request) {
		return nil
	}
	if len(d.cfg.Apps.Blocked) > 0 && r.Method != http.MethodGet && !typing.MatchString(request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
		if err != nil {
			return fault.New(fault.Usage, "can't read the request", "")
		}
		if len(body) > maxBody {
			return fault.New(fault.Usage, "the request is too large", "")
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
		if d.mentionsBlocked(body) {
			return blockedError()
		}
	}
	if len(d.cfg.Apps.Blocked) > 0 && strings.Contains(strings.ToLower(r.URL.Path), "/wda/video") {
		return fault.New(fault.Blocked, "screen recording is off while apps are blocked", "use the video stream or screenshots")
	}
	return d.checkScreen(r.Context(), a, request == home)
}

// checkScreen fails if the phone is locked or a blocked app is in front. If it can't tell,
// it fails too.
func (d *Device) checkScreen(ctx context.Context, a *active, leaving bool) error {
	var locked bool
	if err := a.driver.Call(ctx, http.MethodGet, "/wda/locked", nil, &locked); err != nil {
		return fault.New(fault.Lost, "can't check whether the phone is locked", "try again, or start it again")
	}
	if locked {
		return lockedError()
	}
	if len(d.cfg.Apps.Blocked) == 0 || leaving {
		return nil
	}
	// iOS reports changes at once, but also counts an app it is still closing. WDA looks at
	// the screen. Refuse if either of them sees a blocked app.
	running, err := a.apps.Running()
	if err != nil {
		return fault.New(fault.Blocked, "can't check which app is open", "try again, or start it again")
	}
	if slices.ContainsFunc(running, d.blocked) {
		return blockedError()
	}
	var front struct {
		BundleID string `json:"bundleId"`
	}
	if err := a.driver.Call(ctx, http.MethodGet, "/wda/activeAppInfo", nil, &front); err != nil || front.BundleID == "" {
		return fault.New(fault.Blocked, "can't check which app is open", "try again")
	}
	if d.blocked(front.BundleID) {
		return blockedError()
	}
	return nil
}

func blockedError() *fault.Error {
	return fault.New(fault.Blocked, "the owner blocked this app", "go to the Home Screen: POST /wda/homescreen")
}

func (d *Device) blocked(bundleID string) bool {
	for _, b := range d.cfg.Apps.Blocked {
		if strings.EqualFold(b, bundleID) {
			return true
		}
	}
	return false
}

// mentionsBlocked reports whether any text in the JSON body is the ID of a blocked app,
// whatever field it is in.
func (d *Device) mentionsBlocked(body []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(body))
	for {
		t, err := dec.Token()
		if err != nil {
			// WDA may be less strict than we are about broken JSON.
			return !errors.Is(err, io.EOF)
		}
		if s, ok := t.(string); ok && d.blocked(strings.TrimSpace(s)) {
			return true
		}
	}
}

// watchStream ends a video stream when the phone is locked or a blocked app opens.
func (d *Device) watchStream(ctx context.Context, a *active, cancel context.CancelFunc) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
			checkCtx, done := ctx, context.CancelFunc(func() {})
			if len(d.cfg.Apps.Blocked) > 0 { // don't keep showing the screen while WDA is too busy to check
				checkCtx, done = context.WithTimeout(ctx, 5*time.Second)
			}
			err := d.checkScreen(checkCtx, a, false)
			done()
			if err != nil {
				cancel()
				return
			}
		}
	}
}
