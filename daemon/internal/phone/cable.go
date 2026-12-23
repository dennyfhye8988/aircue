package phone

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/danielpaulus/go-ios/ios"

	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
)

// Cable returns the phones on the cable. usbmuxd, which is part of macOS and a package on Linux,
// knows them.
func Cable() ([]ios.DeviceEntry, error) {
	c := cable{list: ios.ListDevices, linux: runtime.GOOS == "linux", elsewhere: os.Getenv("USBMUXD_SOCKET_ADDRESS"), installed: usbmuxdInstalled, pluggedIn: iPhonePluggedIn, limit: 10 * time.Second}
	return c.phones()
}

type cable struct {
	list      func() (ios.DeviceList, error)
	linux     bool
	elsewhere string // another address than the usual one
	installed func() bool
	pluggedIn func() bool
	limit     time.Duration
}

func (c cable) phones() ([]ios.DeviceEntry, error) {
	type answer struct {
		all ios.DeviceList
		err error
	}
	got := make(chan answer, 1)
	go func() {
		all, err := c.list()
		got <- answer{all, err}
	}()
	restart := "unplug the iPhone and plug it in again"
	if c.linux {
		restart += "; if that doesn't help, run `sudo systemctl restart usbmuxd`"
	}
	var a answer
	select {
	case a = <-got:
	case <-time.After(c.limit): // go-ios sets no limit, and usbmuxd is known to hang
		return nil, fault.New(fault.Unreachable, "usbmuxd, which connects to iPhones on the cable, doesn't answer", restart)
	}
	if a.err != nil {
		stopped := errors.Is(a.err, fs.ErrNotExist) || errors.Is(a.err, syscall.ECONNREFUSED)
		switch {
		case c.elsewhere != "":
			return nil, fault.Wrap(fault.Unreachable, a.err, "can't reach usbmuxd at "+c.elsewhere, "check USBMUXD_SOCKET_ADDRESS")
		case !c.linux || !stopped:
			return nil, fault.Wrap(fault.Internal, a.err, "can't list the phones on the cable", restart)
		case !c.installed():
			return nil, fault.New(fault.NotConfigured, "usbmuxd isn't installed; it connects to iPhones on the cable", "install it, for example with `sudo apt install usbmuxd`, then plug the iPhone in again")
		case c.pluggedIn():
			return nil, fault.New(fault.Unreachable, "an iPhone is on the cable, but usbmuxd isn't running", "unplug it and plug it in again; if that doesn't help, run `sudo systemctl start usbmuxd`")
		}
		return nil, nil // Linux starts it with the first iPhone, and stops it after the last
	}
	var phones []ios.DeviceEntry
	for _, d := range a.all.DeviceList {
		if d.Properties.ConnectionType == "USB" {
			phones = append(phones, d)
		}
	}
	return phones, nil
}

func usbmuxdInstalled() bool {
	for _, name := range []string{"usbmuxd", "/usr/sbin/usbmuxd", "/usr/local/sbin/usbmuxd"} { // sbin may not be in PATH
		if _, err := exec.LookPath(name); err == nil {
			return true
		}
	}
	return false
}

// iPhonePluggedIn asks Linux itself. usbmuxd takes a moment to start, so it waits a little first.
func iPhonePluggedIn() bool {
	if !onUSB("/sys/bus/usb/devices") {
		return false
	}
	time.Sleep(3 * time.Second)
	_, err := ios.ListDevices()
	return err != nil && onUSB("/sys/bus/usb/devices")
}

// onUSB looks for the same products as usbmuxd's udev rules: iPhones and iPads.
func onUSB(devices string) bool {
	all, _ := filepath.Glob(filepath.Join(devices, "*", "idVendor"))
	for _, file := range all {
		vendor, _ := os.ReadFile(file)
		product, _ := os.ReadFile(filepath.Join(filepath.Dir(file), "idProduct"))
		id := strings.TrimSpace(string(product))
		if strings.TrimSpace(string(vendor)) == "05ac" && (strings.HasPrefix(id, "129") || strings.HasPrefix(id, "12a") || strings.HasPrefix(id, "12b")) {
			return true
		}
	}
	return false
}
