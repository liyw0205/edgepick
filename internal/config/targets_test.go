package config

import "testing"

func TestConfigTargetValidationAndNormalization(t *testing.T) {
	c := Default()
	c.Targets = []ConnectionTarget{{ID: "primary", Name: "Primary", Edgetunnel: Edgetunnel{Host: "edge.example.com", UUID: "00000000-0000-4000-8000-000000000001", WSPath: "/ws"}}}
	c.Networks = []NetworkProfile{{ID: "home", Name: "Home wifi", Fingerprint: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}}
	c.Optimization.NetworkID = "home"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	n := NormalizeConfigTargets(c)
	if n.Networks[0].Fingerprint != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("not normalized: %#v", n.Networks[0])
	}
	for name, mutate := range map[string]func(*Config){
		"duplicate id": func(c *Config) { c.Targets = append(c.Targets, c.Targets[0]) },
		"duplicate host": func(c *Config) {
			x := c.Targets[0]
			x.ID, x.UUID = "secondary", "00000000-0000-4000-8000-000000000002"
			c.Targets = append(c.Targets, x)
		},
		"invalid uuid":                 func(c *Config) { c.Targets[0].UUID = "secret" },
		"invalid ws path":              func(c *Config) { c.Targets[0].WSPath = "ws" },
		"duplicate fingerprint":        func(c *Config) { x := c.Networks[0]; x.ID = "work"; c.Networks = append(c.Networks, x) },
		"unknown optimization network": func(c *Config) { c.Optimization.NetworkID = "missing" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := c.Clone()
			mutate(&bad)
			if bad.Validate() == nil {
				t.Fatal("accepted invalid targets")
			}
		})
	}
}

func TestLegacyConfigWithoutTargetsRemainsValid(t *testing.T) {
	c := Default()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestDistinctTargetsMayReuseWebSocketPath(t *testing.T) {
	c := Default()
	c.Targets = []ConnectionTarget{
		{ID: "one", Name: "One", Edgetunnel: Edgetunnel{Host: "one.example.com", UUID: "00000000-0000-4000-8000-000000000001", WSPath: "/"}},
		{ID: "two", Name: "Two", Edgetunnel: Edgetunnel{Host: "two.example.com", UUID: "00000000-0000-4000-8000-000000000002", WSPath: "/"}},
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("identical paths on different hosts should be valid: %v", err)
	}
}
