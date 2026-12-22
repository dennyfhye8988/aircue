// Package apple signs the airswipe app for a phone, with an Apple account that `airswipe login`
// saved here. Free accounts work too; their profiles last 7 days.
package apple

import (
	"bufio"
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/danielpaulus/go-ios/ios/signing"
	"software.sslmate.com/src/go-pkcs12"

	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/phone"
)

const (
	appID = "com.airswipe.app.xctrunner" // Apple needs it to be unique, so the team is added
	// The file's mode protects the key. A .p12 just needs some password.
	p12Password = "airswipe"
	// A new profile this long before the old one ends, so the app doesn't stop in the middle of something.
	renewBefore = 48 * time.Hour
	loginFix    = "run `airswipe login`"
)

// Signer signs the app. Its folder also has the login and the signing key.
type Signer struct {
	Dir         string // apple/ in the data folder
	App         string // the app as it is distributed: airswipe.ipa
	Helper      string // the airswipe-apple program
	AnisetteURL string // "" for the usual server
	mu          sync.Mutex
}

// Beside returns a Signer that uses the files next to this program, or those in AIRSWIPE_APP and
// AIRSWIPE_APPLE.
func Beside(data, anisetteURL string) *Signer {
	find := func(env, name string) string {
		if v := os.Getenv(env); v != "" {
			return v
		}
		exe, err := os.Executable()
		if err == nil {
			exe, err = filepath.EvalSymlinks(exe)
		}
		if err != nil {
			return name
		}
		return filepath.Join(filepath.Dir(exe), name)
	}
	return &Signer{Dir: filepath.Join(data, "apple"), App: find("AIRSWIPE_APP", "airswipe.ipa"), Helper: find("AIRSWIPE_APPLE", "airswipe-apple"), AnisetteURL: anisetteURL}
}

func (s *Signer) path(name string) string { return filepath.Join(s.Dir, name) }

// Signed is the app, signed for a phone.
type Signed struct {
	phone.SignedApp
	File       string
	NewProfile string // why there is a new profile, or ""
	Reused     bool   // the file was signed before
	Warning    string
}

// Pin returns the version of the app that this airswipe installs.
func (s *Signer) Pin() (int, error) {
	pin, err := phone.AppPin(s.App)
	if err != nil {
		return 0, fault.Wrap(fault.NotConfigured, err, "the airswipe app is missing from this installation", "install airswipe again with install.sh")
	}
	return pin, nil
}

// Sign returns the app signed for the phone. It gets a new profile from Apple only if force is set
// or the saved one won't do. It never makes a certificate.
func (s *Signer) Sign(ctx context.Context, udid string, force bool) (Signed, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out Signed
	pin, err := s.Pin()
	if err != nil {
		return out, err
	}
	var account struct {
		Team string `json:"team"`
	}
	raw, err := os.ReadFile(s.path("account.json"))
	if err == nil {
		err = json.Unmarshal(raw, &account)
	}
	if err != nil || account.Team == "" {
		return out, fault.New(fault.NotConfigured, "no Apple account is set up to sign the app", loginFix)
	}
	p12, cert, err := s.identity()
	if err != nil {
		return out, err
	}
	bundleID := appID + "." + account.Team

	raw, _ = os.ReadFile(s.path("app.mobileprovision"))
	profile, _ := phone.ReadProfile(raw) // an unreadable one is replaced
	why, usable := needsProfile(profile, account.Team+"."+bundleID, udid, cert.Raw, time.Now())
	if force {
		why = "asked for"
	}
	if why != "" {
		// Apple's profile covers all phones of the account, but only those that it knows.
		if err = s.run(ctx, "profile", account.Team, bundleID, udid); err == nil {
			if raw, err = os.ReadFile(s.path("app.mobileprovision")); err == nil {
				profile, err = phone.ReadProfile(raw)
			}
			if err != nil {
				return out, err
			}
			if problem, ok := needsProfile(profile, account.Team+"."+bundleID, udid, cert.Raw, time.Now()); !ok {
				return out, fault.New(fault.WDANotSigned, "Apple's new profile can't be used: "+problem, "run `airswipe login`, then try again")
			}
			out.NewProfile = why
		} else if force || !usable {
			return out, err
		} else {
			out.Warning = "couldn't renew the profile, so using the one that ends " + profile.ExpirationDate.Local().Format("2006-01-02 15:04") + ": " + fault.From(err).Message
		}
	}

	out.File = s.path("airswipe.ipa")
	if app, err := phone.ReadSignedApp(out.File); err == nil && app.Pin == pin && app.Profile == profile.UUID && app.BundleID == bundleID {
		out.SignedApp, out.Reused = app, true
		return out, nil
	}
	work, err := os.MkdirTemp(s.Dir, ".sign-*")
	if err != nil {
		return out, err
	}
	defer os.RemoveAll(work)
	made := filepath.Join(work, "airswipe.ipa")
	if err := signing.ResignApp(s.App, made, p12, p12Password, raw, bundleID); err != nil {
		return out, fault.Wrap(fault.Internal, err, "can't sign the airswipe app", "")
	}
	if out.SignedApp, err = phone.ReadSignedApp(made); err != nil {
		return out, err
	}
	if err := os.Chmod(made, 0o600); err != nil {
		return out, err
	}
	return out, os.Rename(made, out.File)
}

