package config

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/liyw0205/edgepick/internal/store"
)

func TestDefaultsAndSourceValidation(t *testing.T) {
	c := Default()
	if c.Optimization.PerRegionLimit != 10 || c.Optimization.TopN != 100 || c.Optimization.SortMetric != "tcpMeanMs" {
		t.Fatal("unexpected default optimization settings")
	}
	if c.Server.Bind != "127.0.0.1" || c.Server.Port != 19199 || c.Profiles["official"].Family != "ipv4" || len(c.Profiles["official"].HTTPSPorts) != 2 || c.Profiles["official"].HTTPSPorts[0] != 443 || c.Profiles["official"].HTTPSPorts[1] != 8443 {
		t.Fatal("default profile changed")
	}
	bad := c.Clone()
	bad.Sources[0].URL = "https://not-cloudflare.example/ips-v4"
	if err := bad.Validate(); err == nil {
		t.Fatal("non-authoritative official source accepted")
	}
	bad = c.Clone()
	bad.Sources = append(bad.Sources, Source{ID: "many", Name: "too much", Kind: "text", Content: string(make([]byte, 16<<20)), Enabled: true}, Source{ID: "extra", Name: "extra", Kind: "text", Content: "x", Enabled: true})
	if err := bad.Validate(); err == nil {
		t.Fatal("aggregate inline source limit not enforced")
	}
	bad = c.Clone()
	bad.Edgetunnel.WSPath = "/ws\nHost:evil"
	if err := bad.Validate(); err == nil {
		t.Fatal("header injection in WS path accepted")
	}
}

func TestSchemaOneMigratesOnlyLegacyDefaults(t *testing.T) {
	for _, tc := range []struct {
		name       string
		topN       int
		metric     string
		wantTopN   int
		wantMetric string
	}{{"legacy defaults", 50, "tcpMeanMs", 100, "tcpMeanMs"}, {"custom topN", 25, "tcpMeanMs", 25, "tcpMeanMs"}, {"custom metric", 50, "ttfbMeanMs", 100, "ttfbMeanMs"}} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			c := Default()
			c.SchemaVersion = 1
			c.Optimization.TopN = tc.topN
			c.Optimization.SortMetric = tc.metric
			if err = s.WriteJSON("config.json", c); err != nil {
				t.Fatal(err)
			}
			loaded, err := Load(s)
			if err != nil || loaded.SchemaVersion != 2 || loaded.Optimization.TopN != tc.wantTopN || loaded.Optimization.SortMetric != tc.wantMetric {
				t.Fatalf("migration: %+v err=%v", loaded.Optimization, err)
			}
			var saved Config
			if err = s.ReadJSON("config.json", &saved); err != nil || saved.SchemaVersion != 2 {
				t.Fatalf("migrated config not persisted: schema=%d err=%v", saved.SchemaVersion, err)
			}
			if tc.metric == "tcpMeanMs" && saved.Optimization.SortMetric != "proxyMeanMs" {
				t.Fatal("persisted migration is incompatible with previous update helpers")
			}
		})
	}
}

func TestRetiredMetricUsesTCPWithoutRewritingConfig(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c := Default()
	c.Optimization.SortMetric = "proxyMeanMs"
	c.Optimization.TopN = 25
	c.Optimization.PerRegionLimit = 0
	if err = s.WriteJSON("config.json", c); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(s.Path("config.json"))
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(s)
	if err != nil || loaded.Optimization.SortMetric != "tcpMeanMs" || loaded.Optimization.TopN != 25 || loaded.Optimization.PerRegionLimit != 0 || loaded.Revision != c.Revision {
		t.Fatalf("retired metric normalization: %+v err=%v", loaded.Optimization, err)
	}
	after, err := os.ReadFile(s.Path("config.json"))
	if err != nil || string(before) != string(after) {
		t.Fatal("loading a legacy metric modified persisted configuration and could break an update")
	}
}

func TestRegionLimitLoadDefaultsAndExplicitZero(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
		want  int
	}{{"legacy", nil, 10}, {"disabled", 0, 0}, {"five", 5, 5}} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			data, _ := json.Marshal(Default())
			var raw map[string]any
			_ = json.Unmarshal(data, &raw)
			options := raw["optimization"].(map[string]any)
			if tc.value == nil {
				delete(options, "perRegionLimit")
			} else {
				options["perRegionLimit"] = tc.value
			}
			if err = s.WriteJSON("config.json", raw); err != nil {
				t.Fatal(err)
			}
			c, err := Load(s)
			if err != nil || c.Optimization.PerRegionLimit != tc.want {
				t.Fatalf("limit=%d err=%v", c.Optimization.PerRegionLimit, err)
			}
			if err = s.WriteJSON("config.json", c); err != nil {
				t.Fatal(err)
			}
			reloaded, err := Load(s)
			if err != nil || reloaded.Optimization.PerRegionLimit != tc.want {
				t.Fatal("saved limit did not survive reload")
			}
		})
	}
	for _, limit := range []int{-1, 1001} {
		c := Default()
		c.Optimization.PerRegionLimit = limit
		if c.Validate() == nil {
			t.Fatalf("invalid region limit %d accepted", limit)
		}
	}
}

func TestSourceCacheAgeDefaultsDisabledAndValidatesRange(t *testing.T) {
	c := Default()
	if c.Optimization.SourceCacheMaxAgeHours != 0 {
		t.Fatal("source cache age must default to unlimited for compatibility")
	}
	for _, hours := range []int{0, 1, 87600} {
		c.Optimization.SourceCacheMaxAgeHours = hours
		if err := c.Validate(); err != nil {
			t.Fatalf("age %d rejected: %v", hours, err)
		}
	}
	for _, hours := range []int{-1, 87601} {
		c.Optimization.SourceCacheMaxAgeHours = hours
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "sourceCacheMaxAgeHours") {
			t.Fatalf("age %d got wrong validation error: %v", hours, err)
		}
	}
}

func TestExampleConfigurationMatchesSchema(t *testing.T) {
	data, err := os.ReadFile("../../config.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var c Config
	if err = json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	if err = c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyDownloadSourceIsIgnored(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	data, _ := json.Marshal(Default())
	var legacy map[string]any
	_ = json.Unmarshal(data, &legacy)
	legacy["update"] = map[string]any{"channel": "prerelease", "source": "custom", "customPrefix": "invalid-old-prefix"}
	if err = s.WriteJSON("config.json", legacy); err != nil {
		t.Fatal(err)
	}
	c, err := Load(s)
	if err != nil || c.Update.Channel != "prerelease" {
		t.Fatalf("legacy configuration failed: %+v %v", c.Update, err)
	}
	settings, _ := json.Marshal(c.Update)
	if strings.Contains(string(settings), "source") || strings.Contains(string(settings), "customPrefix") {
		t.Fatal("download source is still persisted")
	}
}
