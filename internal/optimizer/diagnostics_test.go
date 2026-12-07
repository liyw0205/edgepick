package optimizer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
)

func TestDiagnosticsAreBoundedAndSnapshotsAreIsolated(t *testing.T) {
	d := &model.ProbeDiagnostics{}
	for i := 0; i < 50; i++ {
		c := model.Candidate{IP: netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)}), Port: 443, Scheme: "https", SourceIDs: []string{"shared", "shared", fmt.Sprint(i)}}
		RecordProbe(d, c, &model.SampleDiagnostics{Attempts: 3, Failures: map[string]int{"http_status": 1, "private-token": 1}}, nil)
	}
	encoded, _ := json.Marshal(d)
	if len(d.Examples) != 8 || len(d.Sources) != 32 || d.Attempts != 150 || d.Failures["unknown"] != 50 || d.Sources["shared"].Passed != 50 || d.Sources["shared"].Attempts != 150 || strings.Contains(string(encoded), "private-token") {
		t.Fatalf("unbounded or incorrect diagnostics: %s", encoded)
	}
	copy := (Progress{Diagnostics: d}).Clone()
	copy.Diagnostics.Failures["http_status"] = 999
	copy.Diagnostics.Examples[0].Category = "changed"
	copy.Diagnostics.Sources["shared"].Failures["unknown"] = 999
	delete(copy.Diagnostics.Sources, "0")
	if d.Failures["http_status"] != 50 || d.Examples[0].Category == "changed" || d.Sources["shared"].Failures["unknown"] != 50 || len(d.Sources) != 32 {
		t.Fatal("caller mutated stored diagnostics")
	}
}

func TestRunReportsCancellationAndPartialSampleFailures(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := config.Default().Optimization
	opts.Workers = 1
	candidates := []model.Candidate{}
	for i := byte(1); i <= 4; i++ {
		candidates = append(candidates, model.Candidate{IP: netip.AddrFrom4([4]byte{192, 0, 2, i}), Port: 443, Scheme: "https", SourceIDs: []string{"fixture"}})
	}
	var final Progress
	_, err := Run(ctx, candidates, opts, func(_ context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
		if c.IP.As4()[3] == 2 {
			cancel()
			return model.Result{Diagnostics: &model.SampleDiagnostics{Attempts: 1, Failures: map[string]int{"cancelled": 1}}}, context.Canceled
		}
		return model.Result{Candidate: c, Diagnostics: &model.SampleDiagnostics{Attempts: 3, Failures: map[string]int{"http_status": 1}}}, nil
	}, func(p Progress) {
		final = p.Clone()
		p.Diagnostics.Failures["http_status"] = 999
	})
	if !errors.Is(err, context.Canceled) || final.Done != 2 || final.Total != 4 || final.Passed != 1 || final.Cancelled != 1 || final.Failed != 0 || final.Diagnostics.Attempts != 4 || final.Diagnostics.Failures["http_status"] != 1 || final.Diagnostics.Failures["cancelled"] != 1 || final.Diagnostics.Sources["fixture"].Passed != 1 {
		t.Fatalf("progress=%+v diagnostics=%+v err=%v", final, final.Diagnostics, err)
	}
}
