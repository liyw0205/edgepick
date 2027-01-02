package optimizer

import (
	"math"
	"net/netip"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/model"
)

func histCandidate(s string) model.Candidate {
	return model.Candidate{IP: netip.MustParseAddr(s), Port: 443, Scheme: "https"}
}

func TestHistoryPoolBoundsAgeNamespaceAndMix(t *testing.T) {
	now := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	p := NewHistoryPool(2, time.Hour)
	p.Add("wifi", []model.Candidate{histCandidate("198.18.0.1"), histCandidate("198.18.0.2")}, now)
	p.Add("mobile", []model.Candidate{histCandidate("198.18.0.9")}, now)
	p.Add("wifi", []model.Candidate{histCandidate("198.18.0.3")}, now.Add(time.Minute))
	got := p.Candidates("wifi", now.Add(2*time.Minute))
	if len(got) != 2 || got[0].IP.String() != "198.18.0.2" || got[1].IP.String() != "198.18.0.3" {
		t.Fatalf("capacity/order: %#v", got)
	}
	if len(p.Candidates("mobile", now.Add(2*time.Minute))) != 1 {
		t.Fatal("namespace leaked")
	}
	if got := p.Candidates("wifi", now.Add(2*time.Hour)); len(got) != 0 {
		t.Fatalf("expired history retained: %v", got)
	}
	p.Add("wifi", []model.Candidate{histCandidate("198.18.0.4"), histCandidate("198.18.0.5")}, now)
	mixed := p.Mix("wifi", []model.Candidate{histCandidate("198.18.0.8")}, .5, now)
	if len(mixed) != 2 || mixed[1].IP.String() != "198.18.0.4" {
		t.Fatalf("mix is not deterministic: %#v", mixed)
	}
}

func TestScorePresetsMissingAndAnomalies(t *testing.T) {
	m := ScoreMetrics{LatencyMs: 20, ThroughputMbps: 200, SuccessRate: .9, JitterMs: 5, HistoryAvailability: .5}
	low := Score(m, PresetLowLatency, nil)
	high := Score(m, PresetHighBandwidth, nil)
	stable := Score(m, PresetStable, nil)
	balanced := Score(m, PresetBalanced, nil)
	if low.Score <= 0 || high.Score <= 0 || stable.Score <= 0 || balanced.Score <= 0 {
		t.Fatal("preset did not score")
	}
	if WeightsForPreset(PresetLowLatency).Latency <= WeightsForPreset(PresetHighBandwidth).Latency {
		t.Fatal("low-latency preset weights incorrect")
	}
	missing := Score(ScoreMetrics{LatencyMs: 10, ThroughputMbps: math.NaN(), SuccessRate: math.NaN(), JitterMs: math.NaN(), HistoryAvailability: math.NaN()}, PresetBalanced, nil)
	if len(missing.Used) != 1 || len(missing.Missing) != 4 || math.IsNaN(missing.Score) {
		t.Fatalf("missing handling: %+v", missing)
	}
	bad := Score(ScoreMetrics{LatencyMs: -1, ThroughputMbps: math.NaN(), SuccessRate: 2, JitterMs: math.Inf(1), HistoryAvailability: -.1}, PresetCustom, &ScoreWeights{1, 1, 1, 1, 1})
	if len(bad.Anomalies) != 4 || len(bad.Missing) != 5 || bad.Score != 0 {
		t.Fatalf("anomaly handling: %+v", bad)
	}
}
