// Package server offers the daemon's HTTP API on a Unix socket.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/nicorobinreal/aircue/daemon/internal/apple"
	"github.com/nicorobinreal/aircue/daemon/internal/config"
	"github.com/nicorobinreal/aircue/daemon/internal/device"
	"github.com/nicorobinreal/aircue/daemon/internal/fault"
	"github.com/nicorobinreal/aircue/daemon/internal/registry"
	"github.com/nicorobinreal/aircue/daemon/internal/share"
)

// ErrRunning means another daemon already serves this user.
var ErrRunning = errors.New("another daemon is already running")

// SocketPath is the user's socket. AIRCUE_SOCKET overrides it. It has the old name of aircue, so that a new version finds
// the service of an old one, and replaces it.
func SocketPath() string {
	if p := os.Getenv("AIRCUE_SOCKET"); p != "" {
		return p
	}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		if p := filepath.Join(dir, "airswipe", "d.sock"); len(p) < 100 {
			return p
		}
	}
	return "/tmp/airswipe-" + strconv.Itoa(os.Getuid()) + "/d.sock"
}

// Listen opens the socket. Anyone who can open it controls the phones, so its folder must
// belong to this user alone. The returned function removes the socket.
func Listen(path string) (net.Listener, func(), error) {
	if len(path) > 103 {
		return nil, nil, fmt.Errorf("the socket path is too long: %s", path)
	}
	dir := filepath.Dir(path)
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, nil, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || !ok || int(st.Uid) != os.Getuid() || info.Mode().Perm() != 0o700 {
		return nil, nil, fmt.Errorf("%s must be a folder that only you can open (mode 0700)", dir)
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lock.Close()
		return nil, nil, ErrRunning
	}
	_ = os.Remove(path) // left over from a crash; the lock shows that nobody uses it
	l, err := net.Listen("unix", path)
	if err != nil {
		_ = lock.Close()
		return nil, nil, err
	}
	return l, func() {
		_ = l.Close()
		_ = os.Remove(path)
		_ = lock.Close()
	}, nil
}

type Server struct {
	devices *device.Manager
	signer  *apple.Signer
	reg     registry.Registry
	cfg     config.Config
	master  *share.Runner
	log     *slog.Logger
	version string
	stale   func() bool // the settings changed since the start
	started time.Time
	open    atomic.Int64 // requests in progress
	last    atomic.Int64 // time of the latest request
	stop    chan struct{}
	once    sync.Once
}

func New(devices *device.Manager, signer *apple.Signer, reg registry.Registry, cfg config.Config, log *slog.Logger, version string, stale func() bool) *Server {
	s := &Server{devices: devices, signer: signer, reg: reg, cfg: cfg, master: share.NewRunner(cfg, reg), log: log, version: version, stale: stale, started: time.Now(), stop: make(chan struct{})}
	s.last.Store(time.Now().UnixNano())
	return s
}

// ShutdownRequested is closed when a client asked the daemon to stop.
func (s *Server) ShutdownRequested() <-chan struct{} { return s.stop }

