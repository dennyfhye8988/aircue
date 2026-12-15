// Command g3 checks gate G3: sign WDA with go-ios and an App Store Connect API key,
// reusing an existing certificate. It never creates or revokes certificates.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/signing"
)

func main() {
	app := flag.String("app", "", "unsigned .app")
	out := flag.String("out", "", "signed .app to write")
	bundle := flag.String("bundle", "", "bundle ID, ending in .xctrunner")
	udid := flag.String("udid", "", "iPhone UDID")
	keyID := flag.String("key-id", "", "API key ID")
	issuer := flag.String("issuer", "", "issuer ID")
	key := flag.String("key", "", "path of the .p8 file")
	cert := flag.String("cert-id", "", "App Store Connect ID of the existing certificate (required)")
	p12 := flag.String("p12", "", "that certificate with its private key")
	passFile := flag.String("pass-file", "", "file holding the .p12 password")
	profile := flag.String("profile", "", "profile path; created through Apple only if the file is missing")
	flag.Parse()
	if *cert == "" {
		fatal(errors.New("-cert-id is required, so that no certificate is created"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if _, err := os.Stat(*profile); errors.Is(err, os.ErrNotExist) {
		creds, err := signing.LoadAppStoreConnectCredentials(*keyID, *issuer, *key)
		if err != nil {
			fatal(err)
		}
		device := ios.DeviceEntry{}
		device.Properties.SerialNumber = *udid
		if _, err := signing.PrepareSigningAssets(ctx, signing.PrepareAssetsOptions{
			BundleID: *bundle, BundleName: "airswipe WDA", ProfileName: "airswipe WDA development",
			ProfileOut: *profile, Credentials: creds, Device: device, CertificateID: *cert,
		}); err != nil {
			fatal(err)
		}
		fmt.Println("profile created")
	} else if err != nil {
		fatal(err)
	}

	pass, err := os.ReadFile(*passFile)
	if err != nil {
		fatal(err)
	}
	if _, err := signing.SignWithFiles(signing.SignWithFilesOptions{
		AppPath: *app, OutputPath: *out, BundleID: *bundle,
		P12Path: *p12, P12Password: string(pass), ProfilePath: *profile,
	}); err != nil {
		fatal(err)
	}
	fmt.Println("signed")
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
