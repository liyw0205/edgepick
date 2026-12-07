package optimizer

import (
	"context"
	"sort"
	"sync"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/probe"
	"github.com/liyw0205/edgepick/internal/region"
)

type Progress struct {
	Done   int `json:"done"`
	Total  int `json:"total"`
	Passed int `json:"passed"`
	Failed int `json:"failed"`
}
type ProbeFunc func(context.Context, model.Candidate, config.Optimization) (model.Result, error)

func Run(ctx context.Context, candidates []model.Candidate, options config.Optimization, fn ProbeFunc, progress func(Progress)) ([]model.Result, error) {
	if fn == nil {
		fn = probe.Prober{}.Probe
	}
	queue := make(chan model.Candidate)
	var mu sync.Mutex
	var wg sync.WaitGroup
	results := []model.Result{}
	stats := Progress{Total: len(candidates)}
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
				if err == nil {
					stats.Passed++
					results = append(results, result)
				} else {
					stats.Failed++
				}
				if progress != nil {
					progress(stats)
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
	return Rank(results, options.SortMetric, 0, 0), nil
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
