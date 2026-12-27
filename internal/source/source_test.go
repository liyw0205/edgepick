package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestRelayDeclaredPortsAndNormalization(t *testing.T) {
	p := config.Default().Profiles["relay"]
	p.Family = "dual"
	data := []byte(`{"generated_at":"2026-12-01","list":{"ips":99},"data":[{"ip":"192.0.2.1","port":[443],"meta":{"clientIp":"192.0.2.99","country":"HK"}},{"ip":"::ffff:192.0.2.1","port":[443,8443]},{"ip":"2001:db8::1","port":[8443]},{"ip":"999.0.0.1","port":[443]},{"ip":"192.0.2.2","port":[80]},{"ip":"192.0.2.3","port":[65536]}]}`)
	parsed, err := Parse(data, config.Source{ID: "relay", Kind: "relay-json"}, p, 50, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Candidates) != 3 || len(parsed.Diagnostics) != 2 {
		t.Fatalf("unexpected counts: %+v", parsed)
	}
	if parsed.Candidates[0].IP.String() != "192.0.2.1" || parsed.Candidates[0].Port != 443 {
		t.Fatal("parsed metadata as endpoint")
	}
	p.HTTPSPorts = []int{443}
	parsed, err = Parse(data, config.Source{ID: "relay", Kind: "relay-json"}, p, 50, 1)
	if err != nil || len(parsed.Candidates) != 1 {
		t.Fatalf("port filtering failed: %+v %v", parsed, err)
	}
}
func TestTextCSVAndBoundedSampling(t *testing.T) {
	p := config.Default().Profiles["relay"]
	p.Family = "dual"
	text := "192.0.2.1:443#quoted name\n[2001:db8::1]:8443\nhttps://[2001:db8::2]:443/ws\n300.1.1.1:443\n192.0.2.1:443\n"
	parsed, err := Parse([]byte(text), config.Source{ID: "text", Kind: "text"}, p, 50, 42)
	if err != nil || len(parsed.Candidates) != 3 || len(parsed.Diagnostics) != 1 {
		t.Fatalf("text: %+v %v", parsed, err)
	}
	parsed, err = Parse([]byte("ip,port,scheme,remark\n2001:db8::1,443,https,hello\n192.0.2.1,8443,https,\n192.0.2.2,abc,https,\n"), config.Source{ID: "csv", Kind: "csv"}, p, 50, 42)
	if err != nil || len(parsed.Candidates) != 2 || len(parsed.Diagnostics) != 1 {
		t.Fatalf("CSV: %+v %v", parsed, err)
	}
	prefixes := []netip.Prefix{netip.MustParsePrefix("::/0"), netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.0.2.0/25")}
	one := SamplePrefixes(prefixes, "dual", 100, 42)
	two := SamplePrefixes(prefixes, "dual", 100, 42)
	if len(one) != 101 || !reflect.DeepEqual(one, two) {
		t.Fatal("sampling unbounded or nondeterministic")
	}
	v4Count, v6Count := 0, 0
	for _, ip := range one {
		if ip.Is4() {
			v4Count++
		} else {
			v6Count++
		}
	}
	if v4Count != 1 || v6Count != 100 {
		t.Fatal("dual stack quotas must be per family")
	}
	if v4 := SamplePrefixes([]netip.Prefix{netip.MustParsePrefix("192.0.2.7/32")}, "ipv4", 8192, 1); len(v4) != 1 || v4[0].String() != "192.0.2.7" {
		t.Fatal("small prefix failed")
	}
}

func TestSampleCandidatesUsesIndependentRandomSourceCap(t *testing.T) {
	input := make([]model.Candidate, 10000)
	for i := range input {
		input[i] = model.Candidate{IP: netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)})}
	}
	one := SampleCandidates(input, 5000, 99)
	two := SampleCandidates(input, 5000, 99)
	if len(one) != 5000 || !reflect.DeepEqual(one, two) {
		t.Fatalf("source sample limit or seed determinism failed: %d", len(one))
	}
	if got := SampleCandidates(input[:10], 5000, 99); len(got) != 10 {
		t.Fatalf("small source was unexpectedly truncated: %d", len(got))
	}
	other := SampleCandidates(input, 5000, 100)
	if reflect.DeepEqual(one, other) {
		t.Fatal("different job seeds produced the same sample")
	}
}
func TestFetchCacheAndFailurePreservation(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var fail atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("ETag", `"one"`)
		_, _ = w.Write([]byte("192.0.2.1:443\n"))
	}))
	defer server.Close()
	f := Fetcher{Store: s, Client: server.Client()}
	src := config.Source{ID: "test", Kind: "text", URL: server.URL}
	p := config.Default().Profiles["relay"]
	parsed, warning, err := f.Load(context.Background(), src, p, 50, 1)
	if err != nil || warning != "" || len(parsed.Candidates) != 1 {
		t.Fatalf("initial fetch: %v %s", err, warning)
	}
	fail.Store(true)
	parsed, warning, err = f.Load(context.Background(), src, p, 50, 1)
	if err != nil || warning == "" || len(parsed.Candidates) != 1 {
		t.Fatalf("cache fallback: %v %s", err, warning)
	}
	src.URL += "/changed"
	if _, _, err = f.Load(context.Background(), src, p, 50, 1); err == nil {
		t.Fatal("cache leaked across changed source URL")
	}
}

func cachePath(s config.Source) string {
	sum := sha256.Sum256([]byte(s.ID + "\x00" + s.URL))
	return "sources/" + hex.EncodeToString(sum[:]) + ".json"
}