// WaitIdle returns when nothing has used the daemon for the given time.
func (s *Server) WaitIdle(ctx context.Context, grace time.Duration) {
	tick := time.NewTicker(min(time.Second, grace/4))
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if s.open.Load() > 0 || s.devices.Busy() {
				s.last.Store(time.Now().UnixNano())
			} else if time.Since(time.Unix(0, s.last.Load())) >= grace {
				return
			}
		}
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"version": s.version, "pid": os.Getpid(), "uptime_s": int(time.Since(s.started).Seconds()), "busy": s.devices.Busy(), "stale": s.stale()})
	})
	mux.HandleFunc("GET /v1/devices", func(w http.ResponseWriter, _ *http.Request) {
		list, err := s.devices.List()
		if err != nil {
			device.WriteError(w, err)
			return
		}
		writeJSON(w, list)
	})
	mux.HandleFunc("GET /v1/devices/{d}", s.withDevice(func(w http.ResponseWriter, _ *http.Request, d *device.Device) {
		writeJSON(w, d.Info())
	}))
	mux.HandleFunc("POST /v1/devices/{d}/up", s.withDevice(s.up))
	mux.HandleFunc("POST /v1/devices/{d}/down", s.withDevice(func(w http.ResponseWriter, r *http.Request, d *device.Device) {
		if err := d.Down(r.Context()); err != nil {
			device.WriteError(w, err)
			return
		}
		writeJSON(w, d.Info())
	}))
	mux.HandleFunc("POST /v1/devices/{d}/install", s.withDevice(func(w http.ResponseWriter, r *http.Request, d *device.Device) {
		stream(w, func(emit func(device.Event)) (string, error) {
			d, err := s.syncFirst(r.Context(), d, true, emit)
			if err != nil {
				return "", err
			}
			return "", d.Install(r.Context(), s.signer, device.CableFirst(s.cfg, s.reg, s.version, s.signer), r.URL.Query().Get("new_profile") == "true", emit)
		})
	}))
	mux.HandleFunc("POST /v1/devices/{d}/open", s.withDevice(func(w http.ResponseWriter, r *http.Request, d *device.Device) {
		answer(w, func() (any, error) {
			return struct{}{}, d.Open(r.Context(), device.CableFirst(s.cfg, s.reg, s.version, s.signer))
		})
	}))
	mux.HandleFunc("POST /v1/devices/{d}/fix-lag", s.withDevice(func(w http.ResponseWriter, r *http.Request, d *device.Device) {
		answer(w, func() (any, error) {
			cleared, err := d.FixLag(r.Context(), device.CableFirst(s.cfg, s.reg, s.version, s.signer))
			return map[string]bool{"cleared": cleared}, err
		})
	}))
	mux.HandleFunc("GET /v1/devices/{d}/doctor", s.withDevice(func(w http.ResponseWriter, r *http.Request, d *device.Device) {
		writeJSON(w, append(s.syncCheck(), d.Doctor(r.Context())...))
	}))
	mux.HandleFunc("POST /v1/devices/{d}/forward", s.withDevice(s.forward))
	s.setupRoutes(mux)
	mux.HandleFunc("POST /v1/sync", func(w http.ResponseWriter, r *http.Request) {
		answer(w, func() (any, error) {
			if s.devices.Busy() {
				return nil, fault.New(fault.Busy, "a phone is in use", "run `aircue wda down` first")
			}
			return s.master.Pull(r.Context(), true)
		})
	})
	// For a CLI of another version, or new settings. Never interrupts a phone in use.
	mux.HandleFunc("POST /v1/shutdown", func(w http.ResponseWriter, _ *http.Request) {
		if s.devices.Busy() {
			device.WriteError(w, fault.New(fault.Busy, "a phone is in use", "run `aircue wda down` first"))
			return
		}
		s.once.Do(func() { close(s.stop) })
		writeJSON(w, map[string]bool{"stopping": true})
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.open.Add(1)
		defer func() {
			s.last.Store(time.Now().UnixNano())
			s.open.Add(-1)
		}()
		// Not through the mux: it would redirect unusual paths instead of passing them on.
		if rest, ok := strings.CutPrefix(r.URL.Path, "/d/"); ok {
			s.proxy(w, r, rest)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) proxy(w http.ResponseWriter, r *http.Request, rest string) {
	name, path, _ := strings.Cut(rest, "/")
	d, err := s.devices.Get(name)
	if err != nil {
		device.WriteError(w, err)
		return
	}
	r.URL.Path, r.URL.RawPath = "/"+path, ""
	d.ServeHTTP(w, r)
}

func (s *Server) withDevice(f func(http.ResponseWriter, *http.Request, *device.Device)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d, err := s.devices.Get(r.PathValue("d"))
		if err != nil {
			device.WriteError(w, err)
			return
		}
		f(w, r, d)
	}
}

func (s *Server) up(w http.ResponseWriter, r *http.Request, d *device.Device) {
	stream(w, func(emit func(device.Event)) (string, error) {
		q := r.URL.Query()
		d, err := s.syncFirst(r.Context(), d, false, emit)
		if err != nil {
			return "", err
		}
		return "/d/" + d.Info().UDID, d.Up(r.Context(), device.UpOptions{Wait: q.Get("wait") == "true", Return: q.Get("return") == "true"}, emit)
	})
}

// stream sends progress, one JSON object per line. The last one has status done or fail.
func stream(w http.ResponseWriter, f func(emit func(device.Event)) (string, error)) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	out := make(chan device.Event, 64)
	done := make(chan struct{})
	go func() { // events can come from several goroutines
		defer close(done)
		enc := json.NewEncoder(w)
		for e := range out {
			_ = enc.Encode(e)
			_ = http.NewResponseController(w).Flush()
		}
	}()
	detail, err := f(func(e device.Event) { out <- e })
	if err != nil {
		out <- device.Event{Status: "fail", Error: fault.From(err)}
	} else {
		out <- device.Event{Status: "done", Detail: detail}
	}
	close(out)
	<-done
}

// syncFirst gets changes from the master, such as a new key, if the last sync is a while ago. If
// the master is off, the copy here still works. It returns the phone as it is afterwards. With
// now, it doesn't matter how long ago the last sync was.
func (s *Server) syncFirst(ctx context.Context, d *device.Device, now bool, emit func(device.Event)) (*device.Device, error) {
	if s.cfg.Master == "" || s.devices.Busy() || !now && !s.master.Due() {
		return d, nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if _, err := s.master.Pull(ctx, false); err != nil {
		if errors.Is(err, share.ErrOlder) {
			return nil, err
		}
		emit(device.Event{Status: "info", Detail: "couldn't sync, so using the copy here: " + fault.From(err).Message})
		return d, nil
	}
	return s.devices.Get(d.Info().UDID)
}

// syncCheck is the doctor's line about the master, on a runner.
func (s *Server) syncCheck() []device.Check {
	if s.cfg.Master == "" {
		return nil
	}
	c := device.Check{Name: "sync", Status: "ok"}
	state, err := s.master.State()
	if err != nil || state.Master != s.cfg.Master {
		c.Status, c.Detail, c.Fix = "warn", "never synced with "+s.cfg.Master, "run `aircue sync`"
	} else {
		c.Detail = "last synced with " + state.Master + " on " + state.Last.Local().Format("2006-01-02 15:04")
	}
	return []device.Check{c}
}

// forward opens a port on localhost for WebDriver libraries that can't use a Unix socket. The
// first line has its URL. With detach=true the port stays open until control of the phone ends;
// otherwise also until the client disconnects.
func (s *Server) forward(w http.ResponseWriter, r *http.Request, d *device.Device) {
	q := r.URL.Query()
	f, err := d.Forward(q.Get("listen"))
	if err != nil {
		device.WriteError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	enc := json.NewEncoder(w)
	_ = enc.Encode(device.Event{Status: "done", Detail: f.URL})
	_ = http.NewResponseController(w).Flush()
	if q.Get("detach") == "true" {
		return
	}
	select {
	case <-r.Context().Done():
		f.Close()
	case <-f.Ended():
		e := d.State().LastError
		if e == nil {
			e = fault.New(fault.NotUp, "the phone was released", "run `aircue wda up`")
		}
		_ = enc.Encode(device.Event{Status: "fail", Error: e})
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
