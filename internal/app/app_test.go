package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/liyw0205/edgepick/internal/config"
)

func TestPublicConfigRedactsSourcesAndPatchPreservesContent(t *testing.T) {
	a, err := Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	c := a.Config()
	c.Sources = append(c.Sources, config.Source{ID: "local", Name: "local", Kind: "text", Content: "192.0.2.1:443", Enabled: true})
	p := c.Profiles["relay"]
	p.SourceIDs = append(p.SourceIDs, "local")
	c.Profiles["relay"] = p
	b, _ := json.Marshal(c)
	var patch map[string]any
	_ = json.Unmarshal(b, &patch)
	if _, _, err = a.PatchConfig(patch); err != nil {
		t.Fatal(err)
	}
	public, _ := json.Marshal(a.PublicConfig())
	if strings.Contains(string(public), "192.0.2.1") {
		t.Fatal("inline source contents leaked through public config")
	}
	var roundTrip map[string]any
	_ = json.Unmarshal(public, &roundTrip)
	if _, _, err = a.PatchConfig(roundTrip); err != nil {
		t.Fatal(err)
	}
	for _, s := range a.Config().Sources {
		if s.ID == "local" && s.Content != "192.0.2.1:443" {
			t.Fatalf("source content lost on unrelated config patch: %q", s.Content)
		}
	}
}
