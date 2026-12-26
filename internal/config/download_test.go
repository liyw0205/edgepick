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
	for _, raw := range []string{"", " \t "} {
		o := DownloadOptions{URL: raw}
		if o.Effective().URL != "https://speed.cloudflare.com/__down?bytes=10000000" || o.Validate() != nil {
			t.Fatalf("blank URL did not use the built-in source: %q", raw)
		}
	}
	for _, size := range []int{1, 5, 10, 20, 50, 100} {
		o := DownloadOptions{BuiltinSizeMB: size}
		if o.Validate() != nil || o.Effective().URL != BuiltinDownloadURL(size) {
			t.Fatalf("invalid built-in size: %d", size)
		}
	}
	if (DownloadOptions{BuiltinSizeMB: 16}).Validate() == nil {
		t.Fatal("accepted unknown built-in size")
	}
	if err := (DownloadOptions{Workers: 32, MaxCandidates: 2000}).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []DownloadOptions{{Workers: 33}, {MaxCandidates: 2001}, {MaxMiB: 65}, {TotalMiB: 1025}, {TimeoutMs: 99}, {TotalTimeoutSeconds: 301}, {MinMiBps: math.NaN()}, {URL: "https://user:secret@example.com/file"}, {URL: "file:///tmp/file"}, {URL: "https://example.com/file#fragment"}, {URL: "\r\n"}, {URL: "https://example.com/file\n"}} {
		if bad.Validate() == nil {
			t.Fatalf("accepted invalid limits: %+v", bad)
		}
	}
	clean := (DownloadOptions{URL: "https://example.com/download?token=secret"}).Redacted()
	if clean.URL != "https://example.com/download" {
		t.Fatalf("not redacted: %s", clean.URL)
	}
}
