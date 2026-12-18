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
	"net"
	"net/http"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/nicorobinreal/airswipe/daemon/internal/config"
	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/files"
	"github.com/nicorobinreal/airswipe/daemon/internal/network"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

const (
	wdaPath       = "wda/WebDriverAgent.ipa"
	companionPath = "wda/Companion.ipa"
	maxFile       = 200 << 20
	maxFiles      = 1000
	maxManifest   = 1 << 20
)

// synced are the folders that the master decides about.
var synced = []string{"devices", "pairing", "wda", "image"}

var (
	devicePath = regexp.MustCompile(`^(devices|pairing)/[0-9A-Za-z-]{8,64}\.json$`)
	imagePath  = regexp.MustCompile(`^image(/[0-9A-Za-z_][0-9A-Za-z._-]*)+$`) // no part starts with a dot
)

// validPath says which files a master may write here.
func validPath(p string) bool {
	return p == wdaPath || p == companionPath || devicePath.MatchString(p) || imagePath.MatchString(p)
}

func trimFiles(p string) string { return strings.TrimPrefix(p, "/v1/files/") }

// State is state/sync.json.
type State struct {
	Master string    `json:"master"`
	Last   time.Time `json:"last"`
}

// Result says what a sync changed.
type Result struct {
	Master  string   `json:"master"`
	Updated []string `json:"updated"`
	Removed []string `json:"removed"`
	Phones  int      `json:"phones"`
}

// Follower keeps this computer's phones equal to the master's.
type Follower struct {
	cfg config.Config
	reg registry.Registry
	mu  sync.Mutex
}

func NewFollower(cfg config.Config, reg registry.Registry) *Follower {
	return &Follower{cfg: cfg, reg: reg}
}

func (f *Follower) statePath() string { return filepath.Join(f.reg.Dir, "state", "sync.json") }

// State returns the last successful sync.
func (f *Follower) State() (State, error) {
	var s State
	raw, err := os.ReadFile(f.statePath())
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(raw, &s)
}

// Due reports whether this computer follows a master and should sync again.
func (f *Follower) Due() bool {
	s, err := f.State()
	return f.cfg.Master != "" && (err != nil || s.Master != f.cfg.Master || time.Since(s.Last) >= f.cfg.Sync.Interval.Duration)
}

// Pull makes the phones here equal to the master's.
func (f *Follower) Pull(ctx context.Context) (Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cfg.Master == "" {
		return Result{}, fault.New(fault.NotConfigured, "this computer follows no master", "run `airswipe config set master NAME` with the master's Tailscale name or IP")
	}
	// Following deletes phones that the master doesn't have. Never do that to a master.
	if _, err := f.State(); errors.Is(err, fs.ErrNotExist) {
		if own, err := f.reg.List(); err != nil {
			return Result{}, err
		} else if len(own) > 0 {
			return Result{}, fault.New(fault.Usage, "this computer has phones of its own, which following a master would delete", "run `airswipe config unset master`, or remove the phones first")
		}
	}
	status, statusErr := network.ReadStatus(ctx)
	if statusErr != nil {
		return Result{}, fault.Wrap(fault.NotConfigured, statusErr, "can't ask Tailscale about the master", "start Tailscale and sign in")
	}
	// Only a computer in Tailscale: other networks can also have addresses like these.
	ip, err := findMaster(status, f.cfg.Master)
	if err != nil {
		return Result{}, err
	}
	dial, _, err := network.Dialer(f.cfg.Network, status, statusErr)
	if err != nil {
		return Result{}, err
	}
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return dial(ctx, network, addr)
	}}}
	defer client.CloseIdleConnections()
	return f.pull(ctx, client, "http://"+net.JoinHostPort(ip, Port))
}

// findMaster returns the master's IP. name is a Tailscale name or IP.
func findMaster(s network.Status, name string) (string, error) {
	_, parseErr := netip.ParseAddr(name)
	for _, p := range s.Peer {
		dns := strings.TrimSuffix(p.DNSName, ".")
		short, _, _ := strings.Cut(dns, ".")
		if ip := p.IPv4(); ip != "" && (ip == name || (parseErr != nil && (strings.EqualFold(dns, name) || strings.EqualFold(short, name)))) {
			return ip, nil
		}
	}
	return "", fault.New(fault.NotConfigured, fmt.Sprintf("there is no computer %q in Tailscale", name), "run `airswipe config set master NAME` with the master's Tailscale name or IP")
}

