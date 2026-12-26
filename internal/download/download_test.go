package download

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
)

func rows(n int) []model.Result {
	out := make([]model.Result, n)
	for i := range out {
		out[i] = model.Result{Candidate: model.Candidate{IP: netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)}), Port: 443, Scheme: "http"}, TCPMeanMs: float64(i + 1)}
	}
	return out
}

func fixtureTester(server *httptest.Server) Tester {
	return Tester{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}}
}

func preflight(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Range") == "" {
		return false
	}
	_, _ = w.Write(make([]byte, 1024))
	return true
}

func TestDisabledDownloadDoesNoIO(t *testing.T) {
	tester := Tester{DialContext: func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("disabled download connected")
		return nil, nil
	}}
	input := rows(2)
	got, report, err := tester.Run(context.Background(), input, config.DownloadOptions{}, nil)
	if err != nil || report != nil || len(got) != 2 || got[0].Download != nil {
		t.Fatal("disabled download changed results")
	}
}

func TestBuiltinDoesNotDependOnRejected16MiBFile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("bytes") == "16777216" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write(make([]byte, 2048))
	}))
	defer server.Close()
	got, report, err := fixtureTester(server).Run(context.Background(), rows(1), config.DownloadOptions{Enabled: true}, nil)
	if err != nil || len(got) != 1 || report.Passed != 1 {
		t.Fatalf("built-in file rejected: %+v %v", report, err)
	}
}

func TestBuiltinRejectedFileFallbackIsBoundedAndVisible(t *testing.T) {
	for _, status := range []int{403, 404, 503, 429} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.URL.Query().Get("bytes") != "1000000" {
					w.WriteHeader(status)
					return
				}
				_, _ = w.Write(make([]byte, 4096))
			}))
			defer server.Close()
			tester := fixtureTester(server)
			dial := tester.DialContext
			tester.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				if address == "speed.cloudflare.com:443" {
					return nil, errors.New("fixture DNS route unavailable")
				}
				return dial(ctx, network, address)
			}
			got, report, err := tester.Run(context.Background(), rows(1), config.DownloadOptions{Enabled: true, BuiltinSizeMB: 50}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if status == 429 {
				if len(got) != 0 || requests.Load() != 1 || report.Items[0].FallbackHTTPStatus != 0 {
					t.Fatalf("retried rate limit: %+v", report)
				}
			} else if len(got) != 1 || requests.Load() != 2 || got[0].Download.FallbackHTTPStatus != status || got[0].Download.FileSizeMB != 1 || report.Bytes != 4096 {
				t.Fatalf("fallback evidence: %+v", report)
			}
		})
	}
}

func TestBuiltinPreflightUsesSmallGETWithoutRange(t *testing.T) {
	var preflights, candidates atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "speed.cloudflare.com" || r.TLS.ServerName != "speed.cloudflare.com" || r.Header.Get("Range") != "" {
			t.Errorf("invalid built-in request: %+v", r)
		}
		if r.URL.Query().Get("bytes") == "1024" {
			preflights.Add(1)
			_, _ = w.Write(make([]byte, 1024))
			return
		}
		if r.URL.Query().Get("bytes") != "5000000" {
			t.Errorf("wrong tier: %s", r.URL)
		}
		candidates.Add(1)
		_, _ = w.Write(make([]byte, 4096))
	}))
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"speed.cloudflare.com"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, public, private)
	if err != nil {
		t.Fatal(err)
	}
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: private}}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	defer server.Close()
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	tester := fixtureTester(server)
	tester.RootCAs = pool
	input := rows(1)
	input[0].Scheme = "https"
	got, report, err := tester.Run(context.Background(), input, config.DownloadOptions{Enabled: true, BuiltinSizeMB: 5}, nil)
	if err != nil || len(got) != 1 || report.Preflight.State != "passed" || report.Bytes != 5120 || preflights.Load() != 1 || candidates.Load() != 1 {
		t.Fatalf("built-in preflight: %+v %v", report, err)
	}
}

func TestDownloadReportsLiveProgressAndRejectsHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if preflight(w, r) {
			return
		}
		time.Sleep(400 * time.Millisecond)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html>not a download</html>"))
	}))
	defer server.Close()
	var initial, heartbeat bool
	_, report, err := fixtureTester(server).Run(context.Background(), rows(1), config.DownloadOptions{Enabled: true, URL: server.URL}, func(r *model.DownloadReport) {
		if r.Stage == "preflight" && r.Preflight.State == "running" {
			initial = true
		}
		if r.Stage == "candidates" && len(r.Active) == 1 && r.ElapsedMs >= 200 {
			heartbeat = true
		}
	})
	if err != nil || !initial || !heartbeat || report.Items[0].Category != "html_response" || report.Stage != "done" {
		t.Fatalf("live report/HTML: %+v %v", report, err)
	}
}

