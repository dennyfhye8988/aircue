package server

import (
	"net/http"

	"github.com/nicorobinreal/airswipe/daemon/internal/device"
	"github.com/nicorobinreal/airswipe/daemon/internal/fault"
	"github.com/nicorobinreal/airswipe/daemon/internal/registry"
	"github.com/nicorobinreal/airswipe/daemon/internal/setup"
)

// setupRoutes are the steps of `airswipe device onboard`, and removing a phone.
func (s *Server) setupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/usb", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, func() (any, error) {
			if err := s.masterOnly(); err != nil {
				return nil, err
			}
			return setup.List()
		})
	})
	mux.HandleFunc("POST /v1/usb/{udid}/developer-mode", withUDID(func(_ *http.Request, udid string) (any, error) {
		return struct{}{}, setup.RevealDeveloperMode(udid)
	}))
	mux.HandleFunc("POST /v1/usb/{udid}/pair", withUDID(func(r *http.Request, udid string) (any, error) {
		return struct{}{}, setup.Pair(r.Context(), s.reg, udid)
	}))
	mux.HandleFunc("POST /v1/usb/{udid}/save", withUDID(func(r *http.Request, udid string) (any, error) {
		return setup.Save(s.reg, udid, r.URL.Query().Get("alias"))
	}))
	mux.HandleFunc("POST /v1/usb/{udid}/apps", withUDID(func(r *http.Request, udid string) (any, error) {
		replaced, err := setup.Apps(r.Context(), s.reg, udid)
		return map[string]bool{"key_replaced": replaced}, err
	}))
	mux.HandleFunc("POST /v1/usb/{udid}/image", withUDID(func(r *http.Request, udid string) (any, error) {
		return struct{}{}, setup.Image(r.Context(), s.reg.ImageDir(s.cfg.ImageDir), udid)
	}))
	mux.HandleFunc("POST /v1/usb/{udid}/link", withUDID(func(r *http.Request, udid string) (any, error) {
		return setup.Link(r.Context(), s.cfg, s.reg, udid, r.URL.Query().Get("alias"))
	}))
	mux.HandleFunc("DELETE /v1/devices/{d}", s.withDevice(func(w http.ResponseWriter, r *http.Request, d *device.Device) {
		answer(w, func() (any, error) {
			if err := s.masterOnly(); err != nil {
				return nil, err
			}
			info := d.Info()
			d.Close(r.Context())
			return info, s.reg.Remove(registry.Device{UDID: info.UDID})
		})
	}))
}

// masterOnly refuses changes that the next sync would undo.
func (s *Server) masterOnly() error {
	if s.cfg.Master == "" {
		return nil
	}
	return fault.New(fault.Usage, "this computer follows "+s.cfg.Master, "do this on the master")
}

func withUDID(f func(r *http.Request, udid string) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		answer(w, func() (any, error) {
			udid := r.PathValue("udid")
			if !registry.ValidUDID(udid) {
				return nil, fault.New(fault.Usage, "that is not a UDID", "")
			}
			return f(r, udid)
		})
	}
}

func answer(w http.ResponseWriter, f func() (any, error)) {
	v, err := f()
	if err != nil {
		device.WriteError(w, err)
		return
	}
	writeJSON(w, v)
}
