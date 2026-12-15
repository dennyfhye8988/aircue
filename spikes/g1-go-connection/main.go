// Command g1 checks gate G1: open a tunnel to an iPhone at a known address and list
// its services, with everything after the outer connections inside this process.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/tunnel"
)

// record is the plan's pairing record; []byte fields are base64 in JSON.
type record struct {
	HostIdentifier string `json:"host_identifier"`
	HostPrivateKey []byte `json:"host_private_key"`
	UDID           string `json:"udid"`
}

func main() {
	host := flag.String("host", "", "phone's Tailscale IP")
	port := flag.Int("port", 49152, "pairing port")
	path := flag.String("record", "", "pairing record (JSON)")
	n := flag.Int("n", 10, "number of connections")
	limit := flag.Duration("limit", 5*time.Second, "time allowed per connection")
	hold := flag.Duration("hold", 0, "keep the last tunnel open this long")
	flag.Parse()

	raw, err := os.ReadFile(*path)
	if err != nil {
		fatal(err)
	}
	var rec record
	if err := json.Unmarshal(raw, &rec); err != nil {
		fatal(err)
	}

	failed := 0
	for i := 1; i <= *n; i++ {
		h := time.Duration(0)
		if i == *n {
			h = *hold
		}
		start := time.Now()
		services, took, err := attempt(*host, *port, rec, *limit, h)
		if err != nil {
			failed++
			fmt.Printf("%2d FAIL %4dms %v\n", i, time.Since(start).Milliseconds(), err)
			continue
		}
		fmt.Printf("%2d ok   %4dms %d services\n", i, took.Milliseconds(), services)
	}
	fmt.Printf("%d of %d succeeded\n", *n-failed, *n)
	if failed > 0 {
		os.Exit(1)
	}
}

func attempt(host string, port int, rec record, limit, hold time.Duration) (int, time.Duration, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	start := time.Now()
	t, err := tunnel.ConnectDirect(ctx, (&net.Dialer{}).DialContext, host, port,
		tunnel.HostIdentity{Identifier: rec.HostIdentifier, PrivateKey: rec.HostPrivateKey})
	if err != nil {
		return 0, 0, err
	}
	defer t.Close()

	conn, err := t.Dial(ctx, t.RsdPort)
	if err != nil {
		return 0, 0, fmt.Errorf("service discovery port: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	rsd, err := ios.NewRsdServiceFromConn(conn)
	if err != nil {
		return 0, 0, err
	}
	defer rsd.Close()
	res, err := rsd.Handshake()
	if err != nil {
		return 0, 0, err
	}
	if res.Udid != rec.UDID {
		return 0, 0, errors.New("connected to a different phone")
	}
	took := time.Since(start)
	stop()
	time.Sleep(hold)
	return len(res.Services), took, nil
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(2)
}
