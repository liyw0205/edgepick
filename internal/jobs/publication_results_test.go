package jobs

import (
	"net/netip"
	"testing"

	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestPublicationPoolValidationAndLegacyFallback(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, err := Open(s)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	result := model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}, TraceVerified: true}
	snapshot := model.Snapshot{ProfileID: "official", RunID: "original", Results: []model.Result{result}}
	path := "results/official/original/"
	if err = s.WriteJSON(path+"snapshot.json", snapshot); err != nil {
		t.Fatal(err)
	}
	legacy, err := m.PublicationResults("official", "original")
	if err != nil || len(legacy.Results) != 1 || legacy.Results[0].Key() != result.Key() {
		t.Fatalf("legacy snapshot changed: %+v %v", legacy, err)
	}
	for _, mode := range []string{"empty", "oversized", "unverified", "download_missing", "download_failed", "valid"} {
		t.Run(mode, func(t *testing.T) {
			candidate := result
			pool := []model.Result{candidate}
			snapshot.Download = nil
			switch mode {
			case "empty":
				pool = nil
			case "oversized":
				pool = make([]model.Result, 1001)
			case "unverified":
				pool[0].TraceVerified = false
			case "download_missing", "download_failed", "valid":
				snapshot.Download = &model.DownloadReport{}
				if mode != "download_missing" {
					state := "failed"
					if mode == "valid" {
						state = "passed"
					}
					pool[0].Download = &model.DownloadMeasurement{State: state}
				}
			}
			if err := s.WriteJSON(path+"snapshot.json", snapshot); err != nil {
				t.Fatal(err)
			}
			if err := s.WriteJSON(path+"publication-candidates.json", pool); err != nil {
				t.Fatal(err)
			}
			got, err := m.PublicationResults("official", "original")
			if mode == "valid" || mode == "download_missing" {
				if err != nil || len(got.Results) != 1 || (got.Results[0].Download == nil) != (mode == "download_missing") || mode == "valid" && got.Results[0].Download.State != "passed" {
					t.Fatalf("valid download pool rejected: %+v %v", got, err)
				}
			} else if err == nil {
				t.Fatalf("invalid %s pool accepted", mode)
			}
		})
	}
}