func TestHTTPSIdentityHostSNIAndFixedIPv6Endpoint(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Host != "example.com" || r.TLS.ServerName != "example.com" || r.Header.Get("Accept-Encoding") != "identity" {
			t.Errorf("unexpected request host/SNI/encoding: %s %+v", r.Host, r.Header)
		}
		if preflight(w, r) {
			return
		}
		_, _ = w.Write([]byte("short response"))
	}))
	defer server.Close()
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	var mu sync.Mutex
	var addresses []string
	tester := Tester{RootCAs: pool, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		mu.Lock()
		addresses = append(addresses, address)
		mu.Unlock()
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}}
	input := rows(1)
	input[0].IP = netip.MustParseAddr("2001:db8::123")
	input[0].Scheme = "https"
	input[0].Port = 8443
	got, report, err := tester.Run(context.Background(), input, config.DownloadOptions{Enabled: true, URL: "https://example.com/file?secret=value"}, nil)
	if err != nil || len(got) != 1 || report.Passed != 1 || got[0].Download.Bytes != 14 || got[0].Download.MiBps <= 0 || report.Bytes != 1038 || requests.Load() != 2 {
		t.Fatalf("measurement: %+v %+v %v", got, report, err)
	}
	mu.Lock()
	if len(addresses) != 2 || addresses[0] != "example.com:443" || addresses[1] != "[2001:db8::123]:8443" {
		t.Fatalf("escaped endpoint: %v", addresses)
	}
	mu.Unlock()
	// Both the preflight and the candidate must reject an untrusted certificate.
	tester.RootCAs = nil
	_, report, err = tester.Run(context.Background(), input, config.DownloadOptions{Enabled: true, URL: "https://example.com/file"}, nil)
	if err != nil || report.StopReason != "no_endpoint_passed" || report.Failed != 1 || len(report.Items) != 1 || report.Items[0].Category != "tls" || report.Preflight.Category != "tls" {
		t.Fatalf("certificate validation bypassed: %+v %v", report, err)
	}
}

func TestSharedByteBudgetKeepsUntested(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if preflight(w, r) {
			return
		}
		w.WriteHeader(200)
		chunk := make([]byte, 32<<10)
		for {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
	}))
	defer server.Close()
	for _, workers := range []int{1, 4} {
		got, report, err := fixtureTester(server).Run(context.Background(), rows(12), config.DownloadOptions{Enabled: true, URL: server.URL, Workers: workers, TotalMiB: 1, MaxMiB: 2, MaxCandidates: 8}, func(r *model.DownloadReport) {
			r.Passed = 999
			if len(r.Items) > 0 {
				r.Items[0].State = "corrupt"
			}
		})
		if err != nil || report.Bytes != mib || report.StopReason != "byte_budget" || len(report.Items) > 8 || report.Passed+report.Failed+report.NotTested+report.Cancelled != 12 {
			t.Fatalf("workers=%d budget: %+v %v", workers, report, err)
		}
		if len(got) != 12 || report.NotTested < 4 || report.Passed+report.NotTested != len(got) {
			t.Fatalf("byte_budget: retained=%d passed=%d untested=%d", len(got), report.Passed, report.NotTested)
		}
		var total int64 = report.Preflight.Bytes
		for _, item := range report.Items {
			total += item.Bytes
			if item.State == "corrupt" {
				t.Fatal("progress mutated report")
			}
		}
		if total != report.Bytes {
			t.Fatalf("bytes=%d sum=%d", report.Bytes, total)
		}
	}
}

func TestCandidateLimitKeepsUntestedAfterMeasured(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer server.Close()
	input := rows(10)
	input[9].Colo = "FRA" // Regional sampling picks the slowest endpoint second.
	got, report, err := fixtureTester(server).Run(context.Background(), input, config.DownloadOptions{Enabled: true, URL: server.URL, MaxCandidates: 2}, nil)
	if err != nil || len(got) != 10 || report.Passed != 2 || report.Failed != 0 || report.NotTested != 8 || report.StopReason != "candidate_limit" {
		t.Fatalf("candidate cap: retained=%d passed=%d failed=%d untested=%d err=%v", len(got), report.Passed, report.Failed, report.NotTested, err)
	}
	for i, n := range []int{0, 9, 1, 2, 3, 4, 5, 6, 7, 8} {
		if got[i].Key() != input[n].Key() || (got[i].Download != nil) != (i < 2) || i < 2 && got[i].Download.State != "passed" {
			t.Fatalf("incorrect endpoint or measurement at %d", i)
		}
	}
}

