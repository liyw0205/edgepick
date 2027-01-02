package source

import (
	"math"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/liyw0205/edgepick/internal/model"
)

// CandidateHistory is a bounded, in-memory candidate cache. Namespace can be
// used by callers to isolate candidates by network profile without changing
// the Candidate model or existing source ordering.
type CandidateHistory struct {
	mu         sync.Mutex
	capacity   int
	maxAge     time.Duration
	namespaces map[string]map[string]candidateHistoryEntry
}
type candidateHistoryEntry struct {
	candidate model.Candidate
	updated   time.Time
}

func NewCandidateHistory(capacity int, maxAge time.Duration) *CandidateHistory {
	if capacity < 0 {
		capacity = 0
	}
	if maxAge < 0 {
		maxAge = 0
	}
	return &CandidateHistory{capacity: capacity, maxAge: maxAge, namespaces: map[string]map[string]candidateHistoryEntry{}}
}
func candidateHistoryKey(c model.Candidate) string {
	return c.IP.Unmap().String() + "/" + c.Scheme + ":" + strconv.Itoa(c.Port)
}

// Remember adds validated candidates and retains the freshest capacity entries.
func (h *CandidateHistory) Remember(namespace string, candidates []model.Candidate, now time.Time) {
	if h == nil || h.capacity == 0 {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.namespaces[namespace]
	if m == nil {
		m = map[string]candidateHistoryEntry{}
		h.namespaces[namespace] = m
	}
	for _, c := range candidates {
		if !c.IP.IsValid() || c.Port < 1 || c.Port > 65535 {
			continue
		}
		m[candidateHistoryKey(c)] = candidateHistoryEntry{c, now}
	}
	h.prune(m, now)
}
func (h *CandidateHistory) prune(m map[string]candidateHistoryEntry, now time.Time) {
	for k, e := range m {
		if h.maxAge > 0 && now.Sub(e.updated) > h.maxAge {
			delete(m, k)
		}
	}
	if len(m) <= h.capacity {
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := m[keys[i]], m[keys[j]]
		if !a.updated.Equal(b.updated) {
			return a.updated.Before(b.updated)
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys[:len(m)-h.capacity] {
		delete(m, k)
	}
}

// Snapshot returns an independent stable candidate list, pruned at now.
func (h *CandidateHistory) Snapshot(namespace string, now time.Time) []model.Candidate {
	if h == nil {
		return nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.namespaces[namespace]
	h.prune(m, now)
	out := make([]model.Candidate, 0, len(m))
	for _, e := range m {
		out = append(out, e.candidate)
	}
	sort.Slice(out, func(i, j int) bool { return candidateHistoryKey(out[i]) < candidateHistoryKey(out[j]) })
	return out
}

// Mix adds a deterministic proportion of history (0..1) after current
// candidates. Existing IP/scheme/port keys are not duplicated.
func (h *CandidateHistory) Mix(namespace string, current []model.Candidate, ratio float64, now time.Time) []model.Candidate {
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	seen := map[string]bool{}
	out := make([]model.Candidate, 0, len(current))
	for _, c := range current {
		k := candidateHistoryKey(c)
		if !seen[k] {
			seen[k] = true
			out = append(out, c)
		}
	}
	history := h.Snapshot(namespace, now)
	fresh := make([]model.Candidate, 0, len(history))
	for _, c := range history {
		k := candidateHistoryKey(c)
		if !seen[k] {
			seen[k] = true
			fresh = append(fresh, c)
		}
	}
	want := len(fresh)
	if ratio == 0 {
		want = 0
	} else if ratio < 1 {
		want = int(math.Ceil(float64(len(out)) * ratio / (1 - ratio)))
	}
	if want > len(fresh) {
		want = len(fresh)
	}
	return append(out, fresh[:want]...)
}
