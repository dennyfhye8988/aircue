package device

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
)

// Forward is an open port on localhost that leads to WDA.
type Forward struct {
	URL   string
	srv   *http.Server
	ended chan struct{}
}

// Ended is closed when the port closed.
func (f *Forward) Ended() <-chan struct{} { return f.ended }

// Close closes the port and its connections.
func (f *Forward) Close() { _ = f.srv.Close() }

// Forward opens a port at listen, which must be a localhost address. It closes when control of
// the phone ends.
func (d *Device) Forward(listen string) (*Forward, error) {
	if listen == "" {
		listen = "127.0.0.1:0"
	}
	addr, err := netip.ParseAddrPort(listen)
	if err != nil || !addr.Addr().IsLoopback() {
		return nil, fault.New(fault.Usage, "the address must be on this computer", "use 127.0.0.1:PORT")
	}
	d.mu.Lock()
	a := d.cur
	d.mu.Unlock()
	if a == nil {
		return nil, notUpError()
	}
	l, err := net.Listen("tcp", listen)
	if err != nil {
		return nil, fault.Wrap(fault.Usage, err, "can't open the port", "use another port")
	}
	f := &Forward{
		URL:   "http://" + l.Addr().String(),
		srv:   &http.Server{Handler: localOnly(d), ReadHeaderTimeout: 10 * time.Second, ErrorLog: log.New(io.Discard, "", 0)},
		ended: make(chan struct{}),
	}
	stop := context.AfterFunc(a.ctx, func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second) // let requests get their error
		defer cancel()
		if f.srv.Shutdown(ctx) != nil {
			_ = f.srv.Close()
		}
	})
	go func() {
		_ = f.srv.Serve(l)
		stop()
		close(f.ended)
	}()
	return f, nil
}

// localOnly refuses requests that come from web pages. A browser on this computer can reach
// localhost ports too, so without this any website could control the phone.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		ip, err := netip.ParseAddr(host)
		local := host == "localhost" || (err == nil && ip.IsLoopback())
		if !local || r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
			w.Header().Set("Connection", "close")
			WriteError(w, fault.New(fault.Usage, "requests from web pages are refused", ""))
			return
		}
		next.ServeHTTP(w, r)
	})
}
