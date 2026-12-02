package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/liyw0205/edgepick/internal/config"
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
