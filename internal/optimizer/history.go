package optimizer

import (
	"math"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/liyw0205/edgepick/internal/model"
)

// HistoryPool is a bounded, age-limited in-memory pool of previously seen
// candidates. Namespace is intended for a network/profile identity.
type HistoryPool struct {
	mu       sync.Mutex
	capacity int
	maxAge   time.Duration
	entries  map[string]map[string]historyEntry
}
type historyEntry struct {
	candidate model.Candidate
	seen      time.Time
}

func NewHistoryPool(capacity int, maxAge time.Duration) *HistoryPool {
	if capacity < 0 {
		capacity = 0
	}
	if maxAge < 0 {
		maxAge = 0
	}
	return &HistoryPool{capacity: capacity, maxAge: maxAge, entries: make(map[string]map[string]historyEntry)}
}

func historyKey(c model.Candidate) string {
	return c.IP.Unmap().String() + "/" + c.Scheme + ":" + itoa(c.Port)
}
func itoa(n int) string { return strconv.Itoa(n) }

// Add stores candidates under namespace and prunes by age then capacity.
func (p *HistoryPool) Add(namespace string, candidates []model.Candidate, at time.Time) {
	if p == nil || p.capacity == 0 {
		return
	}
	if at.IsZero() {
		at = time.Now()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	m := p.entries[namespace]
	if m == nil {
		m = make(map[string]historyEntry)
		p.entries[namespace] = m
	}
	for _, c := range candidates {
		if !c.IP.IsValid() || c.Port < 1 || c.Port > 65535 {
			continue
		}
		k := historyKey(c)
		if old, ok := m[k]; ok {
			c.SourceIDs = mergeIDs(old.candidate.SourceIDs, c.SourceIDs)
		}
		m[k] = historyEntry{c, at}
	}
	p.prune(namespace, at)
}

func mergeIDs(a, b []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, list := range [][]string{a, b} {
		for _, v := range list {
			if v != "" && !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	sort.Strings(out)
	return out
}
func (p *HistoryPool) prune(ns string, now time.Time) {
	m := p.entries[ns]
	for k, e := range m {
		if p.maxAge > 0 && now.Sub(e.seen) > p.maxAge {
			delete(m, k)
		}
	}
	if len(m) <= p.capacity {
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := m[keys[i]], m[keys[j]]
		if !a.seen.Equal(b.seen) {
			return a.seen.Before(b.seen)
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys[:len(m)-p.capacity] {
		delete(m, k)
	}
}

// Candidates returns a stable IP/key-sorted snapshot and applies age pruning.
func (p *HistoryPool) Candidates(namespace string, now time.Time) []model.Candidate {
	if p == nil {
		return nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prune(namespace, now)
	m := p.entries[namespace]
	out := make([]model.Candidate, 0, len(m))
	for _, e := range m {
		out = append(out, e.candidate)
	}
	sort.Slice(out, func(i, j int) bool { return historyKey(out[i]) < historyKey(out[j]) })
	return out
}

// Mix appends a deterministic fraction of historical candidates after current
// candidates. ratio is the target historical fraction in the returned pool.
func (p *HistoryPool) Mix(namespace string, current []model.Candidate, ratio float64, now time.Time) []model.Candidate {
	if math.IsNaN(ratio) || ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	hist := p.Candidates(namespace, now)
	seen := map[string]bool{}
	out := make([]model.Candidate, 0, len(current)+len(hist))
	for _, c := range current {
		k := historyKey(c)
		if !seen[k] {
			seen[k] = true
			out = append(out, c)
		}
	}
	unique := make([]model.Candidate, 0, len(hist))
	for _, c := range hist {
		k := historyKey(c)
		if !seen[k] {
			seen[k] = true
			unique = append(unique, c)
		}
	}
	if ratio == 0 || len(unique) == 0 {
		return out
	}
	want := len(unique)
	if ratio < 1 {
		want = int(math.Ceil(float64(len(out)) * ratio / (1 - ratio)))
	}
	if want > len(unique) {
		want = len(unique)
	}
	return append(out, unique[:want]...)
}

type ScorePreset string

const (
	PresetLowLatency    ScorePreset = "low-latency"
	PresetHighBandwidth ScorePreset = "high-bandwidth"
	PresetStable        ScorePreset = "stable"
	PresetBalanced      ScorePreset = "balanced"
	PresetCustom        ScorePreset = "custom"
)

type ScoreMetrics struct{ LatencyMs, ThroughputMbps, SuccessRate, JitterMs, HistoryAvailability float64 }
type ScoreWeights struct{ Latency, Throughput, Success, Jitter, HistoryAvailability float64 }
type ScoreBreakdown struct {
	Score      float64            `json:"score"`
	Components map[string]float64 `json:"components"`
	Weights    map[string]float64 `json:"weights"`
	Used       []string           `json:"used"`
	Missing    []string           `json:"missing"`
	Anomalies  []string           `json:"anomalies,omitempty"`
}

func WeightsForPreset(p ScorePreset) ScoreWeights {
	switch p {
	case PresetLowLatency:
		return ScoreWeights{.55, .10, .20, .10, .05}
	case PresetHighBandwidth:
		return ScoreWeights{.10, .55, .20, .10, .05}
	case PresetStable:
		return ScoreWeights{.10, .10, .35, .35, .10}
	case PresetCustom:
		return ScoreWeights{.25, .25, .25, .15, .05}
	default:
		return ScoreWeights{.25, .25, .25, .15, .05}
	}
}

// Score evaluates available metrics only; values are normalized to 0..1, with
// missing/invalid samples omitted and remaining weights renormalized.
func Score(m ScoreMetrics, preset ScorePreset, custom *ScoreWeights) ScoreBreakdown {
	w := WeightsForPreset(preset)
	if preset == PresetCustom && custom != nil {
		w = *custom
	}
	names := []string{"latency", "throughput", "success", "jitter", "historyAvailability"}
	weights := []float64{w.Latency, w.Throughput, w.Success, w.Jitter, w.HistoryAvailability}
	vals := []float64{m.LatencyMs, m.ThroughputMbps, m.SuccessRate, m.JitterMs, m.HistoryAvailability}
	raw := make([]float64, 5)
	valid := make([]bool, 5)
	anomaly := []string{}
	for i, v := range vals {
		if math.IsNaN(v) { // NaN is the explicit missing-value marker.
			continue
		}
		if math.IsInf(v, 0) {
			anomaly = append(anomaly, names[i]+":non-finite")
			continue
		}
		switch i {
		case 0:
			if v < 0 {
				anomaly = append(anomaly, names[i]+":negative")
				continue
			}
			raw[i] = 1 / (1 + v/1000)
		case 1:
			if v < 0 {
				anomaly = append(anomaly, names[i]+":negative")
				continue
			}
			raw[i] = v / (v + 100)
		case 2, 4:
			if v < 0 || v > 1 {
				anomaly = append(anomaly, names[i]+":out-of-range")
				continue
			}
			raw[i] = v
		case 3:
			if v < 0 {
				anomaly = append(anomaly, names[i]+":negative")
				continue
			}
			raw[i] = 1 / (1 + v/100)
		}
		valid[i] = true
	}
	out := ScoreBreakdown{Components: map[string]float64{}, Weights: map[string]float64{}, Anomalies: anomaly}
	denom := 0.0
	for i, n := range names {
		if weights[i] <= 0 || math.IsNaN(weights[i]) || math.IsInf(weights[i], 0) {
			out.Missing = append(out.Missing, n)
			continue
		}
		if !valid[i] {
			out.Missing = append(out.Missing, n)
			continue
		}
		denom += weights[i]
		out.Components[n] = raw[i]
		out.Used = append(out.Used, n)
	}
	if denom > 0 {
		for i, n := range names {
			if _, ok := out.Components[n]; ok {
				ww := weights[i] / denom
				out.Weights[n] = ww
				out.Score += raw[i] * ww
			}
		}
	}
	return out
}
