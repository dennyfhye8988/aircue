// Package share copies phones from the master to its followers over Tailscale.
package share

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/nicorobinreal/airswipe/daemon/internal/apple"
	"github.com/nicorobinreal/airswipe/daemon/internal/config"
	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/network"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

// Port is where the master serves.
const Port = "7300"

// File is one entry of the manifest.
type File struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Manifest is the full list. Followers delete what isn't in it.
type Manifest struct {
	Version int    `json:"version"`
	AppPin  int    `json:"app_pin,omitempty"` // the version of the airswipe app that the master signs
	Files   []File `json:"files"`
}

// sources returns the shared files: manifest path to local path. Nothing else is served.
func sources(reg registry.Registry, imageDir string) (map[string]string, error) {
	devices, err := reg.List()
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, d := range devices {
		if !d.Remote() {
			continue // other computers can do nothing with it
		}
		out["devices/"+d.UDID+".json"] = filepath.Join(reg.Dir, "devices", d.UDID+".json")
		out["pairing/"+d.UDID+".json"] = reg.PairingPath(d)
	}
	out[wdaPath] = filepath.Join(reg.Dir, filepath.FromSlash(wdaPath))
	out[companionPath] = reg.CompanionPath()
	if apple.BundleID(reg.Dir) != "" {
		for _, p := range applePaths {
			out[p] = filepath.Join(reg.Dir, filepath.FromSlash(p))
		}
	}
	for p, local := range out {
		if _, err := os.Stat(local); errors.Is(err, fs.ErrNotExist) {
			delete(out, p)
		}
	}
	err = filepath.WalkDir(imageDir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // followers can download it themselves
			}
			return err
		}
		rel, err := filepath.Rel(imageDir, p)
		if name := "image/" + filepath.ToSlash(rel); err == nil && e.Type().IsRegular() && validPath(name) {
			out[name] = p
		}
		return err
	})
	return out, err
}

func manifest(files map[string]string, pin int) (Manifest, error) {
	m := Manifest{Version: 1, AppPin: pin, Files: []File{}}
	for name, local := range files {
		sum, size, err := hash(local)
		if err != nil {
			return m, err
		}
		m.Files = append(m.Files, File{name, size, sum})
	}
	slices.SortFunc(m.Files, func(a, b File) int { // order for people reading it
		if a.Path < b.Path {
			return -1
		}
		return 1
	})
	return m, nil
}

func hash(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// allowed reports whether the caller may have the pairing keys: a computer of the same
// Tailscale user, or one with an allowed tag. A tagged computer belongs to no user.
func allowed(c network.Caller, self network.Peer, tags []string) bool {
	if len(c.Node.Tags) > 0 {
		return slices.ContainsFunc(c.Node.Tags, func(t string) bool { return slices.Contains(tags, t) })
	}
	return len(self.Tags) == 0 && self.UserID != 0 && c.UserProfile.ID == self.UserID
}

type handler struct {
	files  func() (map[string]string, error)
	pin    func() (int, error)
	whois  func(ctx context.Context, remote string) (network.Caller, error)
	self   network.Peer
	tags   []string
	listen string
	log    *slog.Logger
}

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	refuse := func(reason string) {
		h.log.Warn("refused", "from", r.RemoteAddr, "reason", reason)
		http.Error(w, reason, http.StatusForbidden)
	}
	// A website could point its own name at this address and read the answer in the browser of
	// an allowed computer. It can't fake the address itself.
	if r.Host != h.listen || r.Header.Get("Origin") != "" {
		refuse("use the address " + h.listen)
		return
	}
	// Connections from this computer may come from another local user, or from a VM without
	// its own Tailscale. They would look like the owner.
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err != nil || slices.Contains(h.self.TailscaleIPs, host) {
		refuse("this computer can't sync with itself; a VM needs its own Tailscale")
		return
	}
	caller, err := h.whois(r.Context(), r.RemoteAddr)
	if err != nil || !allowed(caller, h.self, h.tags) {
		refuse("this computer may not sync: it must belong to the same Tailscale user, or have a tag in sync.allow_tags")
		return
	}
	files, err := h.files()
	if err != nil {
		h.log.Error("list files", "error", err)
		http.Error(w, "the master can't read its files", http.StatusInternalServerError)
		return
	}
	if r.URL.Path == "/v1/manifest" {
		pin := 0
		if _, ok := files[identityPath]; ok {
			if pin, err = h.pin(); err != nil {
				h.log.Error("app version", "error", err)
				http.Error(w, "airswipe isn't installed completely on the master", http.StatusInternalServerError)
				return
			}
		}
		m, err := manifest(files, pin)
		if err != nil {
			h.log.Error("manifest", "error", err)
			http.Error(w, "the master can't read its files", http.StatusInternalServerError)
			return
		}
		h.log.Info("sync", "computer", caller.Node.ComputedName, "from", r.RemoteAddr)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(m)
		return
	}
	local, ok := files[trimFiles(r.URL.Path)]
	if !ok {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(local)
	if err != nil {
		http.Error(w, "can't read the file", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = io.Copy(w, f)
}

// Serve shares the phones of this computer until ctx ends. ready gets the address.
func Serve(ctx context.Context, cfg config.Config, reg registry.Registry, log *slog.Logger, ready func(addr string, phones int)) error {
	if cfg.Master != "" {
		return fault.New(fault.Usage, "this computer follows "+cfg.Master+"; only the master shares", "run `airswipe config unset master` if this is the master")
	}
	status, err := network.ReadStatus(ctx)
	if err != nil {
		return fault.Wrap(fault.NotConfigured, err, "can't ask Tailscale for this computer's address", "start Tailscale and sign in")
	}
	ip := status.Self.IPv4()
	if !status.TUN || ip == "" {
		return fault.New(fault.NotConfigured, "the master needs Tailscale with a network interface, to tell who is calling", "run Tailscale without userspace networking")
	}
	devices, err := reg.List()
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(ip, Port)
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return fault.Wrap(fault.Internal, err, "can't share", "check whether `airswipe sync serve` already runs")
	}
	srv := &http.Server{
		Handler: handler{
			files:  func() (map[string]string, error) { return sources(reg, reg.ImageDir(cfg.ImageDir)) },
			pin:    apple.Beside(reg.Dir, "").Pin,
			whois:  network.WhoIs,
			self:   status.Self,
			tags:   cfg.Sync.AllowTags,
			listen: addr,
			log:    log,
		},
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Minute,
	}
	defer context.AfterFunc(ctx, func() { _ = srv.Close() })()
	ready(addr, len(devices))
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("sharing stopped: %w", err)
	}
	return nil
}
