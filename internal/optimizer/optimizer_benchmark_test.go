package optimizer

import (
	"context"
	"fmt"
	"net/netip"
	"testing"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
)

var benchmarkResults []model.Result

func benchmarkCandidates(n int) []model.Candidate {
	candidates := make([]model.Candidate, n)
	for i := range candidates {
		// 198.18.0.0/15 is reserved for benchmarking; no network is used.
		v := uint32(i)
		ip := netip.AddrFrom4([4]byte{198, 18, byte(v >> 8), byte(v)})
		candidates[i] = model.Candidate{
			IP: ip, Port: 443, Scheme: "https",
			SourceIDs: []string{"synthetic-a", "synthetic-b"},
		}
	}
	return candidates
}

func benchmarkResult(c model.Candidate) model.Result {
	return model.Result{
		Candidate: c,
		Samples: []model.Sample{{TCPMs: 10, TTFBMs: 20, TotalMs: 30}},
		SuccessCount: 1, TCPMeanMs: float64(c.IP.As4()[3]) + 1,
		TTFBMeanMs: 20, TotalMeanMs: 30, Colo: "NRT",
		Diagnostics: &model.SampleDiagnostics{Attempts: 1, Failures: map[string]int{}},
	}
}

func BenchmarkRunSyntheticCandidates(b *testing.B) {
	for _, size := range []int{1000, 5000, 10000} {
		b.Run(fmt.Sprintf("candidates_%d", size), func(b *testing.B) {
			candidates := benchmarkCandidates(size)
			options := config.Optimization{Workers: 2, SortMetric: "tcpMeanMs"}
			probe := func(_ context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
				return benchmarkResult(c), nil
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				results, err := Run(context.Background(), candidates, options, probe, nil)
				if err != nil {
					b.Fatal(err)
				}
				benchmarkResults = results
			}
		})
		b.Run(fmt.Sprintf("rank_%d", size), func(b *testing.B) {
			results := make([]model.Result, size)
			for i, c := range benchmarkCandidates(size) {
				results[i] = benchmarkResult(c)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				benchmarkResults = Rank(results, "tcpMeanMs", 100, 10)
			}
		})
	}
}
