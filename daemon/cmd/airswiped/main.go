// Command airswiped is the background service. It keeps phones connected between commands, releases
// them when nobody uses them, and exits when idle.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"reflect"
	"syscall"
	"time"

	"github.com/danielpaulus/go-ios/ios/golog"

	"github.com/nicorobinreal/airswipe/daemon/internal/apple"
	"github.com/nicorobinreal/airswipe/daemon/internal/config"
	"github.com/nicorobinreal/airswipe/daemon/internal/device"
	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/files"
	"github.com/nicorobinreal/airswipe/daemon/internal/parts"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
	"github.com/nicorobinreal/airswipe/daemon/internal/server"
	"github.com/nicorobinreal/airswipe/daemon/internal/share"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		text := err.Error()
		var f *fault.Error
		if errors.As(err, &f) { // with its code, for the CLI
			raw, _ := json.Marshal(f)
			text = string(raw)
		}
		fmt.Fprintln(os.Stderr, "airswiped:", text)
		if errors.Is(err, server.ErrRunning) {
			os.Exit(3)
		}
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	paths, err := config.DefaultPaths()
	if err != nil {
		return err
	}
	cfg, err := config.Load(paths.Config)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil)) // the CLI sends this to a file
	slog.SetDefault(log)
	// go-ios logs whole messages at lower levels, and those can hold what is on screen.
	golog.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))

	reg := registry.Registry{Dir: paths.Data}
	if err := reg.Upgrade(); err != nil {
		return err
	}
	if len(os.Args) == 2 && os.Args[1] == "helper" { // airswipe login runs it itself
		path, err := parts.Helper()
		if err == nil {
			fmt.Println(path)
		}
		return err
	}
	if len(os.Args) == 4 && os.Args[1] == "key" { // airswipe login --key; the password is on stdin
		return readKey(os.Args[2], os.Args[3])
	}
	if len(os.Args) == 2 && os.Args[1] == "share" { // airswipe sync serve
		if err := share.Serve(ctx, cfg, reg, log, func(addr string, phones int) {
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"address": addr, "phones": phones})
		}); err != nil {
			return fault.From(err)
		}
		return nil
	}

	l, closeSocket, err := server.Listen(server.SocketPath())
	if err != nil {
		return err
	}
	defer closeSocket()

	signer := apple.New(paths.Data, cfg.Signing.AnisetteURL)
	devices := device.NewManager(reg, cfg, device.NewConnector(cfg, reg, version, signer), log)
	s := server.New(devices, signer, reg, cfg, log, version, func() bool {
		now, err := config.Load(paths.Config)
		return err != nil || !reflect.DeepEqual(now, cfg)
	})
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn)}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(l) }()
	log.Info("started", "version", version, "pid", os.Getpid())

	idle := make(chan struct{})
	go func() { s.WaitIdle(ctx, cfg.Timeouts.DaemonGrace.Duration); close(idle) }()
	select {
	case err := <-failed:
		return err
	case <-idle: // also when a signal ends ctx
	case <-s.ShutdownRequested():
	}
	log.Info("stopping")
	_ = l.Close() // from here a client starts a new daemon once this one is gone
	closeCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	devices.Close(closeCtx)
	if err := srv.Shutdown(closeCtx); !errors.Is(err, net.ErrClosed) { // closed above
		return err
	}
	return nil
}

// readKey saves the private key in a file, for airswipe-apple.
func readKey(from, to string) error {
	raw, err := os.ReadFile(from)
	if err != nil {
		return fault.Wrap(fault.Usage, err, "can't read the key", "check the path")
	}
	password, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	key, err := apple.ReadKey(raw, string(password))
	if errors.Is(err, apple.ErrPassword) {
		return fault.New(fault.NeedsHuman, err.Error(), "")
	}
	if err != nil {
		return err
	}
	return files.Write(to, key)
}