func TestMinimumRateOnlyFiltersMeasuredEndpoints(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !preflight(w, r) {
			time.Sleep(20 * time.Millisecond)
			_, _ = w.Write([]byte("slow"))
		}
	}))
	defer server.Close()
	input := rows(3)
	for _, minimum := range []float64{0, 1} {
		got, report, err := fixtureTester(server).Run(context.Background(), input, config.DownloadOptions{Enabled: true, URL: server.URL, MaxCandidates: 1, MinMiBps: minimum}, nil)
		if err != nil || report.NotTested != 2 || report.StopReason != "candidate_limit" {
			t.Fatalf("minimum=%v: %v", minimum, err)
		}
		if minimum == 0 {
			if len(got) != 3 || got[0].Download == nil || report.Passed != 1 {
				t.Fatal("default threshold removed a slow measurement")
			}
		} else if len(got) != 2 || report.Failed != 1 || report.Items[0].Category != "below_minimum" || got[0].Key() != input[1].Key() || got[1].Key() != input[2].Key() {
			t.Fatal("expected only the two untested endpoints")
		}
	}
}

func TestResponseFailuresAndMinimumRate(t *testing.T) {
	for _, tc := range []struct {
		name     string
		handle   func(http.ResponseWriter, *http.Request)
		category string
		minimum  float64
	}{
		{"redirect", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://invalid.example/redirect", 302)
		}, "http_status", 0},
		{"compressed", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write([]byte("not throughput"))
		}, "compressed_response", 0},
		{"truncated", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "1024")
			_, _ = w.Write([]byte("short"))
		}, "response_body", 0},
		{"empty", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }, "empty_response", 0},
		{"slow_first_byte", func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(time.Second):
			}
		}, "request_timeout", 0},
		{"below_minimum", func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(20 * time.Millisecond)
			_, _ = w.Write([]byte("slow"))
		}, "below_minimum", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if preflight(w, r) {
					return
				}
				tc.handle(w, r)
			}))
			defer server.Close()
			got, report, err := fixtureTester(server).Run(context.Background(), rows(1), config.DownloadOptions{Enabled: true, URL: server.URL, TimeoutMs: 100, MinMiBps: tc.minimum}, nil)
			if err != nil || len(got) != 0 || report.Failed != 1 || report.Items[0].Category != tc.category {
				t.Fatalf("failure: %+v %v", report, err)
			}
		})
	}
}

func TestEndpointWindowAndTotalDeadline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if preflight(w, r) {
			return
		}
		for {
			_, err := w.Write(make([]byte, 1024))
			if err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}))
	defer server.Close()
	got, report, err := fixtureTester(server).Run(context.Background(), rows(2), config.DownloadOptions{Enabled: true, URL: server.URL, TimeoutMs: 100}, nil)
	if err != nil || len(got) != 2 || got[0].Download.StopReason != "time_limit" || got[0].Download.Bytes < 1024 || report.Passed != 2 {
		t.Fatalf("sample window: %+v %v", report, err)
	}
	started := time.Now()
	got, report, err = fixtureTester(server).Run(context.Background(), rows(5), config.DownloadOptions{Enabled: true, URL: server.URL, TimeoutMs: 3000, TotalTimeoutSeconds: 1, Workers: 2}, nil)
	if err != nil || len(got) != 5 || report.StopReason != "time_budget" || time.Since(started) > 2*time.Second || report.NotTested != 5 || report.Cancelled != 0 {
		t.Fatalf("task deadline: retained=%d untested=%d stop=%s err=%v", len(got), report.NotTested, report.StopReason, err)
	}
	for _, r := range got {
		if r.Download != nil {
			t.Fatal("incomplete sample recorded as measured")
		}
	}
}

func TestRateLimitAndSourcePreflight(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if preflight(w, r) {
			return
		}
		calls.Add(1)
		w.WriteHeader(429)
	}))
	defer server.Close()
	_, report, err := fixtureTester(server).Run(context.Background(), rows(10), config.DownloadOptions{Enabled: true, URL: server.URL}, nil)
	if err != nil || calls.Load() != 3 || report.StopReason != "rate_limited" || report.Failed != 3 || report.NotTested != 7 {
		t.Fatalf("rate limit: %+v calls=%d %v", report, calls.Load(), err)
	}
	server2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer server2.Close()
	_, report, err = fixtureTester(server2).Run(context.Background(), rows(10), config.DownloadOptions{Enabled: true, URL: server2.URL}, nil)
	if err != nil || report.StopReason != "no_endpoint_passed" || report.Failed != 10 || report.NotTested != 0 || len(report.Items) != 10 || report.Preflight.HTTPStatus != 503 || report.Items[0].HTTPStatus != 503 {
		t.Fatalf("preflight: %+v %v", report, err)
	}
}

