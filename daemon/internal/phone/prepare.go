package phone

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/appservice"
	"github.com/danielpaulus/go-ios/ios/imagemounter"
	"github.com/danielpaulus/go-ios/ios/installationproxy"
	"github.com/danielpaulus/go-ios/ios/zipconduit"
	"howett.net/plist"
)

// within runs f, which can't be cancelled, and stops waiting when ctx ends. The caller must
// then close the session, which also ends f.
func within[T any](ctx context.Context, f func() (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	c := make(chan result, 1)
	go func() {
		v, err := f()
		c <- result{v, err}
	}()
	select {
	case r := <-c:
		return r.v, r.err
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}

// Locked reports whether the phone is locked with its passcode.
func (s *Session) Locked(ctx context.Context) (bool, error) {
	return within(ctx, func() (bool, error) {
		values, err := ios.GetValuesPlist(s.Device)
		if err != nil {
			return false, err
		}
		locked, _ := values["PasswordProtected"].(bool)
		return locked, nil
	})
}

// DeveloperMode reports whether Developer Mode is on.
func (s *Session) DeveloperMode(ctx context.Context) (bool, error) {
	return within(ctx, func() (bool, error) { return imagemounter.IsDevModeEnabled(s.Device) })
}

// MountDiskImage installs the developer disk image from dir as a cryptex. It stays on the phone
// after a restart. This computer needs internet access: it asks Apple to sign the image for
// this phone.
func (s *Session) MountDiskImage(ctx context.Context, dir string) error {
	if _, err := os.Stat(filepath.Join(dir, "BuildManifest.plist")); err != nil {
		return fmt.Errorf("no developer disk image in %s", dir)
	}
	_, err := within(ctx, func() (struct{}, error) { return struct{}{}, s.installImage(dir) })
	if err != nil {
		return err
	}
	// New services appeared. A plain handshake: only the first one may announce this host.
	for {
		services, err := within(ctx, s.services)
		if err != nil {
			return err
		}
		s.Device.Rsd = services
		if s.DiskImageMounted() {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("the image was mounted but its services did not appear")
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// installImage doesn't try the older, personalized image: it is gone after every restart.
func (s *Session) installImage(dir string) error {
	v, err := ios.GetProductVersion(s.Device)
	if err != nil {
		return err
	}
	if !cryptexImage(v.Major(), v.Minor()) {
		return fmt.Errorf("iOS %s is too old; update the iPhone to iOS 26.4 or later", v)
	}
	m, err := imagemounter.NewCryptexDeveloperDiskImageMounter(s.Device)
	if err != nil {
		return err
	}
	// Its services are missing, so one that is listed doesn't work.
	if old, err := m.ListImages(); err == nil && len(old) > 0 {
		if err := m.UnmountImage(); err != nil {
			return err
		}
	}
	return m.MountImage(dir)
}

// cryptexImage reports whether this iOS lets the disk image be installed as a cryptex. Trying
// it on an older one can crash the phone's cryptexd.
func cryptexImage(major, minor int64) bool { return major > 26 || major == 26 && minor >= 4 }

func (s *Session) services() (ios.RsdHandshakeResponse, error) {
	conn, err := s.Device.Dial(s.tunnel.RsdPort)
	if err != nil {
		return ios.RsdHandshakeResponse{}, err
	}
	rsd, err := ios.NewRsdServiceFromConn(conn)
	if err != nil {
		_ = conn.Close()
		return ios.RsdHandshakeResponse{}, err
	}
	defer rsd.Close()
	return rsd.Handshake()
}

func (s *Session) userApps(ctx context.Context) ([]installationproxy.AppInfo, error) {
	return within(ctx, func() ([]installationproxy.AppInfo, error) {
		c, err := installationproxy.New(s.Device)
		if err != nil {
			return nil, err
		}
		defer c.Close()
		return c.BrowseUserApps()
	})
}

// InstalledBuild returns the build number of an installed app, or "" if it isn't installed.
func (s *Session) InstalledBuild(ctx context.Context, bundleID string) (string, error) {
	apps, err := s.userApps(ctx)
	if err != nil {
		return "", err
	}
	for _, a := range apps {
		if a.CFBundleIdentifier() == bundleID {
			return fmt.Sprint(a[installationproxy.CFBundleVersion]), nil
		}
	}
	return "", nil
}

// Install installs a signed .ipa or .app.
func (s *Session) Install(ctx context.Context, file string) error {
	_, err := within(ctx, func() (struct{}, error) {
		c, err := zipconduit.New(s.Device)
		if err != nil {
			return struct{}{}, err
		}
		defer c.Close()
		return struct{}{}, c.SendFile(file)
	})
	return err
}

// SignedApp describes a signed .ipa or .app on this computer.
type SignedApp struct {
	BundleID string
	Build    string
	Expires  time.Time
	UDIDs    []string
	Pin      int    // the version of the airswipe app; 0 in builds from Xcode
	Profile  string // its UUID
}

// Profile is a provisioning profile: which certificates may sign which app for which phones.
type Profile struct {
	UUID                  string
	ExpirationDate        time.Time
	ProvisionedDevices    []string
	DeveloperCertificates [][]byte
	Entitlements          struct {
		AppID string `plist:"application-identifier"` // TEAM.bundle.id
	}
}

// ReadProfile reads a profile. It is a plist inside a signature, which only the phone checks.
func ReadProfile(raw []byte) (Profile, error) {
	var p Profile
	start, end := bytes.Index(raw, []byte("<?xml")), bytes.Index(raw, []byte("</plist>"))
	if start < 0 || end < start {
		return p, errors.New("the provisioning profile is unreadable")
	}
	_, err := plist.Unmarshal(raw[start:end+len("</plist>")], &p)
	return p, err
}

// AppPin returns the version of an airswipe app that needn't be signed yet.
func AppPin(file string) (int, error) {
	raw, err := readFromApp(file, "Info.plist")
	if err != nil {
		return 0, err
	}
	var info struct {
		Pin string `plist:"AirswipePin"`
	}
	if _, err := plist.Unmarshal(raw, &info); err != nil {
		return 0, err
	}
	pin, err := strconv.Atoi(info.Pin)
	if err != nil {
		return 0, errors.New("the app has no AirswipePin")
	}
	return pin, nil
}

// ReadSignedApp reads the bundle ID, build number and provisioning profile of a signed app.
func ReadSignedApp(file string) (SignedApp, error) {
	var app SignedApp
	raw, err := readFromApp(file, "Info.plist")
	if err != nil {
		return app, err
	}
	var infoPlist struct {
		ID    string `plist:"CFBundleIdentifier"`
		Build string `plist:"CFBundleVersion"`
		Pin   string `plist:"AirswipePin"`
	}
	if _, err := plist.Unmarshal(raw, &infoPlist); err != nil {
		return app, err
	}
	if raw, err = readFromApp(file, "embedded.mobileprovision"); err != nil {
		return app, err
	}
	profile, err := ReadProfile(raw)
	if err != nil {
		return app, err
	}
	pin, _ := strconv.Atoi(infoPlist.Pin)
	return SignedApp{infoPlist.ID, infoPlist.Build, profile.ExpirationDate, profile.ProvisionedDevices, pin, profile.UUID}, nil
}

// readFromApp reads a file at the top of an .ipa or .app.
func readFromApp(file, name string) ([]byte, error) {
	if !strings.HasSuffix(file, ".ipa") {
		return os.ReadFile(filepath.Join(file, name))
	}
	z, err := zip.OpenReader(file)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	for _, f := range z.File {
		if ok, _ := path.Match("Payload/*.app/"+name, f.Name); ok {
			r, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer r.Close()
			return io.ReadAll(io.LimitReader(r, 4<<20))
		}
	}
	return nil, fmt.Errorf("%s: %w", name, os.ErrNotExist)
}

// AirswipePins returns the version of every airswipe app on the phone, by bundle ID: other Apple
// accounts give it other IDs. Builds from Xcode have no version and are left out.
func (s *Session) AirswipePins(ctx context.Context) (map[string]int, error) {
	apps, err := s.userApps(ctx)
	if err != nil {
		return nil, err
	}
	pins := map[string]int{}
	for _, a := range apps {
		if v, ok := a["AirswipePin"].(string); ok {
			if pin, err := strconv.Atoi(v); err == nil {
				pins[a.CFBundleIdentifier()] = pin
			}
		}
	}
	return pins, nil
}

// Profiles returns the provisioning profiles on the phone. An app runs if any of them fits.
func (s *Session) Profiles(ctx context.Context) ([]Profile, error) {
	answer, err := s.askProfiles(ctx, map[string]any{"MessageType": "CopyAll", "ProfileType": "Provisioning"})
	if err != nil {
		return nil, err
	}
	list, _ := answer["Payload"].([]any)
	var out []Profile
	for _, x := range list {
		if raw, ok := x.([]byte); ok {
			if p, err := ReadProfile(raw); err == nil {
				out = append(out, p)
			}
		}
	}
	return out, nil
}

// InstallProfile adds a provisioning profile, which renews an app without installing it again.
func (s *Session) InstallProfile(ctx context.Context, raw []byte) error {
	_, err := s.askProfiles(ctx, map[string]any{"MessageType": "Install", "ProfileType": "Provisioning", "Profile": raw})
	return err
}

func (s *Session) askProfiles(ctx context.Context, request map[string]any) (map[string]any, error) {
	return within(ctx, func() (map[string]any, error) {
		c, err := ios.ConnectToService(s.Device, "com.apple.misagent")
		if err != nil {
			return nil, err
		}
		defer c.Close()
		codec := ios.NewPlistCodec()
		raw, err := codec.Encode(request)
		if err != nil {
			return nil, err
		}
		if err := c.Send(raw); err != nil {
			return nil, err
		}
		if raw, err = codec.Decode(c.Reader()); err != nil {
			return nil, err
		}
		answer, err := ios.ParsePlist(raw)
		if err != nil {
			return nil, err
		}
		if status, ok := answer["Status"].(uint64); !ok || status != 0 {
			return nil, fmt.Errorf("the phone refused the profile request: status %v", answer["Status"])
		}
		return answer, nil
	})
}

// EndOverlay ends iOS's "Automation Running" app, which iOS starts again at once. It keeps a
// touch listener for every earlier test, and many of those make the phone slow.
func (s *Session) EndOverlay(ctx context.Context) error {
	_, err := within(ctx, func() (struct{}, error) {
		c, err := appservice.New(s.Device)
		if err != nil {
			return struct{}{}, err
		}
		defer c.Close()
		all, err := c.ListProcesses()
		if err != nil {
			return struct{}{}, err
		}
		for _, p := range all {
			if strings.HasSuffix(p.Path, "/AutomationModeUI") {
				return struct{}{}, c.KillProcess(p.Pid)
			}
		}
		return struct{}{}, errors.New("it isn't running")
	})
	return err
}
