package subscription

import (
	"context"
	"encoding/json"
	"net/netip"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestNameTemplatesAndPublicationNodeDetails(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	byProfile := map[string][]model.Result{
		"official": {{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}, Colo: "HKG", TCPMeanMs: 12.345, ProxyMeanMs: 4.567, TraceVerified: true}},
		"relay":    {{Candidate: model.Candidate{IP: netip.MustParseAddr("2001:db8::1"), Port: 8443, Scheme: "https"}, Colo: "NRT", TCPMeanMs: 20, ProxyMeanMs: 6.789, TraceVerified: true}},
	}
	m, err := Open(s, func(profile, run string) (model.Snapshot, error) {
		return model.Snapshot{SortMetric: "tcpMeanMs", Results: byProfile[profile]}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	c := config.Default()
	c.Edgetunnel.Host = "worker.example.com"
	c.Edgetunnel.UUID = "00000000-0000-4000-8000-000000000001"
	c.Optimization.VerifyWSBeforePublish = false
	sub, err := m.Save(Subscription{ID: "mixed", Name: "测试订阅", ProfileIDs: []string{"official", "relay"}, Family: "dual", Scheme: "all", NodeLimit: 50}, true)
	if err != nil {
		t.Fatal(err)
	}
	if sub.NameTemplate != DefaultNameTemplate {
		t.Fatal("missing default template")
	}
	if _, err = m.Generate(context.Background(), c, "mixed"); err != nil {
		t.Fatal(err)
	}
	nodes, revision, err := m.Nodes("mixed")
	if err != nil || len(nodes) != 2 || revision == "" {
		t.Fatalf("nodes: %+v %v", nodes, err)
	}
	if nodes[0].Name != "测试订阅#中国香港#official#192.0.2.1#12.35ms" || nodes[1].Name != "测试订阅#日本东京#relay#2001:db8::1#20.00ms" {
		t.Fatalf("wrong names: %+v", nodes)
	}
	if nodes[0].Source != "official" || nodes[1].Source != "relay" || nodes[0].Latency == nil || *nodes[0].Latency != 12.345 {
		t.Fatalf("wrong metadata: %+v", nodes)
	}
	data, _ := json.Marshal(nodes)
	if strings.Contains(string(data), "uuid") || strings.Contains(string(data), c.Edgetunnel.UUID) {
		t.Fatal("node details leaked UUID")
	}
	byProfile["official"][0].TCPMeanMs = 90
	byProfile["official"][0].Colo = "SIN"
	next, _, _ := m.Nodes("mixed")
	if *next[0].Latency != 12.345 || next[0].Region != "中国香港" {
		t.Fatal("node metadata changed with current results")
	}
	links, _ := m.Links("mixed", "http://127.0.0.1:19199")
	u, _ := url.Parse(links["sub"])
	published, _ := m.Authorize(u.Query().Get("token"))
	body, _, _, _ := m.Content(published, "vless")
	for i, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		uri, _ := url.Parse(line)
		if uri.Fragment != nodes[i].Name {
			t.Fatal("published names differ from node details")
		}
	}
	published.NameTemplate = "{region}#{index}#{ip}:{port}#{latency}"
	saved, err := m.Save(published, false)
	if err != nil {
		t.Fatal(err)
	}
	if saved.CurrentRevision != revision {
		t.Fatal("configuration edit replaced published snapshot")
	}
	if _, err = m.Generate(context.Background(), c, "mixed"); err != nil {
		t.Fatal(err)
	}
	nodes, _, _ = m.Nodes("mixed")
	if nodes[1].Name != "新加坡#2#192.0.2.1:443#90.00ms" {
		t.Fatal(nodes[1].Name)
	}
	published, _ = m.Authorize(u.Query().Get("token"))
	published.NameTemplate = "Auto"
	if _, err = m.Save(published, false); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Generate(context.Background(), c, "mixed"); err != nil {
		t.Fatal(err)
	}
	nodes, _, _ = m.Nodes("mixed")
	if nodes[0].Name != "Auto#2" || nodes[1].Name != "Auto#3" {
		t.Fatalf("reserved or duplicate names: %+v", nodes)
	}
}

func TestTemplateValidationAndLegacyNodes(t *testing.T) {
	for _, value := range []string{"{unknown}", "{source", "name}", "{source}}", "\n", " ", strings.Repeat("x", 513)} {
		if validateTemplate(value) == nil {
			t.Errorf("accepted %q", value)
		}
	}
	for _, value := range []string{"", DefaultNameTemplate, "{region}#{port}#{index}", "固定名称"} {
		if err := validateTemplate(value); err != nil {
			t.Error(err)
		}
	}
	s, _ := store.Open(t.TempDir())
	defer s.Close()
	m, _ := Open(s, func(string, string) (model.Snapshot, error) {
		t.Fatal("legacy publication read current results")
		return model.Snapshot{}, nil
	})
	empty, rev, err := m.Nodes("official")
	if err != nil || len(empty) != 0 || rev != "" {
		t.Fatal("unpublished nodes not empty")
	}
	m.items[0].CurrentRevision = "legacy"
	if err = s.WriteJSON("subscriptions/official/legacy.json", Publication{ID: "legacy", Nodes: []Node{{Name: "old", Address: "192.0.2.1", Port: 443, UUID: "secret"}}}); err != nil {
		t.Fatal(err)
	}
	nodes, _, err := m.Nodes("official")
	if err != nil || nodes[0].Latency != nil || nodes[0].Region != "未知地区" || nodes[0].Source != "official" {
		t.Fatalf("legacy nodes: %+v %v", nodes, err)
	}
	if _, _, err = m.Nodes("../unknown"); err == nil {
		t.Fatal("unknown subscription accepted")
	}
}

func TestPreviousDefaultTemplateMigration(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	previous := []Subscription{
		{ID: "official", NameTemplate: "{source}#{name}#{region}#{ip}#{latency}", Key: "same-key", Revision: 2, CurrentRevision: "existing-publication"},
		{ID: "custom", NameTemplate: "{region}#{ip}", Key: "custom-key", Revision: 3},
	}
	if err = s.WriteJSON("state/subscriptions.json", previous); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		m, err := Open(s, nil)
		if err != nil {
			t.Fatal(err)
		}
		item := m.items[0]
		if item.NameTemplate != DefaultNameTemplate || item.Revision != 3 || item.Key != "same-key" || item.CurrentRevision != "existing-publication" {
			t.Fatalf("migration changed publication or key: %+v", item)
		}
		if !reflect.DeepEqual(m.items[1], previous[1]) {
			t.Fatal("custom template changed")
		}
	}
}
