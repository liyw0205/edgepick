package optimizer

import (
	"context"
	"errors"
	"sort"
	"sync"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/probe"
	"github.com/liyw0205/edgepick/internal/region"
)

type Progress struct {
	Done        int                     `json:"done"`
	Total       int                     `json:"total"`
	Passed      int                     `json:"passed"`
	Failed      int                     `json:"failed"`
	Cancelled   int                     `json:"cancelled"`
	Diagnostics *model.ProbeDiagnostics `json:"diagnostics,omitempty"`
}

func (p Progress) Clone() Progress { p.Diagnostics = p.Diagnostics.Clone(); return p }

type ProbeFunc func(context.Context, model.Candidate, config.Optimization) (model.Result, error)

func Run(ctx context.Context, candidates []model.Candidate, options config.Optimization, fn ProbeFunc, progress func(Progress)) ([]model.Result, error) {
	if fn == nil {
		fn = probe.Prober{}.Probe
	}
	queue := make(chan model.Candidate)
	var mu sync.Mutex
	var wg sync.WaitGroup
	results := []model.Result{}
	stats := Progress{Total: len(candidates), Diagnostics: &model.ProbeDiagnostics{SampleDiagnostics: model.SampleDiagnostics{Failures: map[string]int{}}, Sources: map[string]model.SourceProbeCounts{}}}
	workers := options.Workers
	if workers < 1 {
		workers = 1
	}
	if workers > len(candidates) {
		workers = len(candidates)
	}
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := range queue {
				if ctx.Err() != nil {
					return
				}
				result, err := fn(ctx, c, options)
				mu.Lock()
				stats.Done++
				cancelled := errors.Is(err, context.Canceled)
				if err == nil {
					stats.Passed++
					results = append(results, result)
				} else if cancelled {
					stats.Cancelled++
				} else {
					stats.Failed++
				}
				RecordProbe(stats.Diagnostics, c, result.Diagnostics, err)
				if progress != nil {
					progress(stats.Clone())
				}
				mu.Unlock()
			}
		}()
	}
send:
	for _, c := range candidates {
		select {
		case <-ctx.Done():
			break send
		case queue <- c:
		}
	}
	close(queue)
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	sort.Slice(results, func(i, j int) bool { return Less(results[i], results[j], options.SortMetric) })
	return results, nil
}

// RecordProbe aggregates bounded sample failures for trace and publication WS stages.
func RecordProbe(out *model.ProbeDiagnostics, c model.Candidate, samples *model.SampleDiagnostics, err error) {
	if out.Failures == nil {
		out.Failures = map[string]int{}
	}
	if out.Sources == nil {
		out.Sources = map[string]model.SourceProbeCounts{}
	}
	if samples == nil {
		samples = &model.SampleDiagnostics{Attempts: 1, Failures: map[string]int{}}
		if err != nil {
			samples.Failures[probe.Category(err)] = 1
		}
	}
	out.Attempts += samples.Attempts
	keys := make([]string, 0, len(samples.Failures))
	for category := range samples.Failures {
		keys = append(keys, category)
	}
	sort.Strings(keys)
	for _, key := range keys {
		category := probe.Category(&probe.Failure{Kind: key})
		count := samples.Failures[key]
		if count <= 0 {
			continue
		}
		out.Failures[category] += count
		if len(out.Examples) < 8 {
			out.Examples = append(out.Examples, model.FailureExample{Endpoint: c.Key(), Category: category})
		}
	}
	seen := map[string]bool{}
	for _, id := range c.SourceIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		counts, exists := out.Sources[id]
		if !exists && len(out.Sources) >= 32 {
			continue
		}
		if counts.Failures == nil {
			counts.Failures = map[string]int{}
		}
		counts.Attempts += samples.Attempts
		if err == nil {
			counts.Passed++
		} else if errors.Is(err, context.Canceled) {
			counts.Cancelled++
		} else {
			counts.Failed++
		}
		for key, count := range samples.Failures {
			if count > 0 {
				counts.Failures[probe.Category(&probe.Failure{Kind: key})] += count
			}
		}
		out.Sources[id] = counts
	}
}
func Metric(r model.Result, name string) float64 {
	switch name {
	case "ttfbMeanMs":
		return r.TTFBMeanMs
	case "totalMeanMs":
		return r.TotalMeanMs
	default:
		return r.TCPMeanMs
	}
}
func Rank(results []model.Result, metric string, limit, perRegionLimit int) []model.Result {
	out := append([]model.Result(nil), results...)
	sort.Slice(out, func(i, j int) bool {
		return Less(out[i], out[j], metric)
	})
	seen := map[string]bool{}
	regions := map[string]int{}
	ranked := []model.Result{}
	for _, r := range out {
		key := r.IP.Unmap().String() + "/" + r.Scheme
		if seen[key] {
			continue
		}
		seen[key] = true
		// Apply region quotas before the global limit so slower regions can fill it.
		if perRegionLimit > 0 {
			name := region.Name(r.Colo)
			if regions[name] >= perRegionLimit {
				continue
			}
			regions[name]++
		}
		ranked = append(ranked, r)
		if limit > 0 && len(ranked) >= limit {
			break
		}
	}
	return ranked
}

func ValidMetric(metric string) bool {
	return metric == "tcpMeanMs" || metric == "ttfbMeanMs" || metric == "totalMeanMs"
}

func Less(a, b model.Result, metric string) bool {
	// Keep download priority when ranking again for export or subscription.
	aPassed := a.Download != nil && a.Download.State == "passed"
	bPassed := b.Download != nil && b.Download.State == "passed"
	if aPassed != bPassed {
		return aPassed
	}
	if x, y := Metric(a, metric), Metric(b, metric); x != y {
		return x < y
	}
	if a.LossPercent != b.LossPercent {
		return a.LossPercent < b.LossPercent
	}
	if n := a.IP.Compare(b.IP); n != 0 {
		return n < 0
	}
	if a.Scheme != b.Scheme {
		return a.Scheme < b.Scheme
	}
	return a.Port < b.Port
}
