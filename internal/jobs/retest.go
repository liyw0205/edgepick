package jobs

import (
	"errors"
	"slices"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/optimizer"
)

func (m *Manager) retestCandidates(profile config.Profile, profileID, runID string, keys []string) ([]model.Candidate, error) {
	snapshot, err := m.Results(profileID, runID)
	if err != nil {
		return nil, errors.New("retest source snapshot not found")
	}
	available := make(map[string]model.Candidate, len(snapshot.Results))
	for _, result := range snapshot.Results {
		available[result.Key()] = result.Candidate
	}
	seen := map[string]bool{}
	out := make([]model.Candidate, 0, len(keys))
	for _, key := range keys {
		candidate, ok := available[key]
		if !ok || seen[key] || !candidate.IP.IsValid() || candidate.IP.Zone() != "" {
			return nil, errors.New("retest contains an unknown or duplicate endpoint")
		}
		if profile.Family == "ipv4" && !candidate.IP.Is4() || profile.Family == "ipv6" && !candidate.IP.Is6() {
			return nil, errors.New("selected endpoint conflicts with the saved profile address family")
		}
		ports := profile.HTTPSPorts
		if candidate.Scheme == "http" {
			ports = profile.HTTPPorts
		}
		if !slices.Contains(ports, candidate.Port) || (candidate.Scheme != "http" && candidate.Scheme != "https") {
			return nil, errors.New("selected endpoint conflicts with the saved profile ports")
		}
		seen[key] = true
		out = append(out, candidate)
	}
	return out, nil
}

// RetestCandidates validates a fixed historical endpoint set for lightweight checks.
func (m *Manager) RetestCandidates(profile config.Profile, profileID, runID string, keys []string) ([]model.Candidate, error) {
	return m.retestCandidates(profile, profileID, runID, keys)
}

// mergeRetestResults replaces freshly measured endpoints while retaining all
// other results and their original measurement timestamps.
func mergeRetestResults(old, fresh []model.Result, metric string, limit, perRegion int) []model.Result {
	byKey := make(map[string]model.Result, len(old)+len(fresh))
	for _, result := range old {
		byKey[result.Key()] = result
	}
	for _, result := range fresh {
		byKey[result.Key()] = result
	}
	merged := make([]model.Result, 0, len(byKey))
	for _, result := range byKey {
		merged = append(merged, result)
	}
	return optimizer.Rank(merged, metric, limit, perRegion)
}
