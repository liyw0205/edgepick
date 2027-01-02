package source

import (
	"net/netip"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/model"
)

func syntheticCandidate(last byte) model.Candidate {
	return model.Candidate{IP: netip.AddrFrom4([4]byte{198, 18, 0, last}), Port: 443, Scheme: "https"}
}

func TestCandidateHistoryCapacityAgeNamespaceAndMix(t *testing.T) {
	now := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	h := NewCandidateHistory(2, time.Hour)
	h.Remember("profile-a", []model.Candidate{syntheticCandidate(1), syntheticCandidate(2)}, now)
	h.Remember("profile-b", []model.Candidate{syntheticCandidate(9)}, now)
	h.Remember("profile-a", []model.Candidate{syntheticCandidate(3)}, now.Add(time.Minute))
	got := h.Snapshot("profile-a", now.Add(2*time.Minute))
	if len(got) != 2 || got[0].IP.String() != "198.18.0.2" || got[1].IP.String() != "198.18.0.3" {
		t.Fatalf("unexpected capacity/order: %#v", got)
	}
	if len(h.Snapshot("profile-b", now.Add(time.Minute))) != 1 {
		t.Fatal("profile namespaces mixed")
	}
	if got := h.Snapshot("profile-a", now.Add(2*time.Hour)); len(got) != 0 {
		t.Fatalf("stale candidates retained: %v", got)
	}
	h.Remember("profile-a", []model.Candidate{syntheticCandidate(4), syntheticCandidate(5)}, now)
	mixed := h.Mix("profile-a", []model.Candidate{syntheticCandidate(8)}, .5, now)
	if len(mixed) != 2 || mixed[1].IP.String() != "198.18.0.4" {
		t.Fatalf("mix not deterministic: %#v", mixed)
	}
}

func TestCandidateHistoryRejectsInvalidAndDeduplicates(t *testing.T) {
	h := NewCandidateHistory(4, 0)
	now := time.Now()
	c := syntheticCandidate(1)
	h.Remember("n", []model.Candidate{c, c, {Port: 443, Scheme: "https"}}, now)
	if got := h.Snapshot("n", now); len(got) != 1 {
		t.Fatalf("got %d candidates, want 1", len(got))
	}
}
