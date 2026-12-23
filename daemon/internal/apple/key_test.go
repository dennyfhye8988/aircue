package apple

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"testing"
	"time"

	"software.sslmate.com/src/go-pkcs12"
)

func TestReadKey(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	want, _ := x509.MarshalPKCS8PrivateKey(key)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	cert, _ := x509.ParseCertificate(der)
	modern, _ := pkcs12.Modern.Encode(key, cert, nil, "secret")
	legacy, _ := pkcs12.LegacyRC2.Encode(key, cert, nil, "secret") // as Keychain Access makes them
	open, _ := pkcs12.Modern.Encode(key, cert, nil, "")
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ec, _ := x509.MarshalPKCS8PrivateKey(other)
	text := func(kind string, der []byte) []byte { return pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}) }
	for name, c := range map[string]struct {
		raw      []byte
		password string
		ok       bool
		wrong    bool // the password
	}{
		"p12":              {modern, "secret", true, false},
		"old p12":          {legacy, "secret", true, false},
		"p12, no password": {open, "", true, false},
		"wrong password":   {modern, "", false, true},
		"old, wrong":       {legacy, "x", false, true},
		"PKCS 8":           {want, "", true, false},
		"PEM":              {text("PRIVATE KEY", want), "", true, false},
		"old PEM":          {text("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key)), "", true, false},
		"after the cert":   {append(text("CERTIFICATE", der), text("PRIVATE KEY", want)...), "", true, false},
		"encrypted PEM":    {text("ENCRYPTED PRIVATE KEY", want), "", false, false},
		"only the cert":    {der, "", false, false},
		"elliptic curve":   {ec, "", false, false},
		"nothing":          {nil, "", false, false},
	} {
		got, err := ReadKey(c.raw, c.password)
		if (err == nil) != c.ok || (c.ok && !bytes.Equal(got, want)) || errors.Is(err, ErrPassword) != c.wrong {
			t.Errorf("%s: %v", name, err)
		}
	}
}
