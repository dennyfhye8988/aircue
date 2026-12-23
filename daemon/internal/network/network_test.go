package network

import (
	"context"
	"errors"
	"net"
	"os"
	"syscall"
	"testing"
	"time"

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

func TestRetry(t *testing.T) {
	asleep := errors.New("no route")
	for name, c := range map[string]struct {
		answers []error // the last one repeats
		tries   int     // 0: until the time is up
		err     error
	}{
		"awake":          {[]error{nil}, 1, nil},
		"wakes up":       {[]error{asleep, asleep, nil}, 3, nil},
		"stays away":     {[]error{asleep}, 0, asleep},
		"refuses":        {[]error{&net.OpError{Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}}, 1, syscall.ECONNREFUSED},
		"hangs, then up": {[]error{context.DeadlineExceeded, nil}, 2, nil},
		"hangs for ever": {[]error{context.DeadlineExceeded}, 0, context.DeadlineExceeded},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		tries := 0
		conn, err := retry(func(ctx context.Context, _, _ string) (net.Conn, error) {
			answer := c.answers[min(tries, len(c.answers)-1)]
			tries++
			if answer == context.DeadlineExceeded {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			if answer != nil {
				return nil, answer
			}
			return &net.TCPConn{}, nil
		}, 20*time.Millisecond, 5*time.Millisecond)(ctx, "tcp", "x")
		cancel()
		if !errors.Is(err, c.err) || (conn != nil) != (c.err == nil) || (c.tries != 0 && tries != c.tries) || (c.tries == 0 && tries < 3) {
			t.Errorf("%s: %d tries, %v", name, tries, err)
		}
	}
}