func TestFetch304RetainsETagAndSeparatesContentAgeFromValidation(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request := requests.Add(1)
		if request == 1 {
			w.Header().Set("ETag", `"stable"`)
			_, _ = w.Write([]byte("192.0.2.1:443\n"))
			return
		}
		if r.Header.Get("If-None-Match") != `"stable"` {
			t.Errorf("request %d lost ETag: %q", request, r.Header.Get("If-None-Match"))
		}
		w.WriteHeader(http.StatusNotModified)
	}))
	defer server.Close()
	f := Fetcher{Store: s, Client: server.Client()}
	src := config.Source{ID: "etag", Name: "etag fixture", Kind: "text", URL: server.URL}
	p := config.Default().Profiles["relay"]
	first, _, err := f.LoadWithPolicy(context.Background(), src, p, 50, 1, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var cached Cache
	if err = s.ReadJSON(cachePath(src), &cached); err != nil {
		t.Fatal(err)
	}
	fetchedAt := cached.FetchedAt
	second, _, err := f.LoadWithPolicy(context.Background(), src, p, 50, 1, time.Hour)
	if err != nil || second.Report.Status != "not_modified" || !second.Report.CacheUsed {
		t.Fatalf("304 report: %+v err=%v", second.Report, err)
	}
	if err = s.ReadJSON(cachePath(src), &cached); err != nil {
		t.Fatal(err)
	}
	if cached.ETag != `"stable"` || !cached.FetchedAt.Equal(fetchedAt) || cached.ValidatedAt.IsZero() {
		t.Fatalf("304 changed content age or dropped validator: %+v", cached)
	}
	third, _, err := f.LoadWithPolicy(context.Background(), src, p, 50, 1, time.Hour)
	if err != nil || third.Report.Status != "not_modified" || requests.Load() != 3 {
		t.Fatalf("second 304 failed: report=%+v requests=%d err=%v", third.Report, requests.Load(), err)
	}
	if len(first.Candidates) != 1 || len(second.Candidates) != 1 {
		t.Fatal("304 did not re-use validated content")
	}
}

func TestFetchInvalidResponseUsesFreshCacheButNoMatchDoesNot(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var response atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		switch response.Load() {
		case 0:
			_, _ = w.Write([]byte(`{"generated_at":"2026-12-07T10:00:00Z","data":[{"ip":"192.0.2.1","port":[443]}]}`))
		case 1:
			_, _ = w.Write([]byte(`{"data":`))
		default:
			_, _ = w.Write([]byte(`{"data":[{"ip":"192.0.2.2","port":[443]}]}`))
		}
	}))
	defer server.Close()
	f := Fetcher{Store: s, Client: server.Client()}
	src := config.Source{ID: "relay", Name: "fixture", Kind: "relay-json", URL: server.URL}
	p := config.Default().Profiles["relay"]
	initial, _, err := f.LoadWithPolicy(context.Background(), src, p, 50, 1, time.Hour)
	if err != nil || len(initial.Candidates) != 1 {
		t.Fatalf("initial response: %+v %v", initial, err)
	}
	response.Store(1)
	fallback, warning, err := f.LoadWithPolicy(context.Background(), src, p, 50, 1, time.Hour)
	if err != nil || warning == "" || len(fallback.Candidates) != 1 || fallback.Report.Status != "cache_invalid_response" || !fallback.Report.CacheUsed {
		t.Fatalf("invalid response fallback: parsed=%+v warning=%q err=%v", fallback, warning, err)
	}
	if fallback.Report.DeclaredAt == nil || !fallback.Report.FetchedAt.Equal(*initial.Report.FetchedAt) {
		t.Fatalf("cached provenance missing: %+v", fallback.Report)
	}
	encoded := fmt.Sprint(fallback.Report)
	if strings.Contains(encoded, server.URL) {
		t.Fatal("source report contains URL")
	}
	response.Store(2)
	p.Family = "ipv6"
	noMatch, _, err := f.LoadWithPolicy(context.Background(), src, p, 50, 1, time.Hour)
	if err == nil || len(noMatch.Candidates) != 0 || noMatch.Report.Status != "no_matching_candidates" || noMatch.Report.CacheUsed {
		t.Fatalf("valid response with no matches used stale cache: parsed=%+v err=%v", noMatch, err)
	}
}

func TestFetchCacheAgePolicy(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var fail atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("192.0.2.9:443\n"))
	}))
	defer server.Close()
	f := Fetcher{Store: s, Client: server.Client()}
	src := config.Source{ID: "age", Kind: "text", URL: server.URL}
	p := config.Default().Profiles["relay"]
	if _, _, err = f.LoadWithPolicy(context.Background(), src, p, 50, 1, time.Hour); err != nil {
		t.Fatal(err)
	}
	fail.Store(true)
	fresh, warning, err := f.LoadWithPolicy(context.Background(), src, p, 50, 1, time.Hour)
	if err != nil || warning == "" || !fresh.Report.CacheUsed {
		t.Fatalf("fresh cache was not used: %+v err=%v", fresh.Report, err)
	}
	var cached Cache
	if err = s.ReadJSON(cachePath(src), &cached); err != nil {
		t.Fatal(err)
	}
	cached.FetchedAt = time.Now().Add(-2 * time.Hour)
	if err = s.WriteJSON(cachePath(src), cached); err != nil {
		t.Fatal(err)
	}
	stale, _, err := f.LoadWithPolicy(context.Background(), src, p, 50, 1, time.Hour)
	if err == nil || stale.Report.Status != "failed" || stale.Report.FailureCategory != "cache_expired" || stale.Report.CacheUsed {
		t.Fatalf("expired cache used: %+v err=%v", stale.Report, err)
	}
}