func (f *Follower) pull(ctx context.Context, client *http.Client, base string) (Result, error) {
	r := Result{Master: f.cfg.Master, Updated: []string{}, Removed: []string{}}
	body, err := get(ctx, client, base+"/v1/manifest")
	if err != nil {
		return r, err
	}
	var m Manifest
	err = json.NewDecoder(io.LimitReader(body, maxManifest)).Decode(&m)
	body.Close()
	if err != nil || m.Version != 1 || len(m.Files) > maxFiles {
		return r, fault.New(fault.VersionMismatch, "the master's list of files can't be read", "update airswipe on both computers")
	}
	for _, file := range m.Files {
		if !validPath(file.Path) || file.Size < 0 || file.Size > maxFile {
			return r, fault.New(fault.VersionMismatch, "the master offers an unexpected file", "update airswipe on both computers")
		}
	}

	// Download everything before changing anything.
	if err := os.MkdirAll(f.reg.Dir, 0o700); err != nil {
		return r, err
	}
	temp, err := os.MkdirTemp(f.reg.Dir, ".sync-") // mode 0700
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(temp)
	keep := map[string]bool{}
	var changed []string
	for _, file := range m.Files {
		keep[file.Path] = true
		if strings.HasPrefix(file.Path, "devices/") {
			r.Phones++
		}
		if sum, _, err := hash(f.local(file.Path)); err == nil && sum == file.SHA256 {
			continue
		}
		if err := download(ctx, client, base+"/v1/files/"+file.Path, filepath.Join(temp, filepath.FromSlash(file.Path)), file); err != nil {
			return r, err
		}
		changed = append(changed, file.Path)
	}
	for _, p := range changed {
		if err := os.MkdirAll(filepath.Dir(f.local(p)), 0o700); err != nil {
			return r, err
		}
		if err := os.Rename(filepath.Join(temp, filepath.FromSlash(p)), f.local(p)); err != nil {
			return r, err
		}
		r.Updated = append(r.Updated, p)
	}
	for _, dir := range synced {
		err := filepath.WalkDir(filepath.Join(f.reg.Dir, dir), func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			rel, err := filepath.Rel(f.reg.Dir, p)
			if err != nil || keep[filepath.ToSlash(rel)] {
				return err
			}
			r.Removed = append(r.Removed, filepath.ToSlash(rel))
			return os.Remove(p)
		})
		if err != nil {
			return r, err
		}
	}
	raw, err := json.Marshal(State{Master: f.cfg.Master, Last: time.Now().UTC()})
	if err != nil {
		return r, err
	}
	return r, files.Write(f.statePath(), raw)
}

func (f *Follower) local(p string) string { return filepath.Join(f.reg.Dir, filepath.FromSlash(p)) }

func get(ctx context.Context, client *http.Client, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fault.New(fault.Unreachable, "the master doesn't answer", "run `airswipe sync serve` on the master; if it runs, check that the Tailscale access rules allow TCP port "+Port)
	}
	if resp.StatusCode == http.StatusOK {
		return resp.Body, nil
	}
	defer resp.Body.Close()
	said, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
	return nil, fault.New(fault.NotConfigured, "the master refused: "+strings.TrimSpace(string(said)), "")
}

func download(ctx context.Context, client *http.Client, url, to string, want File) error {
	body, err := get(ctx, client, url)
	if err != nil {
		return err
	}
	defer body.Close()
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), io.LimitReader(body, want.Size+1))
	err = errors.Join(err, out.Close())
	if err != nil {
		return fault.New(fault.Lost, "the connection to the master was lost", "run `airswipe sync` again")
	}
	if hex.EncodeToString(h.Sum(nil)) != want.SHA256 {
		return fault.New(fault.Lost, path.Base(want.Path)+" changed or was damaged on the way", "run `airswipe sync` again")
	}
	return nil
}
