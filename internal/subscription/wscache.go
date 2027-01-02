package subscription

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/probe"
)

// wsVerdictCache keeps successful and failed WS handshakes briefly. It is
// deliberately in-memory and bounded so a verdict can never outlive a service
// restart, grow without limit, or serve another target configuration.
type wsVerdictCache struct {
	mu      sync.Mutex
	entries map[string]wsVerdict
	now     func() time.Time
}

type wsVerdict struct {
	err     error
	expires time.Time
}

const (
	wsSuccessTTL = 10 * time.Minute
	wsFailureTTL = time.Minute
	wsCacheMax   = 2048
)

func newWSCache() *wsVerdictCache {
	return &wsVerdictCache{entries: map[string]wsVerdict{}, now: time.Now}
}

func wsCacheKey(r model.Result, edge config.Edgetunnel, namespace ...string) string {
	sni := edge.ServerName
	if sni == "" {
		sni = edge.Host
	}
	parts := []string{r.IP.Unmap().String(), strconv.Itoa(r.Port), r.Scheme, edge.Host, sni, edge.WSPath, edge.UUID}
	if len(namespace) > 0 && namespace[0] != "" {
		parts = append(parts, namespace[0])
	}
	h := sha256.New()
	for _, part := range parts {
		h.Write([]byte(strconv.Itoa(len(part))))
		h.Write([]byte{':'})
		h.Write([]byte(part))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (c *wsVerdictCache) get(r model.Result, edge config.Edgetunnel, now time.Time, namespace ...string) (error, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := wsCacheKey(r, edge, namespace...)
	v, ok := c.entries[key]
	if !ok || !now.Before(v.expires) {
		if ok {
			delete(c.entries, key)
		}
		return nil, false
	}
	return v.err, true
}

func (c *wsVerdictCache) put(r model.Result, edge config.Edgetunnel, err error, now time.Time, namespace ...string) {
	if errors.Is(err, context.Canceled) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	key := wsCacheKey(r, edge, namespace...)
	if _, exists := c.entries[key]; !exists && len(c.entries) >= wsCacheMax {
		for k, v := range c.entries {
			if !now.Before(v.expires) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= wsCacheMax {
			var oldestKey string
			var oldest time.Time
			for k, v := range c.entries {
				if oldestKey == "" || v.expires.Before(oldest) {
					oldestKey, oldest = k, v.expires
				}
			}
			delete(c.entries, oldestKey)
		}
	}
	ttl := wsSuccessTTL
	if err != nil {
		ttl = wsFailureTTL
		// Do not retain raw request URLs, certificates or response details.
		err = &probe.Failure{Kind: probe.Category(err)}
	}
	c.entries[key] = wsVerdict{err: err, expires: now.Add(ttl)}
}

func (c *wsVerdictCache) invalidate() {
	c.mu.Lock()
	c.entries = map[string]wsVerdict{}
	c.mu.Unlock()
}
