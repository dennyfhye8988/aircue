// Package network finds the phone in Tailscale and decides how to reach it.
package network

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"time"

	"github.com/danielpaulus/go-ios/ios/tunnel"
	"golang.org/x/net/proxy"

	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
)

// Status is the part of `tailscale status --json` that we use.
type Status struct {
	TUN  bool // Tailscale has a network interface on this computer
	Self Peer
	Peer map[string]Peer
}

type Peer struct {
	ID           string
	TailscaleIPs []string
	Online       bool
	OS           string
	HostName     string
	DNSName      string
	UserID       int64
	Tags         []string
}

// ReadStatus asks the local Tailscale.
func ReadStatus(ctx context.Context) (Status, error) {
	var s Status
	err := ask(ctx, &s, "status", "--json")
	return s, err
}

// Caller is who opened a connection to us, according to Tailscale.
type Caller struct {
	Node struct {
		ComputedName string
		Tags         []string
	}
	UserProfile struct{ ID int64 }
}

// WhoIs identifies the other end of a connection by its address and port.
func WhoIs(ctx context.Context, remote string) (Caller, error) {
	var c Caller
	err := ask(ctx, &c, "whois", "--json", remote)
	return c, err
}

func ask(ctx context.Context, answer any, args ...string) error {
	for _, name := range []string{"tailscale", "/opt/homebrew/bin/tailscale", "/usr/local/bin/tailscale", "/Applications/Tailscale.app/Contents/MacOS/Tailscale"} {
		bin, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		out, err := exec.CommandContext(ctx, bin, args...).Output()
		if err != nil {
			return fmt.Errorf("tailscale %s: %w", args[0], err)
		}
		return json.Unmarshal(out, answer)
	}
	return errors.New("the tailscale command was not found")
}

// Find returns the phone's entry in Tailscale.
func (s Status) Find(d registry.Device) (Peer, bool) {
	for _, p := range s.Peer {
		if (d.TailscaleID != "" && p.ID == d.TailscaleID) || (d.TailscaleID == "" && slices.Contains(p.TailscaleIPs, d.IP)) {
			return p, true
		}
	}
	return Peer{}, false
}

// Address returns the phone's current Tailscale IPv4 address, or the saved one if Tailscale
// doesn't know the phone.
func (s Status) Address(d registry.Device) string {
	p, _ := s.Find(d)
	if ip := p.IPv4(); ip != "" {
		return ip
	}
	return d.IP
}

// IPv4 returns the Tailscale IPv4 address, or "".
func (p Peer) IPv4() string {
	for _, a := range p.TailscaleIPs {
		if ip := net.ParseIP(a); ip != nil && ip.To4() != nil {
			return a
		}
	}
	return ""
}

// Dialer returns how to open connections to the phone, and the name of the mode. Both the
// pairing and the tunnel connection must use it.
func Dialer(mode string, s Status, statusErr error) (tunnel.DialFunc, string, error) {
	direct := (&net.Dialer{}).DialContext
	switch mode {
	case "direct":
		return direct, "direct", nil
	case "auto", "":
		// Trust Tailscale's own status. Testing whether the phone answers could hide a broken
		// setup: a VM may reach it through its host.
		if statusErr != nil {
			return nil, "", fault.Wrap(fault.NotConfigured, statusErr, "can't ask Tailscale how to reach the phone", "start Tailscale, or set network to direct or socks5://host:port")
		}
		if s.TUN {
			return direct, "direct", nil
		}
		if mode = os.Getenv("ALL_PROXY"); mode == "" {
			return nil, "", fault.New(fault.NotConfigured, "Tailscale has no network interface here and no proxy is set", "set network to socks5://host:port")
		}
	}
	u, err := url.Parse(mode)
	if err != nil || (u.Scheme != "socks5" && u.Scheme != "socks5h") || u.Host == "" {
		return nil, "", fault.New(fault.NotConfigured, "the network setting is not valid", "use auto, direct or socks5://host:port") // may hold a password
	}
	var auth *proxy.Auth
	if u.User != nil {
		pass, _ := u.User.Password()
		auth = &proxy.Auth{User: u.User.Username(), Password: pass}
	}
	d, err := proxy.SOCKS5("tcp", u.Host, auth, &net.Dialer{})
	if err != nil {
		return nil, "", err
	}
	return d.(proxy.ContextDialer).DialContext, "socks5", nil
}

// Retry returns a dial that tries again until ctx ends: Tailscale may need a few seconds after a
// computer or phone wakes up. It gives up at once if the other side refuses, as it is awake then.
func Retry(dial tunnel.DialFunc) tunnel.DialFunc { return retry(dial, 5*time.Second, time.Second) }

func retry(dial tunnel.DialFunc, limit, pause time.Duration) tunnel.DialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		for {
			try, cancel := context.WithTimeout(ctx, limit)
			c, err := dial(try, network, addr)
			cancel()
			if err == nil || errors.Is(err, syscall.ECONNREFUSED) {
				return c, err
			}
			select {
			case <-ctx.Done():
				return nil, err
			case <-time.After(pause):
			}
		}
	}
}
