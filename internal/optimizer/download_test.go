package optimizer

import (
	"fmt"
	"net/netip"
	"reflect"
	"testing"

	"github.com/liyw0205/edgepick/internal/model"
)

func TestDownloadCandidatesDoesNotApplyRetentionQuota(t *testing.T) {
	var input []model.Result
	for n := 1; n <= 240; n++ {
		colo := "SIN"
		if n > 210 {
			colo = "FRA"
		}
		input = append(input, model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr(fmt.Sprintf("192.0.2.%d", n)), Port: 443, Scheme: "https"}, Colo: colo, TCPMeanMs: float64(n)})
	}
	before := append([]model.Result{}, input...)
	got := DownloadCandidates(input, "tcpMeanMs", 200)
	regions := map[string]int{}
	for _, r := range got {
		regions[r.Colo]++
	}
	if len(got) != 200 || regions["FRA"] != 30 || regions["SIN"] != 170 || !reflect.DeepEqual(before, input) {
		t.Fatalf("candidate pool was truncated by quota or changed input: %d %v", len(got), regions)
	}
}

func TestDownloadCandidatesKeepsAlternatePortsAndMetric(t *testing.T) {
	input := []model.Result{
		{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}, Colo: "SIN", TCPMeanMs: 1, TTFBMeanMs: 30},
		{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 8443, Scheme: "https"}, Colo: "SIN", TCPMeanMs: 2, TTFBMeanMs: 10},
		{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.2"), Port: 443, Scheme: "https"}, Colo: "FRA", TCPMeanMs: 3, TTFBMeanMs: 20},
	}
	for _, tc := range []struct {
		metric string
		port   int
	}{{"tcpMeanMs", 443}, {"ttfbMeanMs", 8443}} {
		got := DownloadCandidates(input, tc.metric, 0)
		if len(got) != 3 || got[0].Port != tc.port || got[1].IP != input[2].IP || got[2].IP != input[0].IP {
			t.Fatalf("%s order: %+v", tc.metric, got)
		}
		if !reflect.DeepEqual(got, DownloadCandidates(input, tc.metric, 3)) {
			t.Fatal("unstable selection")
		}
	}
	if got := DownloadCandidates(nil, "tcpMeanMs", 20); len(got) != 0 {
		t.Fatal(got)
	}
}
