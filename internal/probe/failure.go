package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
)

// Error text and categories are bounded; raw URLs, certificates and bodies stay out of reports.
type Failure struct {
	Kind  string
	Cause error
}

func (e *Failure) Error() string { return "probe failed: " + Category(e) }
func (e *Failure) Unwrap() error { return e.Cause }

func Category(err error) string {
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	var failure *Failure
	if errors.As(err, &failure) {
		switch failure.Kind {
		case "connect", "connect_timeout", "tls", "tls_timeout", "request_timeout", "http_status", "trace_response", "trace_parse", "ws", "cancelled":
			return failure.Kind
		}
	}
	var cert *tls.CertificateVerificationError
	var host x509.HostnameError
	var unknown x509.UnknownAuthorityError
	var record tls.RecordHeaderError
	if errors.As(err, &cert) || errors.As(err, &host) || errors.As(err, &unknown) || errors.As(err, &record) {
		return "tls"
	}
	var timeout net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
		return "request_timeout"
	}
	return "unknown"
}
