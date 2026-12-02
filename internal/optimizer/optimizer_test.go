package optimizer

import (
	"context"
	"errors"
	"net/netip"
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
	ranked := Rank(append(results, model.Result{Candidate: results[0].Candidate, TCPMeanMs: 100}), "tcpMeanMs", 50)
	if len(ranked) != 50 || ranked[0].TCPMeanMs != 1 {
		t.Fatal("TopN or duplicate selection failed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = Run(ctx, candidates, options, probe, nil); !errors.Is(err, context.Canceled) {
		t.Fatal("cancel not propagated")
	}
}
