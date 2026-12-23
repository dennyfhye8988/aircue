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
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nicorobinreal/airswipe/daemon/internal/apple"
	"github.com/nicorobinreal/airswipe/daemon/internal/config"
	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/files"
	"github.com/nicorobinreal/airswipe/daemon/internal/network"
	"github.com/nicorobinreal/airswipe/daemon/internal/phone"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

const (
	identityPath = "apple/identity.p12"
	profilePath  = "apple/app.mobileprovision"
	signedPath   = "apple/airswipe.ipa"
	maxFile      = 200 << 20
	maxFiles     = 1000
	maxManifest  = 1 << 20
)

// synced are the folders that the master decides about.
// wda had the apps signed with Xcode, by older versions. No master has it now, so it is emptied.
var synced = []string{"devices", "pairing", "wda", "image", "apple"}

// applePaths are what followers need to sign the app and get profiles themselves: the login, the
// "Mac" it belongs to, and the certificate with its key. Only the master can make a certificate.
var applePaths = []string{"apple/account.json", "apple/session.json", "apple/ani_state", identityPath, profilePath, signedPath}

var (
	devicePath = regexp.MustCompile(`^(devices|pairing)/[0-9A-Za-z-]{8,64}\.json$`)
	imagePath  = regexp.MustCompile(`^image(/[0-9A-Za-z_][0-9A-Za-z._-]*)+$`) // no part starts with a dot
)

// ErrOlder means that this computer must be updated before it can sync.
var ErrOlder = errors.New("its airswipe app is older than the master's")

// validPath says which files a master may write here.
func validPath(p string) bool {
	return slices.Contains(applePaths, p) || devicePath.MatchString(p) || imagePath.MatchString(p)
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
	pin func() (int, error) // version of the app here
	mu  sync.Mutex
}

func NewFollower(cfg config.Config, reg registry.Registry) *Follower {
	return &Follower{cfg: cfg, reg: reg, pin: apple.New(reg.Dir, "").Pin}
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

// Pull makes the phones here equal to the master's. With patient, it tries longer to reach the
// master, which may be off.
func (f *Follower) Pull(ctx context.Context, patient bool) (Result, error) {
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
	limit := 5 * time.Second
	if patient {
		dial, limit = network.Retry(dial), 15*time.Second
	}
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, proto, addr string) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		return dial(ctx, proto, addr)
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

	pin := 0
	if m.AppPin > 0 {
		if pin, err = f.pin(); err != nil {
			return r, err
		}
		if pin < m.AppPin {
			return r, fault.Wrap(fault.VersionMismatch, ErrOlder, fmt.Sprintf("this computer needs an update (it has version %d, the master %d)", pin, m.AppPin), "run `airswipe update`, then `airswipe sync`")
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
		if file.Path == signedPath && signedHere(f.local(signedPath), pin) {
			continue // the master signed the same app again
		}
		if err := download(ctx, client, base+"/v1/files/"+file.Path, filepath.Join(temp, filepath.FromSlash(file.Path)), file); err != nil {
			return r, err
		}
		changed = append(changed, file.Path)
	}
	// This computer can renew the profile too, so the master's may be the older one.
	if keep[identityPath] {
		here := func(p string) string { // as it will be after this sync
			if slices.Contains(changed, p) {
				return filepath.Join(temp, filepath.FromSlash(p))
			}
			return f.local(p)
		}
		ours, _ := os.ReadFile(f.local(profilePath))
		theirs, _ := os.ReadFile(filepath.Join(temp, filepath.FromSlash(profilePath)))
		p12, _ := os.ReadFile(here(identityPath))
		drop := map[string]bool{
			profilePath: !apple.TakeProfile(ours, theirs, p12, time.Now()),
			signedPath:  !signedHere(here(signedPath), pin),
		}
		changed = slices.DeleteFunc(changed, func(p string) bool { return drop[p] })
		keep[profilePath], keep[signedPath] = true, true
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

// signedHere reports whether the file is this version of the app and still works.
func signedHere(file string, pin int) bool {
	app, err := phone.ReadSignedApp(file)
	return err == nil && app.Pin == pin && time.Now().Before(app.Expires)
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
