// Package fault defines the errors that clients see. Codes and exit codes follow the plan.
package fault

import (
	"errors"
	"net/http"
)

type Code string

const (
	Internal         Code = "error"
	Usage            Code = "usage"
	Busy             Code = "busy"
	NotUp            Code = "not_up"
	NeedsHuman       Code = "needs_human"
	WDANotSigned     Code = "wda_not_signed"
	SignatureExpired Code = "signature_expired"
	Unreachable      Code = "unreachable"
	TunnelFailed     Code = "tunnel_failed"
	NotConfigured    Code = "not_configured"
	Lost             Code = "lost"
	VersionMismatch  Code = "version_mismatch"
	PairingRejected  Code = "pairing_rejected"
	Blocked          Code = "blocked"
)

var info = map[Code]struct{ exit, http int }{
	Internal:         {1, http.StatusInternalServerError},
	Usage:            {2, http.StatusBadRequest},
	Busy:             {10, http.StatusConflict},
	NotUp:            {11, http.StatusConflict},
	NeedsHuman:       {12, http.StatusLocked},
	WDANotSigned:     {13, http.StatusFailedDependency},
	SignatureExpired: {14, http.StatusFailedDependency},
	Unreachable:      {15, http.StatusGatewayTimeout},
	TunnelFailed:     {16, http.StatusBadGateway},
	NotConfigured:    {17, http.StatusFailedDependency},
	Lost:             {18, http.StatusBadGateway},
	VersionMismatch:  {19, http.StatusConflict},
	PairingRejected:  {20, http.StatusForbidden},
	Blocked:          {21, http.StatusForbidden},
}

// Error is what a client gets. Message and Fix must never contain secrets.
type Error struct {
	Code    Code   `json:"code"`
	Exit    int    `json:"exit"`
	Step    string `json:"step,omitempty"`
	Message string `json:"message"`
	Fix     string `json:"fix,omitempty"`
	cause   error
}

func New(code Code, message, fix string) *Error {
	return &Error{Code: code, Exit: info[code].exit, Message: message, Fix: fix}
}

func Wrap(code Code, cause error, message, fix string) *Error {
	e := New(code, message+": "+cause.Error(), fix)
	e.cause = cause
	return e
}

func (e *Error) Error() string   { return e.Message }
func (e *Error) Unwrap() error   { return e.cause }
func (e *Error) HTTPStatus() int { return info[e.Code].http }

// At returns err as an *Error that names the step it happened in.
func At(step string, err error) *Error {
	e := *From(err)
	if e.Step == "" {
		e.Step = step
	}
	return &e
}

// From returns err as an *Error.
func From(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	e = New(Internal, err.Error(), "")
	e.cause = err
	return e
}
