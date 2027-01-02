package subscription

import (
	"errors"

	"github.com/liyw0205/edgepick/internal/config"
)

// ResolveSubscriptionTarget selects the target explicitly assigned to a
// subscription, retaining the legacy global Edgetunnel when TargetID is empty.
func ResolveSubscriptionTarget(c config.Config, s Subscription) (config.Edgetunnel, error) {
	if s.NetworkID != "" {
		found := false
		for _, profile := range c.Networks {
			if profile.ID == s.NetworkID {
				found = true
				break
			}
		}
		if !found {
			return config.Edgetunnel{}, errors.New("subscription references an unknown network profile")
		}
	}
	if s.TargetID == "" {
		return c.Edgetunnel, nil
	}
	if target, ok := c.Target(s.TargetID); ok {
		return target, nil
	}
	return config.Edgetunnel{}, errors.New("subscription references an unknown target")
}

// CacheNamespace scopes cached verdicts to their connection target.
func CacheNamespace(targetID string, networkID ...string) string {
	return config.CacheNamespace(targetID, networkID...)
}
