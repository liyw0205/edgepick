package config

import (
	"math"
	"testing"
)

func TestRegionAndLatencyValidationAndClone(t *testing.T) {
	c := Default()
	p := c.Profiles["relay"]
	p.IncludeRegions = []string{"HND"}
	p.ExcludeRegions = []string{"HKG"}
	p.MaxLatencyMs = 100
	c.Profiles["relay"] = p
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	clone := c.Clone()
	clone.Profiles["relay"].IncludeRegions[0] = "KIX"
	if c.Profiles["relay"].IncludeRegions[0] != "HND" {
		t.Fatal("clone changed filter")
	}
	for _, value := range []float64{-1, 120001, math.NaN(), math.Inf(1)} {
		p.MaxLatencyMs = value
		c.Profiles["relay"] = p
		if c.Validate() == nil {
			t.Fatalf("accepted latency %v", value)
		}
	}
	p.MaxLatencyMs = 0
	p.ExcludeRegions = []string{"NRT"}
	c.Profiles["relay"] = p
	if c.Validate() == nil {
		t.Fatal("conflicting alias accepted")
	}
	p.IncludeRegions = []string{"ZZZ"}
	p.ExcludeRegions = nil
	c.Profiles["relay"] = p
	if c.Validate() == nil {
		t.Fatal("unknown typo accepted")
	}
	p.IncludeRegions = []string{"未知地区"}
	c.Profiles["relay"] = p
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultEnablesDownloadAndSourceCandidateLimit(t *testing.T) {
	c := Default()
	if !c.Optimization.Download.Enabled || c.Optimization.SourceCandidateLimit < 1 {
		t.Fatalf("unexpected new defaults: %+v", c.Optimization)
	}
	c.Optimization.Download.Enabled = false
	if err := c.Validate(); err != nil || c.Optimization.Download.Enabled {
		t.Fatalf("saved download opt-out was not preserved: %v", err)
	}
}
