package subscription

import (
	"errors"
	"math"
	"strings"

	"github.com/liyw0205/edgepick/internal/model"
)

func validateQualityPolicy(s Subscription) error {
	switch s.QualityPolicy {
	case "", "quantity", "balanced", "quality", "strict":
	default:
		return errors.New("invalid subscription quality policy")
	}
	if math.IsNaN(s.MinDownloadMiBps) || math.IsInf(s.MinDownloadMiBps, 0) || s.MinDownloadMiBps < 0 || s.MinDownloadMiBps > 10000 || math.IsNaN(s.MaxLatencyMs) || math.IsInf(s.MaxLatencyMs, 0) || s.MaxLatencyMs < 0 || s.MaxLatencyMs > 120000 || s.MinCoveragePercent < 0 || s.MinCoveragePercent > 100 || s.MaxDropPercent < 0 || s.MaxDropPercent > 100 {
		return errors.New("invalid subscription quality threshold")
	}
	if s.MaxLossPercent != nil && (math.IsNaN(*s.MaxLossPercent) || math.IsInf(*s.MaxLossPercent, 0) || *s.MaxLossPercent < 0 || *s.MaxLossPercent > 100) {
		return errors.New("max loss percent must be 0..100")
	}
	for _, region := range s.IncludeRegions {
		if strings.TrimSpace(region) == "" || region != strings.TrimSpace(region) {
			return errors.New("invalid included region")
		}
	}
	for _, port := range s.Ports {
		if port < 1 || port > 65535 {
			return errors.New("subscription ports must be 1..65535")
		}
	}
	return nil
}

func qualityPasses(s Subscription, r model.Result) bool {
	if s.QualityPolicy == "" && len(s.IncludeRegions) == 0 && len(s.Ports) == 0 && s.MinDownloadMiBps == 0 && s.MaxLatencyMs == 0 && s.MaxLossPercent == nil && s.MinCoveragePercent == 0 {
		return true
	}
	if len(s.IncludeRegions) > 0 {
		matched := false
		for _, v := range s.IncludeRegions {
			if strings.EqualFold(v, r.Region) || strings.EqualFold(v, r.Colo) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if len(s.Ports) > 0 {
		matched := false
		for _, v := range s.Ports {
			if v == r.Port {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if s.MaxLatencyMs > 0 && (r.LatencyMeanMs() <= 0 || r.LatencyMeanMs() > s.MaxLatencyMs) {
		return false
	}
	if s.MaxLossPercent != nil && r.LossPercent > *s.MaxLossPercent {
		return false
	}
	if s.MinCoveragePercent > 0 {
		if len(r.Samples) == 0 {
			return false
		}
		coverage := float64(r.SuccessCount) * 100 / float64(len(r.Samples))
		if coverage < float64(s.MinCoveragePercent) {
			return false
		}
	}
	if s.MinDownloadMiBps > 0 {
		speed := downloadSpeed(r)
		if speed == nil || *speed < s.MinDownloadMiBps {
			return false
		}
	}
	if s.QualityPolicy == "strict" && downloadSpeed(r) == nil {
		return false
	}
	return true
}
