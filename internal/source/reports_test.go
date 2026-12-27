package source

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestZonedEndpointsAreDiagnosedWithoutPanicking(t *testing.T) {
	for _, tc := range []struct{ kind, content string }{
		{"text", "fe80::1%eth0"}, {"text", "[fe80::1%eth0]:443"},
		{"text", "https://[fe80::1%25eth0]:443/ws"},
		{"csv", "ip,port\nfe80::1%eth0,443"},
		{"relay-json", `{"data":[{"ip":"fe80::1%eth0","port":[443]}]}`},
	} {
		t.Run(tc.kind+"/"+tc.content, func(t *testing.T) {
			for _, family := range []string{"ipv4", "ipv6", "dual"} {
				p := config.Default().Profiles["relay"]
				p.Family = family
				parsed, err := Parse([]byte(tc.content), config.Source{ID: "fixture", Kind: tc.kind}, p, 10, 1)
				if !errors.Is(err, ErrInvalidResponse) || len(parsed.Candidates) != 0 || len(parsed.Diagnostics) != 1 {
					t.Fatalf("%s: parsed=%+v err=%v", family, parsed, err)
				}
			}
		})
	}
}

func TestReportWriteFailureMatchesReturnedError(t *testing.T) {
	for _, remote := range []bool{false, true} {
		s, err := store.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		if err = s.Write("sources/reports", []byte("blocked")); err != nil {
			t.Fatal(err)
		}
		fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("192.0.2.1:443\n"))
		}))
		t.Cleanup(fixture.Close)
		src := config.Source{ID: "fixture", Kind: "text", Content: "192.0.2.1:443"}
		if remote {
			src.URL, src.Content = fixture.URL, ""
		}
		f := Fetcher{Store: s, Client: fixture.Client()}
		parsed, _, err := f.Load(context.Background(), src, config.Default().Profiles["relay"], 10, 1)
		if err == nil || parsed.Report.Status != "report_write_failed" || parsed.Report.FailureCategory != "storage" || parsed.Report.Message != err.Error() || parsed.Report.CandidateCount != 1 {
			t.Fatalf("remote=%v: report=%+v err=%v", remote, parsed.Report, err)
		}
	}
}

func Test304WithoutMatchingCandidatesOrCache(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotModified) }))
	defer fixture.Close()
	f := Fetcher{Store: s, Client: fixture.Client()}
	src := config.Source{ID: "fixture", Kind: "text", URL: fixture.URL}
	p := config.Default().Profiles["relay"]
	parsed, _, err := f.Load(context.Background(), src, p, 10, 1)
	if err == nil || parsed.Report.FailureCategory != "source_response" || parsed.Report.CacheUsed {
		t.Fatalf("304 without cache: %+v %v", parsed.Report, err)
	}
	if err = s.WriteJSON(cachePath(src), Cache{URL: src.URL, ETag: `"one"`, FetchedAt: time.Now().Add(-2 * time.Hour), Content: []byte("192.0.2.1:80")}); err != nil {
		t.Fatal(err)
	}
	parsed, _, err = f.LoadWithPolicy(context.Background(), src, p, 10, 1, time.Hour)
	if err == nil || parsed.Report.Status != "no_matching_candidates" || parsed.Report.CandidateCount != 0 || !parsed.Report.CacheUsed {
		t.Fatalf("304 no match: %+v %v", parsed.Report, err)
	}
	p.HTTPPorts = []int{80}
	parsed, _, err = f.LoadWithPolicy(context.Background(), src, p, 10, 1, time.Hour)
	if err != nil || parsed.Report.Status != "not_modified" || parsed.Report.CacheAgeSeconds == nil || *parsed.Report.CacheAgeSeconds < 7200 {
		t.Fatalf("online 304 lost content age: %+v %v", parsed.Report, err)
	}
}

func TestInvalidResponseDoesNotUseExpiredOrUndatedCache(t *testing.T) {
	for _, fetched := range []time.Time{{}, time.Now().Add(-2 * time.Hour)} {
		s, err := store.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("not-json")) }))
		t.Cleanup(fixture.Close)
		src := config.Source{ID: "fixture", Kind: "relay-json", URL: fixture.URL}
		if err = s.WriteJSON(cachePath(src), Cache{URL: src.URL, FetchedAt: fetched, Content: []byte(`{"data":[{"ip":"192.0.2.1","port":[443]}]}`)}); err != nil {
			t.Fatal(err)
		}
		parsed, _, err := (Fetcher{Store: s, Client: fixture.Client()}).LoadWithPolicy(context.Background(), src, config.Default().Profiles["relay"], 10, 1, time.Hour)
		if err == nil || parsed.Report.CacheUsed || len(parsed.Candidates) != 0 {
			t.Fatalf("used stale cache: %+v %v", parsed.Report, err)
		}
	}
}

type failingTransport struct{}

func (failingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return nil, errors.New("transport failed: " + r.URL.String())
}

func TestSourceCancellationAndTransportErrorsAreSafe(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	src := config.Source{ID: "fixture", Kind: "text", URL: "https://user:private-password@fixture.invalid/ips?token=private-token"}
	f := Fetcher{Store: s, Client: &http.Client{Transport: failingTransport{}}}
	p := config.Default().Profiles["relay"]
	parsed, _, err := f.Load(context.Background(), src, p, 10, 1)
	if err == nil {
		t.Fatal("failed request succeeded")
	}
	encoded, _ := json.Marshal(parsed.Report)
	if strings.Contains(string(encoded)+err.Error(), "private-") || parsed.Report.FailureCategory != "network" {
		t.Fatalf("unsafe report: %s %v", encoded, err)
	}
	if err = s.WriteJSON(cachePath(src), Cache{URL: src.URL, FetchedAt: time.Now(), Content: []byte("192.0.2.1:443")}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	parsed, _, err = f.Load(ctx, src, p, 10, 1)
	if !errors.Is(err, context.Canceled) || parsed.Report.Status != "cancelled" || parsed.Report.CacheUsed || len(parsed.Candidates) != 0 {
		t.Fatalf("cancel used cache: %+v %v", parsed.Report, err)
	}
	old, err := f.Report(src)
	if err != nil || old.Status != "cancelled" {
		t.Fatalf("report not persisted: %+v %v", old, err)
	}
	src.URL += "&changed=true"
	if _, err = f.Report(src); err == nil {
		t.Fatal("changed source inherited old report")
	}
}

func TestSourceFailureExplainsSafeNetworkCauses(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		want string
	}{
		{"dns", &net.DNSError{Err: "no such host", Name: "private.example"}, "source DNS lookup failed"},
		{"timeout", &url.Error{Op: "Get", URL: "https://user:secret@private.example", Err: context.DeadlineExceeded}, "source request timed out"},
		{"refused", errors.Join(errors.New("wrapped"), syscall.ECONNREFUSED), "source connection was refused"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, message := sourceFailure(test.err)
			if message != test.want || strings.Contains(message, "private") || strings.Contains(message, "secret") {
				t.Fatalf("message=%q, want %q", message, test.want)
			}
		})
	}
}
