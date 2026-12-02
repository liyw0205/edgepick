package config

import (
	"encoding/json"
	"os"
	"testing"
)

func TestDefaultsAndSourceValidation(t *testing.T) {
	c := Default()
	if c.Server.Port != 19199 || c.Profiles["official"].Family != "ipv4" || len(c.Profiles["official"].HTTPSPorts) != 2 || c.Profiles["official"].HTTPSPorts[0] != 443 || c.Profiles["official"].HTTPSPorts[1] != 8443 {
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
