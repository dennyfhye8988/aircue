// Command phonecheck tests a phone from start to finish: connect, lock, start WDA, take a
// screenshot (never saved), stop and release.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/danielpaulus/go-ios/ios/golog"
	"github.com/danielpaulus/go-ios/ios/tunnel"

	"github.com/nicorobinreal/airswipe/daemon/internal/phone"
	"github.com/nicorobinreal/airswipe/daemon/internal/wda"
)

var start = time.Now()

func logf(format string, args ...any) {
	fmt.Printf("[%5.1fs] %s\n", time.Since(start).Seconds(), fmt.Sprintf(format, args...))
}

func main() {
	host := flag.String("host", "", "phone's Tailscale IP")
	port := flag.Int("port", 49152, "pairing port")
	record := flag.String("record", "", "pairing record (JSON, mode 0600)")
	bundle := flag.String("bundle", "", "bundle ID of the installed WDA; empty tests only connection and lock")
	hold := flag.Duration("hold", 0, "keep the phone this long, checking it every 5 s")
	verbose := flag.Bool("v", false, "show go-ios logs")
	flag.Parse()
	if !*verbose {
		golog.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, *host, *port, *record, *bundle, *hold); err != nil {
		logf("FAILED: %v", err)
		os.Exit(exitCode(err))
	}
	logf("all good")
}

// exitCode follows the plan's list.
func exitCode(err error) int {
	var busy *phone.BusyError
	switch {
	case errors.As(err, &busy):
		return 10
	case errors.Is(err, tunnel.ErrPairingRejected):
		return 20
	case errors.Is(err, errLost):
		return 18
	}
	return 1
}

var errLost = errors.New("lost the phone")

func run(ctx context.Context, host string, port int, recordPath, bundle string, hold time.Duration) (err error) {
	rec, err := phone.LoadRecord(recordPath)
	if err != nil {
		return err
	}
	connectCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	s, err := phone.Connect(connectCtx, (&net.Dialer{}).DialContext, host, port, rec)
	if err != nil {
		return err
	}
	defer s.Close()
	logf("connected, %d services", len(s.Device.Rsd.GetServices()))

	lock, err := s.AcquireLock(ctx, "phonecheck", false)
	if err != nil {
		return err
	}
	logf("locked")
	defer func() {
		rerr := lock.Release()
		logf("released")
		err = errors.Join(err, rerr)
	}()

	if bundle == "" {
		return wait(ctx, lock, nil, hold, func(context.Context) error { return nil })
	}
	if !s.DiskImageMounted() {
		return errors.New("the developer disk image isn't mounted")
	}
	startCtx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	began := time.Now()
	w, err := wda.Start(startCtx, s, wda.Options{BundleID: bundle, OnSlow: func() {
		logf("still starting: enter the passcode if the phone asks")
	}})
	if err != nil {
		return err
	}
	defer func() {
		serr := w.Stop()
		logf("WDA stopped")
		err = errors.Join(err, serr)
	}()
	logf("WDA ready in %.1fs", time.Since(began).Seconds())

	for _, p := range []int{wda.Port, wda.StreamPort} {
		c, derr := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(host, fmt.Sprint(p)))
		if derr == nil {
			_ = c.Close()
			return fmt.Errorf("port %d is reachable outside the tunnel", p)
		}
	}
	logf("ports %d and %d closed outside the tunnel", wda.Port, wda.StreamPort)

	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := w.Call(callCtx, http.MethodPost, "/wda/homescreen", struct{}{}, nil); err != nil {
		return err
	}
	began = time.Now()
	shot, err := w.Screenshot(callCtx)
	if err != nil {
		return err
	}
	img, format, err := image.DecodeConfig(bytes.NewReader(shot))
	if err != nil {
		return fmt.Errorf("screenshot: %w", err)
	}
	logf("screenshot %dx%d %s in %.2fs (not saved)", img.Width, img.Height, format, time.Since(began).Seconds())

	return wait(ctx, lock, w, hold, func(ctx context.Context) error {
		return w.Call(ctx, http.MethodGet, "/status", nil, nil)
	})
}

// wait keeps the phone for d, checking it every 5 s, and returns early if it is lost.
func wait(ctx context.Context, lock *phone.Lock, w *wda.Runner, d time.Duration, check func(context.Context) error) error {
	var stopped <-chan struct{}
	if w != nil {
		stopped = w.Done()
	}
	end := time.After(d)
	checks := 0
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-lock.Lost():
			return errLost
		case <-stopped:
			return errors.New("WDA stopped by itself")
		case <-end:
			if d > 0 {
				logf("held for %s, %d checks passed", d, checks)
			}
			return nil
		case <-time.After(5 * time.Second):
			checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := check(checkCtx)
			cancel()
			if err != nil {
				return fmt.Errorf("check failed: %w", err)
			}
			checks++
		}
	}
}
