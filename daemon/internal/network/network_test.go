package network

import (
	"errors"
	"testing"

	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

func TestDialerMode(t *testing.T) {
	down := errors.New("stopped")
	for name, c := range map[string]struct {
		mode, proxy string
		status      Status
		err         error
		want        string // "" means an error
	}{
		"auto, interface":        {"auto", "", Status{TUN: true}, nil, "direct"},
		"auto, proxy":            {"auto", "socks5://127.0.0.1:1055", Status{}, nil, "socks5"},
		"auto, neither":          {"auto", "", Status{}, nil, ""},
		"auto, tailscale down":   {"auto", "", Status{}, down, ""},
		"direct, tailscale down": {"direct", "", Status{}, down, "direct"},
		"socks5":                 {"socks5://u:p@127.0.0.1:1055", "", Status{}, down, "socks5"},
		"http proxy":             {"http://127.0.0.1:1", "", Status{}, nil, ""},
		"nonsense":               {"fast", "", Status{}, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("ALL_PROXY", c.proxy)
			_, mode, err := Dialer(c.mode, c.status, c.err)
			if mode != c.want || (err == nil) != (c.want != "") {
				t.Fatalf("got %q, %v", mode, err)
			}
		})
	}
}

func TestAddress(t *testing.T) {
	s := Status{Peer: map[string]Peer{"k": {ID: "n1", TailscaleIPs: []string{"fd7a::1", "100.9.9.9"}}}}
	for id, want := range map[string]string{"n1": "100.9.9.9", "other": "100.1.1.1", "": "100.1.1.1"} {
		if got := s.Address(registry.Device{TailscaleID: id, IP: "100.1.1.1"}); got != want {
			t.Errorf("%q: got %s", id, got)
		}
	}
}
