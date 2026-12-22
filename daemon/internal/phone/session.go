package phone

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/tunnel"
)

const (
	dialTimeout = 15 * time.Second
	// testService only exists while the developer disk image is mounted.
	testService = "com.apple.dt.testmanagerd.remote"
)

// Session is a tunnel to one phone. Nothing in it listens on a local port.
type Session struct {
	Device ios.DeviceEntry

	tunnel *tunnel.DirectTunnel
	rsd    ios.RsdService
}

// Connect opens a tunnel to the phone at host:port and reads its list of services.
// Errors wrap tunnel.ErrPairingRejected when the phone doesn't accept the record.
func Connect(ctx context.Context, dial tunnel.DialFunc, host string, port int, rec Record) (*Session, error) {
	t, err := tunnel.ConnectDirect(ctx, dial, host, port,
		tunnel.HostIdentity{Identifier: rec.HostIdentifier, PrivateKey: rec.HostPrivateKey})
	if err != nil {
		return nil, err
	}
	return open(ctx, t, rec.UDID)
}

// ConnectUSB opens a tunnel to a phone on the cable. It needs no pairing record.
func ConnectUSB(ctx context.Context, d ios.DeviceEntry) (*Session, error) {
	t, err := tunnel.ConnectDirectLockdown(ctx, d)
	if err != nil {
		return nil, err
	}
	return open(ctx, t, d.Properties.SerialNumber)
}

// open reads the phone's list of services. It closes the tunnel if that fails.
func open(ctx context.Context, t *tunnel.DirectTunnel, udid string) (_ *Session, err error) {
	defer func() {
		if err != nil {
			_ = t.Close()
		}
	}()

	conn, err := t.Dial(ctx, t.RsdPort)
	if err != nil {
		return nil, fmt.Errorf("service discovery: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	rsd, err := ios.NewRsdServiceFromConn(conn)
	if err != nil {
		return nil, fmt.Errorf("service discovery: %w", err)
	}
	// Once per tunnel; see HandshakeAsHost. Without it the phone may refuse large replies.
	services, err := rsd.HandshakeAsHost()
	if err != nil {
		return nil, fmt.Errorf("service discovery: %w", err)
	}
	if services.Udid != udid {
		return nil, errors.New("a different phone answered")
	}

	device := ios.DeviceEntry{Address: t.Address, Rsd: services}
	device.Properties.SerialNumber = udid
	device.Dial = func(port int) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
		defer cancel()
		return t.Dial(ctx, port)
	}
	return &Session{Device: device, tunnel: t, rsd: rsd}, nil
}

// Address is the phone's address inside the tunnel.
func (s *Session) Address() string { return s.tunnel.Address }

// Dial connects to a port on the phone through the tunnel.
func (s *Session) Dial(ctx context.Context, port int) (net.Conn, error) {
	return s.tunnel.Dial(ctx, port)
}

// DiskImageMounted reports whether the developer disk image was mounted when the session started.
func (s *Session) DiskImageMounted() bool {
	return s.Device.Rsd.GetPort(testService) != 0
}

// Close ends the tunnel and everything in it.
func (s *Session) Close() error { return s.tunnel.Close() }
