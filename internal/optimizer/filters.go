package optimizer

import (
	"math"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/region"
)

// Filter applies quality conditions before deduplication and region quotas.
func Filter(results []model.Result, profile config.Profile, metric string) []model.Result {
	include, exclude := map[string]bool{}, map[string]bool{}
	for _, value := range profile.IncludeRegions {
		name, _ := region.Resolve(value)
		include[name] = true
	}
	for _, value := range profile.ExcludeRegions {
		name, _ := region.Resolve(value)
		exclude[name] = true
	}
	out := make([]model.Result, 0, len(results))
	for _, result := range results {
		name := region.Name(result.Colo)
		if len(include) > 0 && !include[name] || exclude[name] {
			continue
		}
		latency := Metric(result, metric)
		if profile.MaxLatencyMs > 0 && (math.IsNaN(latency) || math.IsInf(latency, 0) || latency > profile.MaxLatencyMs) {
			continue
		}
		out = append(out, result)
	}
	return out
}
