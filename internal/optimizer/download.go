package optimizer

import (
	"sort"

	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/region"
)

// DownloadCandidates samples distinct addresses across regions before alternate
// ports. Quotas and IP deduplication belong after validity checks, not here.
func DownloadCandidates(results []model.Result, metric string, limit int) []model.Result {
	ranked := append([]model.Result{}, results...)
	sort.Slice(ranked, func(i, j int) bool { return Less(ranked[i], ranked[j], metric) })
	seenEndpoints, seenIPs := map[string]bool{}, map[string]bool{}
	var primary, alternate []model.Result
	for _, result := range ranked {
		if seenEndpoints[result.Key()] {
			continue
		}
		seenEndpoints[result.Key()] = true
		ip := result.IP.Unmap().String() + "/" + result.Scheme
		if seenIPs[ip] {
			alternate = append(alternate, result)
		} else {
			primary = append(primary, result)
			seenIPs[ip] = true
		}
	}
	out := []model.Result{}
	for _, tier := range [][]model.Result{primary, alternate} {
		groups := map[string][]model.Result{}
		var order []string
		for _, result := range tier {
			name := region.Name(result.Colo)
			if _, exists := groups[name]; !exists {
				order = append(order, name)
			}
			groups[name] = append(groups[name], result)
		}
		for round := 0; ; round++ {
			added := false
			for _, name := range order {
				if round >= len(groups[name]) {
					continue
				}
				out = append(out, groups[name][round])
				added = true
				if limit > 0 && len(out) >= limit {
					return out
				}
			}
			if !added {
				break
			}
		}
	}
	return out
}
