package probe

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
)

func TestSampleFailureCategories(t *testing.T) {
	for _, kind := range []string{"http_status", "trace_response", "trace_parse", "request_timeout", "tls", "tls_timeout", "connect", "connect_timeout", "cancelled"} {
		t.Run(kind, func(t *testing.T) {
			fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch kind {
				case "http_status":
					w.WriteHeader(503)
				case "trace_response":
					_, _ = io.WriteString(w, strings.Repeat("x", 4097))
				case "trace_parse":
					_, _ = io.WriteString(w, "ip=invalid\ncolo=private-response\n")
				case "request_timeout":
					<-r.Context().Done()
				default:
					_, _ = io.WriteString(w, "ip=192.0.2.1\ncolo=HKG\n")
				}
			}))
			defer fixture.Close()
			fixture.Config.ErrorLog = log.New(io.Discard, "", 0)
			roots := x509.NewCertPool()
			roots.AddCert(fixture.Certificate())
			p := Prober{RootCAs: roots, TraceHost: "example.com", DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", fixture.Listener.Addr().String())
			}}
			switch kind {
			case "tls":
				p.TraceHost = "wrong.example.test"
			case "connect":
				p.DialContext = func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("private-dial-error") }
			case "connect_timeout":
				p.DialContext = func(context.Context, string, string) (net.Conn, error) { return nil, context.DeadlineExceeded }
			case "tls_timeout":
				client, server := net.Pipe()
				defer client.Close()
				defer server.Close()
				p.DialContext = func(context.Context, string, string) (net.Conn, error) { return client, nil }
			}
			opts := config.Default().Optimization
			opts.ProbeTimeoutMs = 150
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if kind == "cancelled" {
				cancel()
			}
			_, _, _, err := p.Sample(ctx, model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}, opts)
			if err == nil || Category(err) != kind || strings.Contains(err.Error(), "private-") {
				t.Fatalf("got category=%s err=%v", Category(err), err)
			}
		})
	}
}

func TestProbeKeepsFailedSamplesForPassingAndFailedEndpoints(t *testing.T) {
	var calls atomic.Int32
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1)%3 == 2 {
			w.WriteHeader(503)
			return
		}
		_, _ = io.WriteString(w, "ip=192.0.2.9\ncolo=HKG\n")
	}))
	defer fixture.Close()
	p := Prober{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", fixture.Listener.Addr().String())
	}}
	opts := config.Default().Optimization
	for _, maxLoss := range []float64{0, 40} {
		opts.MaxLossPercent = maxLoss
		result, err := p.Probe(context.Background(), model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 80, Scheme: "http"}, opts)
		if (err == nil) != (maxLoss == 40) || result.Diagnostics.Attempts != 3 || result.Diagnostics.Failures["http_status"] != 1 || len(result.Samples) != 2 {
			t.Fatalf("maxLoss=%v: result=%+v err=%v", maxLoss, result, err)
		}
	}
}

func TestProbeCancellationRetainsAttempt(t *testing.T) {
	started := make(chan struct{})
	fixture := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { close(started); <-r.Context().Done() }))
	defer fixture.Close()
	p := Prober{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", fixture.Listener.Addr().String())
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { <-started; cancel() }()
	result, err := p.Probe(ctx, model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 80, Scheme: "http"}, config.Default().Optimization)
	if !errors.Is(err, context.Canceled) || result.Diagnostics.Attempts != 1 || result.Diagnostics.Failures["cancelled"] != 1 {
		t.Fatalf("cancel diagnostics=%+v err=%v", result.Diagnostics, err)
	}
}
