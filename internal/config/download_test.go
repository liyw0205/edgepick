package config

import (
	"math"
	"testing"
)

func TestDownloadLimitsAndRedaction(t *testing.T) {
	defaults := (DownloadOptions{}).Effective()
	if defaults.Enabled || defaults.Workers != 1 || defaults.MaxCandidates != 20 || defaults.MaxMiB != 16 || defaults.TotalMiB != 256 || defaults.TimeoutMs != 3000 || defaults.TotalTimeoutSeconds != 60 {
		t.Fatalf("defaults: %+v", defaults)
	}
	for _, bad := range []DownloadOptions{{Workers: 5}, {MaxCandidates: 201}, {MaxMiB: 65}, {TotalMiB: 1025}, {TimeoutMs: 99}, {TotalTimeoutSeconds: 301}, {MinMiBps: math.NaN()}, {URL: "https://user:secret@example.com/file"}, {URL: "file:///tmp/file"}, {URL: "https://example.com/file#fragment"}} {
		if bad.Validate() == nil {
			t.Fatalf("accepted invalid limits: %+v", bad)
		}
	}
	clean := (DownloadOptions{URL: "https://example.com/download?token=secret"}).Redacted()
	if clean.URL != "https://example.com/download" {
		t.Fatalf("not redacted: %s", clean.URL)
	}
}
