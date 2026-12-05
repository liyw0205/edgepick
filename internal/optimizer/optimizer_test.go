package optimizer

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
)

func TestBoundedConcurrencyRankingAndCancellation(t *testing.T) {
	options := config.Default().Optimization
	options.Workers = 3
	var active, peak atomic.Int32
	var candidates []model.Candidate
	for i := 0; i < 60; i++ {
		candidates = append(candidates, model.Candidate{IP: netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)}), Port: 443, Scheme: "https"})
	}
	probe := func(ctx context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
		n := active.Add(1)
		for p := peak.Load(); n > p; p = peak.Load() {
			if peak.CompareAndSwap(p, n) {
				break
			}
		}
		defer active.Add(-1)
		select {
		case <-ctx.Done():
			return model.Result{}, ctx.Err()
		case <-time.After(time.Millisecond):
		}
		return model.Result{Candidate: c, TCPMeanMs: float64(61 - int(c.IP.As4()[3])), TraceVerified: true}, nil
	}
	results, err := Run(context.Background(), candidates, options, probe, nil)
	if err != nil || len(results) != 60 || peak.Load() > 3 {
		t.Fatalf("pool: %d %d %v", len(results), peak.Load(), err)
	}
	ranked := Rank(append(results, model.Result{Candidate: results[0].Candidate, TCPMeanMs: 100}), "tcpMeanMs", 50, 0)
	if len(ranked) != 50 || ranked[0].TCPMeanMs != 1 {
		t.Fatal("TopN or duplicate selection failed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = Run(ctx, candidates, options, probe, nil); !errors.Is(err, context.Canceled) {
		t.Fatal("cancel not propagated")
	}
}

func TestRegionQuotaBeforeGlobalLimit(t *testing.T) {
	var results []model.Result
	for i := 1; i <= 60; i++ {
		colo := "HKG"
		if i > 40 {
			colo = "NRT"
		}
		if i > 50 {
			colo = "HND"
		}
		results = append(results, model.Result{Candidate: model.Candidate{IP: netip.AddrFrom4([4]byte{192, 0, 2, byte(i)}), Port: 443, Scheme: "https"}, TCPMeanMs: float64(i), Colo: colo})
	}
	for _, tc := range []struct{ quota, limit, want int }{{0, 50, 50}, {5, 50, 10}, {10, 50, 20}, {5, 7, 7}, {100, 50, 50}, {5, 0, 10}} {
		ranked := Rank(results, "tcpMeanMs", tc.limit, tc.quota)
		if len(ranked) != tc.want {
			t.Fatalf("quota=%d limit=%d: got %d want %d", tc.quota, tc.limit, len(ranked), tc.want)
		}
		if tc.quota == 5 && (ranked[0].TCPMeanMs != 1 || ranked[4].TCPMeanMs != 5 || ranked[5].TCPMeanMs != 41) {
			t.Fatalf("quota did not preserve fastest endpoints or fill from slower regions: %+v", ranked)
		}
	}
	if results[59].TCPMeanMs != 60 {
		t.Fatal("ranking mutated input")
	}
}

func TestRegionQuotaDedupAliasesUnknownAndMetrics(t *testing.T) {
	result := func(ip, colo string, tcp, ttfb, total float64) model.Result {
		return model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr(ip), Port: 443, Scheme: "https"}, TCPMeanMs: tcp, TTFBMeanMs: ttfb, TotalMeanMs: total, Colo: colo}
	}
	results := []model.Result{
		result("192.0.2.1", "NRT", 1, 4, 4),
		result("192.0.2.1", "NRT", 2, 5, 5),
		result("2001:db8::1", " hnd ", 3, 1, 3),
		result("192.0.2.2", "KIX", 4, 2, 1),
		result("192.0.2.3", "", 5, 3, 2),
		result("192.0.2.4", "ZZZ", 6, 6, 6),
	}
	for _, tc := range []struct {
		metric string
		want   []string
	}{
		{"tcpMeanMs", []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"}},
		{"ttfbMeanMs", []string{"2001:db8::1", "192.0.2.2", "192.0.2.3"}},
		{"totalMeanMs", []string{"192.0.2.2", "192.0.2.3", "2001:db8::1"}},
	} {
		var got []string
		for _, r := range Rank(results, tc.metric, 50, 1) {
			got = append(got, r.IP.String())
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: got %v want %v", tc.metric, got, tc.want)
		}
	}
	// Duplicate ports must not consume an additional slot in a region.
	results[1].Port = 8443
	got := Rank(results, "tcpMeanMs", 50, 2)
	if len(got) != 5 || got[1].IP.String() != "2001:db8::1" {
		t.Fatalf("duplicate counted against region quota: %+v", got)
	}
}

func TestRetiredProxyMetricUsesTCPForHistoricalResults(t *testing.T) {
	fastTCP := model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}, TCPMeanMs: 1, ProxyMeanMs: 120}
	fastProxy := model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.2"), Port: 443, Scheme: "https"}, TCPMeanMs: 40, ProxyMeanMs: 30}
	legacy := model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.3"), Port: 443, Scheme: "https"}, TCPMeanMs: 50}
	if got := Rank([]model.Result{fastTCP, fastProxy}, "proxyMeanMs", 0, 0); got[0].IP.String() != "192.0.2.1" {
		t.Fatalf("retired proxy metric did not use TCP ranking: %+v", got)
	}
	if Metric(legacy, "proxyMeanMs") != legacy.TCPMeanMs {
		t.Fatal("legacy results without proxy RTT did not fall back to TCP")
	}
}