func (s *Signer) identity() ([]byte, *x509.Certificate, error) {
	raw, err := os.ReadFile(s.path("identity.p12"))
	if err != nil {
		return nil, nil, fault.New(fault.NotConfigured, "there is no signing certificate here", loginFix)
	}
	_, cert, _, err := pkcs12.DecodeChain(raw, p12Password)
	if err != nil {
		return nil, nil, fault.Wrap(fault.NotConfigured, err, "the signing certificate is unreadable", loginFix)
	}
	if time.Now().After(cert.NotAfter) {
		return nil, nil, fault.New(fault.SignatureExpired, "the signing certificate expired on "+cert.NotAfter.Format(time.DateOnly), loginFix+", which makes a new one")
	}
	return raw, cert, nil
}

// needsProfile says why a new profile is needed, or "". usable is set if the old one still works.
func needsProfile(p phone.Profile, appID, udid string, cert []byte, now time.Time) (why string, usable bool) {
	switch {
	case p.UUID == "":
		return "there was none", false
	case !now.Before(p.ExpirationDate):
		return "the old one had expired", false
	case p.Entitlements.AppID != appID:
		return "the old one was for another app", false
	case !slices.ContainsFunc(p.ProvisionedDevices, func(u string) bool { return strings.EqualFold(u, udid) }):
		return "the old one didn't cover this phone", false
	case !slices.ContainsFunc(p.DeveloperCertificates, func(c []byte) bool { return bytes.Equal(c, cert) }):
		return "the old one was for another certificate", false
	case p.ExpirationDate.Sub(now) < renewBefore:
		return "the old one was about to expire", true
	}
	return "", true
}

// run runs the helper, which saves its results in Dir.
func (s *Signer) run(ctx context.Context, command string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.Helper, append([]string{command, s.Dir}, args...)...)
	cmd.Env = append(os.Environ(), "AIRSWIPE_ANISETTE_URL="+s.AnisetteURL)
	out, err := cmd.Output()
	var last struct{ Event, Code, Message string }
	lines := bufio.NewScanner(bytes.NewReader(out))
	for lines.Scan() {
		_ = json.Unmarshal(lines.Bytes(), &last)
	}
	switch {
	case err == nil && last.Event == "done":
		return nil
	case ctx.Err() != nil:
		return fault.New(fault.Internal, "Apple didn't answer in time", "check that this computer is online, then try again")
	case last.Code == "session":
		return fault.New(fault.NotConfigured, last.Message, loginFix)
	case last.Event == "error":
		return fault.New(fault.Internal, "Apple refused: "+last.Message, "try again. If it keeps failing, "+loginFix)
	case errors.Is(err, os.ErrNotExist):
		return fault.New(fault.NotConfigured, "the airswipe-apple program is missing from this installation", "install airswipe again with install.sh")
	}
	return fmt.Errorf("airswipe-apple stopped: %v", err)
}
