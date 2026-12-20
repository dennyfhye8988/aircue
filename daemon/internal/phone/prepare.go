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
	"strings"
	"time"

	"github.com/danielpaulus/go-ios/ios"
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

// InstalledBuild returns the build number of an installed app, or "" if it isn't installed.
func (s *Session) InstalledBuild(ctx context.Context, bundleID string) (string, error) {
	apps, err := within(ctx, func() ([]installationproxy.AppInfo, error) {
		c, err := installationproxy.New(s.Device)
		if err != nil {
			return nil, err
		}
		defer c.Close()
		return c.BrowseUserApps()
	})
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
}

// ReadSignedApp reads the bundle ID, build number and provisioning profile of a signed app.
func ReadSignedApp(file string) (SignedApp, error) {
	read := func(name string) ([]byte, error) { return os.ReadFile(filepath.Join(file, name)) }
	if strings.HasSuffix(file, ".ipa") {
		z, err := zip.OpenReader(file)
		if err != nil {
			return SignedApp{}, err
		}
		defer z.Close()
		read = func(name string) ([]byte, error) {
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
	}
	var app SignedApp
	raw, err := read("Info.plist")
	if err != nil {
		return app, err
	}
	var infoPlist struct {
		ID    string `plist:"CFBundleIdentifier"`
		Build string `plist:"CFBundleVersion"`
	}
	if _, err := plist.Unmarshal(raw, &infoPlist); err != nil {
		return app, err
	}
	if raw, err = read("embedded.mobileprovision"); err != nil {
		return app, err
	}
	// The profile is a plist inside a signature. The phone checks the signature.
	start, end := bytes.Index(raw, []byte("<?xml")), bytes.Index(raw, []byte("</plist>"))
	if start < 0 || end < start {
		return app, errors.New("the provisioning profile is unreadable")
	}
	var profile struct {
		ExpirationDate     time.Time
		ProvisionedDevices []string
	}
	if _, err := plist.Unmarshal(raw[start:end+len("</plist>")], &profile); err != nil {
		return app, err
	}
	return SignedApp{infoPlist.ID, infoPlist.Build, profile.ExpirationDate, profile.ProvisionedDevices}, nil
}
