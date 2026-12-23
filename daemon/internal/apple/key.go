package apple

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"

	"software.sslmate.com/src/go-pkcs12"

	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
)

// ErrPassword means that the file needs another password.
var ErrPassword = errors.New("the password is wrong")

// ReadKey returns the private key in a .p12, PEM or DER file as PKCS #8.
func ReadKey(raw []byte, password string) ([]byte, error) {
	key, err := parseKey(raw, password)
	if err != nil {
		return nil, err
	}
	private, ok := key.(*rsa.PrivateKey)
	if !ok || private.N.BitLen() != 2048 {
		return nil, fault.New(fault.Usage, "this isn't a key for an Apple development certificate, which is RSA with 2048 bits", "")
	}
	return x509.MarshalPKCS8PrivateKey(private)
}

func parseKey(raw []byte, password string) (any, error) {
	if key, _, _, err := pkcs12.DecodeChain(raw, password); err == nil {
		return key, nil
	} else if errors.Is(err, pkcs12.ErrIncorrectPassword) {
		return nil, ErrPassword
	}
	ders := [][]byte{raw}
	for block, rest := pem.Decode(raw); block != nil; block, rest = pem.Decode(rest) {
		if block.Type == "ENCRYPTED PRIVATE KEY" || block.Headers["DEK-Info"] != "" {
			return nil, fault.New(fault.Usage, "the private key is encrypted", "use a .p12 file, or remove the password with `openssl pkey`")
		}
		ders = append(ders, block.Bytes)
	}
	for _, der := range ders {
		if key, err := x509.ParsePKCS8PrivateKey(der); err == nil {
			return key, nil
		}
		if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
			return key, nil
		}
	}
	return nil, fault.New(fault.Usage, "the file has no private key", "use a .p12 file with the certificate and its key, or the private key itself")
}
