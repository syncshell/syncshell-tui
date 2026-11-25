// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/url"
)

// errPinnedCertificate marks a peer rejected by a pinned TLS certificate.
var errPinnedCertificate = errors.New("pinned certificate rejected")

// Error is a safe user-facing Syncthing failure.
type Error struct {
	Op      string
	Message string
	Status  int
	Err     error
}

// IsHTTPStatus reports whether err is a daemon response with status.
func IsHTTPStatus(err error, status int) bool {
	var requestError *Error
	return errors.As(err, &requestError) && requestError.Status == status
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Op != "" {
		return e.Op + " failed"
	}
	return "Syncthing request failed"
}

// Unwrap exposes the internal cause to code, not formatted diagnostics.
func (e *Error) Unwrap() error { return e.Err }

func failure(op, message string, err error) error {
	return &Error{Op: op, Message: message, Err: err}
}

func classifyNetwork(op string, err error) error {
	if errors.Is(err, context.Canceled) {
		return failure(op, "request canceled", err)
	}
	if isTLSFailure(err) {
		return failure(op, "Syncthing TLS verification failed", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return failure(op, "request timed out", err)
	}
	var netError net.Error
	if errors.As(err, &netError) && netError.Timeout() {
		return failure(op, "request timed out", err)
	}
	var dnsError *net.DNSError
	if errors.As(err, &dnsError) {
		return failure(op, "target name could not be resolved", err)
	}
	var urlError *url.Error
	if errors.As(err, &urlError) {
		return classifyNetwork(op, urlError.Err)
	}
	return failure(op, "could not connect to Syncthing", err)
}

func isTLSFailure(err error) bool {
	var verification *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var operation *net.OpError
	return errors.Is(err, errPinnedCertificate) ||
		errors.As(err, &verification) ||
		errors.As(err, &record) ||
		// The standard library exposes received TLS alerts only through this Op.
		errors.As(err, &operation) && operation.Op == "remote error"
}