func TestCandidateMeasurementContinuesWhenSourcePreflightFails(t *testing.T) {
	for _, status := range []int{0, 403, 416} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Host != "example.com" || r.TLS.ServerName != "example.com" || r.URL.RequestURI() != "/file?token=private" {
					t.Errorf("source identity changed: %s %s %s", r.Host, r.TLS.ServerName, r.URL.RequestURI())
				}
				if r.Header.Get("Range") != "" {
					w.WriteHeader(status)
					return
				}
				_, _ = w.Write([]byte("candidate response"))
			}))
			defer server.Close()
			pool := x509.NewCertPool()
			pool.AddCert(server.Certificate())
			input := rows(1)
			input[0].IP = netip.MustParseAddr("2001:db8::123")
			input[0].Port, input[0].Scheme = 8443, "https"
			var preflightAttempts, candidateAttempts atomic.Int32
			tester := Tester{RootCAs: pool, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				switch address {
				case "example.com:443":
					preflightAttempts.Add(1)
					if status == 0 {
						return nil, errors.New("source route unavailable")
					}
				case "[2001:db8::123]:8443":
					candidateAttempts.Add(1)
				default:
					t.Errorf("unexpected dial address: %s", address)
				}
				return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
			}}
			got, report, err := tester.Run(context.Background(), input, config.DownloadOptions{Enabled: true, URL: "https://example.com/file?token=private", MinMiBps: 0.000001}, nil)
			if err != nil || len(got) != 1 || report.Passed != 1 || report.Preflight.State != "failed" || report.Preflight.HTTPStatus != status || report.StopReason != "" || preflightAttempts.Load() != 1 || candidateAttempts.Load() != 1 || report.Bytes != 18 || got[0].Download.HTTPStatus != 200 {
				t.Fatalf("candidate fallback: got=%+v report=%+v err=%v", got, report, err)
			}
		})
	}
}

func TestBlankURLUsesBuiltInSource(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "speed.cloudflare.com" || r.URL.RequestURI() != "/__down?bytes=10000000" || r.Header.Get("Range") != "" {
			t.Errorf("unexpected built-in request: %s %s %+v", r.Host, r.URL.RequestURI(), r.Header)
		}
		_, _ = w.Write(make([]byte, 4096))
	}))
	defer server.Close()
	for _, raw := range []string{"", "  \t "} {
		var direct, candidates atomic.Int32
		tester := Tester{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if address == "speed.cloudflare.com:443" {
				direct.Add(1)
				return nil, errors.New("fixture route unavailable")
			}
			if address != rows(1)[0].Address() {
				t.Errorf("unexpected candidate address: %s", address)
			}
			candidates.Add(1)
			return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
		}}
		got, report, err := tester.Run(context.Background(), rows(1), config.DownloadOptions{Enabled: true, URL: raw}, nil)
		if err != nil || len(got) != 1 || direct.Load() != 1 || candidates.Load() != 1 || report.Preflight.State != "failed" || report.Passed != 1 || report.Bytes != 4096 {
			t.Fatalf("built-in fallback: report=%+v err=%v", report, err)
		}
	}
}

func TestPreflightStopsOnRateLimitCancellationAndTotalDeadline(t *testing.T) {
	for _, reason := range []string{"rate_limited", "cancelled", "time_budget"} {
		t.Run(reason, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if reason == "rate_limited" {
					w.WriteHeader(429)
					return
				}
				if reason == "cancelled" {
					cancel()
				}
				<-r.Context().Done()
			}))
			defer server.Close()
			var calls atomic.Int32
			tester := Tester{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				calls.Add(1)
				return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
			}}
			got, report, err := tester.Run(ctx, rows(2), config.DownloadOptions{Enabled: true, URL: server.URL, TotalTimeoutSeconds: 1}, nil)
			want := 2
			if reason == "cancelled" {
				want = 0
			}
			if len(got) != want || report.StopReason != reason || report.NotTested != 2 || len(report.Items) != 0 || calls.Load() != 1 || (reason == "cancelled") != errors.Is(err, context.Canceled) {
				t.Fatalf("preflight stop: %+v err=%v calls=%d", report, err, calls.Load())
			}
		})
	}
}

func TestCancellationDoesNotReturnQualifiedResults(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if preflight(w, r) {
			return
		}
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { <-started; cancel() }()
	got, report, err := fixtureTester(server).Run(ctx, rows(3), config.DownloadOptions{Enabled: true, URL: server.URL}, nil)
	if !errors.Is(err, context.Canceled) || len(got) != 0 || report.StopReason != "cancelled" || report.Cancelled != 1 || report.NotTested != 2 {
		t.Fatalf("cancel: %+v %v", report, err)
	}
	if strings.Contains(fmt.Sprint(report), server.URL) {
		t.Fatal("report leaked source URL")
	}
}
