// Package wda starts WebDriverAgent on a phone and talks to it through the tunnel.
package wda

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/danielpaulus/go-ios/ios/testmanagerd"

	"github.com/nicorobinreal/airswipe/daemon/internal/phone"
)

const (
	Port       = 8100
	StreamPort = 9100

	testBundle = "WebDriverAgentRunner.xctest"
	slowAfter  = 5 * time.Second
	stopWithin = 5 * time.Second
)

// Options for Start.
type Options struct {
	BundleID string
	// TestBundle is the XCTest bundle inside the app; WDA's if empty.
	TestBundle string
	// Log receives WDA's own log. It can contain what is typed and shown on the phone.
	Log io.Writer
	// OnSlow is called once if WDA takes long to start, usually because iOS asks for the passcode.
	OnSlow func()
}

// Runner is a running WDA.
type Runner struct {
	http   *http.Client
	base   string
	cancel context.CancelFunc
	done   chan struct{}
	err    error // set before done is closed
}

// Start launches WDA, bound to the phone's tunnel address, and waits until it answers.
// ctx limits only the start; use Stop to end WDA.
func Start(ctx context.Context, s *phone.Session, opts Options) (*Runner, error) {
	if opts.Log == nil {
		opts.Log = io.Discard
	}
	runCtx, cancel := context.WithCancel(context.Background())
	r := &Runner{
		base:   "http://" + net.JoinHostPort(s.Address(), strconv.Itoa(Port)),
		cancel: cancel,
		done:   make(chan struct{}),
		http: &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return s.Dial(ctx, Port) },
		}},
	}
	go func() {
		defer close(r.done)
		_, r.err = testmanagerd.RunTestWithConfig(runCtx, testmanagerd.TestConfig{
			TestRunnerBundleId: opts.BundleID,
			XctestConfigName:   cmp.Or(opts.TestBundle, testBundle),
			Device:             s.Device,
			Env: map[string]any{
				// WDA has no password. Binding to the tunnel address is what keeps it private.
				"USE_IP":            s.Address(),
				"USE_PORT":          strconv.Itoa(Port),
				"MJPEG_SERVER_PORT": strconv.Itoa(StreamPort),
			},
			Listener: testmanagerd.NewTestListener(opts.Log, io.Discard, ""),
		})
	}()
	if err := r.waitReady(ctx, opts.OnSlow); err != nil {
		return nil, errors.Join(err, r.Stop())
	}
	return r, nil
}

func (r *Runner) waitReady(ctx context.Context, onSlow func()) error {
	slow := time.NewTimer(slowAfter)
	defer slow.Stop()
	for {
		try, cancel := context.WithTimeout(ctx, 3*time.Second)
		err := r.Call(try, http.MethodGet, "/status", nil, nil)
		cancel()
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("WDA did not answer in time: %w", ctx.Err())
		case <-r.done:
			return fmt.Errorf("WDA stopped while starting: %w", r.exitError())
		case <-slow.C:
			if onSlow != nil {
				onSlow()
			}
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (r *Runner) exitError() error {
	if r.err != nil {
		return r.err
	}
	return errors.New("no reason given")
}

// Done is closed when WDA has stopped.
func (r *Runner) Done() <-chan struct{} { return r.done }

// Call sends a request to WDA and decodes the "value" of its answer into out, if given.
func (r *Runner) Call(ctx context.Context, method, path string, body, out any) error {
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, r.base+path, payload)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var answer struct {
		Value json.RawMessage `json:"value"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		return fmt.Errorf("%s %s: HTTP %d: %w", method, path, resp.StatusCode, err)
	}
	if resp.StatusCode >= 400 {
		var e struct{ Error, Message string }
		_ = json.Unmarshal(answer.Value, &e)
		return fmt.Errorf("%s %s: HTTP %d: %s: %s", method, path, resp.StatusCode, e.Error, e.Message)
	}
	if out != nil {
		return json.Unmarshal(answer.Value, out)
	}
	return nil
}

// Screenshot returns the screen as an encoded image.
func (r *Runner) Screenshot(ctx context.Context) ([]byte, error) {
	var b64 string
	if err := r.Call(ctx, http.MethodGet, "/screenshot", nil, &b64); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(b64)
}

// Stop ends WDA and waits until it is gone.
func (r *Runner) Stop() error {
	r.cancel()
	r.http.CloseIdleConnections()
	select {
	case <-r.done:
		return nil
	case <-time.After(stopWithin):
		return errors.New("the phone did not confirm that WDA stopped")
	}
}
