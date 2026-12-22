package share

import (
	"archive/zip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"math/big"
	"os"
	"strconv"
	"testing"
	"time"

	"howett.net/plist"
	"software.sslmate.com/src/go-pkcs12"
)

// identity returns a .p12 like airswipe-apple's, and its certificate.
func identity(t *testing.T) (p12 string, cert []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), NotAfter: time.Now().Add(time.Hour)}
	cert, err = x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := x509.ParseCertificate(cert)
	raw, err := pkcs12.Modern.Encode(key, parsed, nil, "airswipe")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw), cert
}

func profile(t *testing.T, id string, cert []byte, days int) string {
	t.Helper()
	raw, err := plist.Marshal(map[string]any{
		"UUID": id, "ExpirationDate": time.Now().Add(time.Duration(days) * 24 * time.Hour), "DeveloperCertificates": [][]byte{cert},
		"Entitlements": map[string]string{"application-identifier": "T.app"},
	}, plist.XMLFormat)
	if err != nil {
		t.Fatal(err)
	}
	return "signature" + string(raw) + "signature"
}

func ipa(t *testing.T, file string, pin int, profile string) {
	t.Helper()
	write(t, file, "")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, _ := plist.Marshal(map[string]string{"AirswipePin": strconv.Itoa(pin)}, plist.XMLFormat)
	z := zip.NewWriter(f)
	for name, text := range map[string]string{"Info.plist": string(info), "embedded.mobileprovision": profile} {
		w, err := z.Create("Payload/A.app/" + name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(text))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSyncApple(t *testing.T) {
	master, _, h, srv, f := setup(t)
	pin, masterPin := 5, 5
	h.pin = func() (int, error) { return masterPin, nil }
	f.pin = func() (int, error) { return pin, nil }
	p12, cert := identity(t)
	write(t, master+"/apple/account.json", `{"team":"T"}`)
	write(t, master+"/apple/session.json", "session")
	write(t, master+"/apple/ani_state", "state")
	write(t, master+"/apple/identity.p12", p12)
	write(t, master+"/apple/0123/key", "never shared")
	write(t, master+"/apple/app.mobileprovision", profile(t, "m1", cert, 5))
	ipa(t, master+"/apple/airswipe.ipa", 5, profile(t, "m1", cert, 5))
	pull := func() error { _, err := f.pull(context.Background(), srv.Client(), srv.URL); return err }
	must := func() {
		t.Helper()
		if err := pull(); err != nil {
			t.Fatal(err)
		}
	}
	has := func(name, want string) {
		t.Helper()
		raw, _ := os.ReadFile(f.reg.Dir + "/apple/" + name)
		if string(raw) != want {
			t.Errorf("%s: got %.40q, want %.40q", name, raw, want)
		}
	}

	must()
	has("identity.p12", p12)
	has("session.json", "session")
	has("0123/key", "")
	if !signedHere(f.reg.Dir+"/apple/airswipe.ipa", 5) {
		t.Error("the signed app wasn't synced")
	}

	// This computer renewed its profile: it keeps it, until the master has a newer one.
	ours := profile(t, "f1", cert, 6)
	write(t, f.reg.Dir+"/apple/app.mobileprovision", ours)
	must()
	has("app.mobileprovision", ours)
	newer := profile(t, "m2", cert, 7)
	write(t, master+"/apple/app.mobileprovision", newer)
	must()
	has("app.mobileprovision", newer)

	// An expired one is of no use, and the one here stays also if the master has none.
	write(t, master+"/apple/app.mobileprovision", profile(t, "old", cert, -1))
	must()
	has("app.mobileprovision", newer)
	_ = os.Remove(master + "/apple/app.mobileprovision")
	must()
	has("app.mobileprovision", newer)

	// After a new certificate, a profile for the old one doesn't count, however new it is.
	p12, cert = identity(t)
	write(t, master+"/apple/identity.p12", p12)
	fresh := profile(t, "m3", cert, 3)
	write(t, master+"/apple/app.mobileprovision", fresh)
	must()
	has("identity.p12", p12)
	has("app.mobileprovision", fresh)

	// A newer computer keeps syncing, but doesn't take the master's older app.
	pin = 6
	_ = os.Remove(f.reg.Dir + "/apple/airswipe.ipa")
	must()
	if _, err := os.Stat(f.reg.Dir + "/apple/airswipe.ipa"); err == nil {
		t.Error("took an older app")
	}
	// An older one must be updated first, and changes nothing.
	pin = 4
	write(t, master+"/apple/session.json", "session 2")
	if err := pull(); !errors.Is(err, ErrOlder) {
		t.Fatalf("got %v", err)
	}
	has("session.json", "session")

	// The master logged out.
	pin = 5
	_ = os.RemoveAll(master + "/apple")
	must()
	has("identity.p12", "")
	has("app.mobileprovision", "")
}
