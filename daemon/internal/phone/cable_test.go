package phone

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/danielpaulus/go-ios/ios"
)

func TestCable(t *testing.T) {
	_, missing := net.Dial("unix", filepath.Join(t.TempDir(), "none"))
	refused := &net.OpError{Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	phone := func(kind string) (e ios.DeviceEntry) { e.Properties.ConnectionType = kind; return }
	yes, no := func() bool { return true }, func() bool { return false }
	for name, c := range map[string]struct {
		cable cable
		all   []ios.DeviceEntry
		err   error
		n     int
		says  string
	}{
		"one phone, and one on Wi-Fi": {cable: cable{linux: true}, all: []ios.DeviceEntry{phone("USB"), phone("Network")}, n: 1},
		"Linux, nothing plugged in":   {cable: cable{linux: true, installed: yes, pluggedIn: no}, err: missing},
		"Linux, old socket":           {cable: cable{linux: true, installed: yes, pluggedIn: no}, err: refused},
		"Linux, not installed":        {cable: cable{linux: true, installed: no}, err: missing, says: "isn't installed"},
		"Linux, not started":          {cable: cable{linux: true, installed: yes, pluggedIn: yes}, err: missing, says: "isn't running"},
		"Linux, other error":          {cable: cable{linux: true, installed: yes, pluggedIn: no}, err: errors.New("odd"), says: "odd"},
		"another address":             {cable: cable{linux: true, elsewhere: "host:1"}, err: refused, says: "at host:1"},
		"Mac":                         {cable: cable{}, err: missing, says: "can't list"},
	} {
		c.cable.limit = time.Second
		c.cable.list = func() (ios.DeviceList, error) { return ios.DeviceList{DeviceList: c.all}, c.err }
		got, err := c.cable.phones()
		if len(got) != c.n || (err != nil) != (c.says != "") || (err != nil && !strings.Contains(err.Error(), c.says)) {
			t.Errorf("%s: %d phones, %v", name, len(got), err)
		}
	}
	hangs := cable{limit: 10 * time.Millisecond, list: func() (ios.DeviceList, error) { select {} }}
	if _, err := hangs.phones(); err == nil || !strings.Contains(err.Error(), "doesn't answer") {
		t.Error("hangs:", err)
	}
}

func TestOnUSB(t *testing.T) {
	dir := t.TempDir()
	add := func(name, vendor, product string) {
		_ = os.MkdirAll(filepath.Join(dir, name), 0o700)
		_ = os.WriteFile(filepath.Join(dir, name, "idVendor"), []byte(vendor+"\n"), 0o600)
		_ = os.WriteFile(filepath.Join(dir, name, "idProduct"), []byte(product+"\n"), 0o600)
	}
	add("1-1", "05ac", "024f") // an Apple keyboard
	add("1-2", "1d6b", "12a8")
	if onUSB(dir) {
		t.Error("found an iPhone")
	}
	add("1-3", "05ac", "12a8")
	if !onUSB(dir) {
		t.Error("didn't find the iPhone")
	}
}
