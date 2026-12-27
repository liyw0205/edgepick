package subscription

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/jobs"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
	"go.yaml.in/yaml/v3"
)

func TestGenerationPreservesOptimizationExport(t *testing.T) {
	for _, profile := range []string{"official", "relay"} {
		for _, existing := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/existing=%v", profile, existing), func(t *testing.T) {
				s, err := store.Open(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				var results []model.Result
				for i := 1; i <= 100; i++ {
					results = append(results, model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr(fmt.Sprintf("192.0.2.%d", i)), Port: 443, Scheme: "https"}, Colo: "HKG", TraceVerified: true, TCPMeanMs: float64(i)})
				}
				original := jobs.Export(results)
				if existing {
					if err := s.Write("ip_test.txt", original); err != nil {
						t.Fatal(err)
					}
				}
				m, err := Open(s, func(string, string) (model.Snapshot, error) {
					return model.Snapshot{SortMetric: "tcpMeanMs", Results: results}, nil
				})
				if err != nil {
					t.Fatal(err)
				}
				m.Verify = func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error { return nil }
				c := config.Default()
				c.Optimization.ActiveProfile = profile
				c.Edgetunnel.Host = "worker.example.com"
				c.Edgetunnel.UUID = "00000000-0000-4000-8000-000000000001"
				for _, limit := range []int{50, 5} {
					if limit != 50 {
						for _, item := range m.List() {
							if item.ID == profile {
								item.NodeLimit = limit
								item.Family = "ipv4"
								item.Scheme = "https"
								if _, err := m.Save(item, false); err != nil {
									t.Fatal(err)
								}
								break
							}
						}
					}
					item, err := m.Generate(context.Background(), c, profile)
					if err != nil || item.NodeCount != limit {
						t.Fatalf("limit=%d: publication=%+v err=%v", limit, item, err)
					}
					got, err := s.Read("ip_test.txt", 1<<20)
					if existing && (err != nil || string(got) != string(original)) {
						t.Fatalf("subscription limit=%d changed the 100-result optimization export", limit)
					}
					if !existing && !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("subscription generated an optimization export: %v", err)
					}
				}
			})
		}
	}
}

func TestStructuredEncodingAndSelection(t *testing.T) {
	n := Node{Name: "中文 \"quoted\" \\ test", Address: "2001:db8::1", Port: 8443, UUID: "00000000-0000-4000-8000-000000000001", TLS: true, Host: "worker.example.com", ServerName: "tls.example.com", Path: "/a b/中文?ed=2048&x=a=b"}
	uri := URI(n)
	u, err := url.Parse(uri)
	if err != nil || u.Hostname() != n.Address || u.Query().Get("path") != n.Path || u.Fragment != n.Name || u.Query().Get("sni") != n.ServerName {
		t.Fatalf("URI roundtrip: %s %v", uri, err)
	}
	encoded, _, _ := Encode([]Node{n}, "v2ray")
	raw, err := base64.StdEncoding.DecodeString(string(encoded))
	if err != nil || string(raw) != uri+"\n" {
		t.Fatal("Base64 roundtrip")
	}
	clash, _, err := Encode([]Node{n}, "clash")
	var doc map[string]any
	if err != nil || yaml.Unmarshal(clash, &doc) != nil {
		t.Fatal("YAML encoding")
	}
	proxies := doc["proxies"].([]any)
	proxy := proxies[0].(map[string]any)
	if proxy["name"] != n.Name || proxy["ws-opts"].(map[string]any)["path"] != n.Path {
		t.Fatal("YAML escaped fields changed")
	}
	n.TLS = false
	data, _, err := Encode([]Node{n}, "singbox")
	if err != nil || json.Unmarshal(data, &doc) != nil {
		t.Fatal("sing-box JSON")
	}
	outs := doc["outbounds"].([]any)
	if _, ok := outs[2].(map[string]any)["tls"]; ok {
		t.Fatal("HTTP node contains TLS")
	}
	if strings.Contains(URI(n), "sni=") {
		t.Fatal("HTTP URI includes SNI")
	}
	for _, tc := range []struct {
		path, format, ua, want string
		bad                    bool
	}{{"/sub", "", "mihomo/1.19", "clash", false}, {"/sub", "uri", "sing-box", "vless", false}, {"/sub", "", "curl/8", "v2ray", false}, {"/clash", "v2ray", "", "", true}, {"/sub", "invalid", "", "", true}, {"/sub", "", "Clash/1.18", "", true}, {"/sub", "vless", "Clash/1.18", "", true}, {"/singbox", "", "v2rayNG", "singbox", false}} {
		got, e := SelectFormat(tc.path, tc.format, tc.ua)
		if (e != nil) != tc.bad || got != tc.want {
			t.Errorf("selection %+v: %s %v", tc, got, e)
		}
	}
}

func TestPublicationRotationAndFailurePreservesRevision(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	results := []model.Result{{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}, TraceVerified: true, TCPMeanMs: 5}, {Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 8443, Scheme: "https"}, TraceVerified: true, TCPMeanMs: 3}, {Candidate: model.Candidate{IP: netip.MustParseAddr("2001:db8::1"), Port: 80, Scheme: "http"}, TraceVerified: true, TCPMeanMs: 4}}
	m, err := Open(s, func(string, string) (model.Snapshot, error) {
		return model.Snapshot{SortMetric: "tcpMeanMs", Results: results}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	m.Verify = func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error { return nil }
	c := config.Default()
	c.Optimization.VerifyWSBeforePublish = true
	if _, err = m.Generate(context.Background(), c, "official"); err == nil {
		t.Fatal("missing credentials accepted")
	}
	c.Edgetunnel.Host = "worker.example.com"
	c.Edgetunnel.UUID = "00000000-0000-4000-8000-000000000001"
	item, err := m.Generate(context.Background(), c, "official")
	if err != nil || item.NodeCount != 2 || item.Key != "" {
		t.Fatalf("publication %+v %v", item, err)
	}
	links, _ := m.Links("official", "http://192.0.2.10:19199")
	u, _ := url.Parse(links["sub"])
	key := u.Query().Get("token")
	sub, ok := m.Authorize(key)
	if !ok {
		t.Fatal("subscription key rejected")
	}
	body, _, etag, err := m.Content(sub, "vless")
	if err != nil || etag == "" || !strings.Contains(string(body), ":8443") {
		t.Fatal("published content missing fastest port")
	}
	m.Verify = func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error {
		return errors.New("failed WS")
	}
	if _, err = m.Generate(context.Background(), c, "official"); err == nil {
		t.Fatal("failed WS publication succeeded")
	}
	current, _ := m.Authorize(key)
	if current.CurrentRevision != item.CurrentRevision {
		t.Fatal("failure replaced revision")
	}
	if err = m.Rotate("official"); err != nil {
		t.Fatal(err)
	}
	if _, ok = m.Authorize(key); ok {
		t.Fatal("rotated key accepted")
	}
	if m.List()[0].Key != "" {
		t.Fatal("list leaked key")
	}
}

func TestPublicationQualityGatesPreserveCurrentRevision(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	finished := time.Now().UTC()
	snapshot := model.Snapshot{RunID: "quality", FinishedAt: finished, SortMetric: "tcpMeanMs", Results: []model.Result{
		{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}, TraceVerified: true, TCPMeanMs: 5},
		{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.2"), Port: 443, Scheme: "https"}, TraceVerified: true, TCPMeanMs: 10},
	}}
	m, err := Open(s, func(string, string) (model.Snapshot, error) { return snapshot, nil })
	if err != nil {
		t.Fatal(err)
	}
	c := config.Default()
	c.Edgetunnel.Host, c.Edgetunnel.UUID = "worker.example.net", "12345678-1234-4234-8234-123456789abc"
	c.Optimization.VerifyWSBeforePublish = false
	key := m.Settings()[0].Key
	item, err := m.Generate(context.Background(), c, "official")
	if err != nil {
		t.Fatal(err)
	}
	previous, err := s.Read("subscriptions/official/"+item.CurrentRevision+".json", 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	updated := m.List()[0]
	updated.MinimumNodes = 2
	if _, err = m.Save(updated, false); err != nil {
		t.Fatal(err)
	}
	c.Optimization.VerifyWSBeforePublish = true
	m.Verify = func(_ context.Context, candidate model.Candidate, _ config.Optimization, _ config.Edgetunnel) error {
		if candidate.IP.String() == "192.0.2.2" {
			return errors.New("fixture WS failure")
		}
		return nil
	}
	if _, err = m.Generate(context.Background(), c, "official"); err == nil || !strings.Contains(err.Error(), "minimum is 2") {
		t.Fatalf("minimum node gate did not reject partial WS success: %v", err)
	}
	current, ok := m.Authorize(key)
	if !ok || current.CurrentRevision != item.CurrentRevision {
		t.Fatal("minimum node gate changed current pointer")
	}
	after, err := s.Read("subscriptions/official/"+item.CurrentRevision+".json", 8<<20)
	if err != nil || string(after) != string(previous) {
		t.Fatal("minimum node gate changed existing publication")
	}

	updated = m.List()[0]
	updated.MinimumNodes = 0
	updated.MaxResultAgeHours = 1
	if _, err = m.Save(updated, false); err != nil {
		t.Fatal(err)
	}
	snapshot.FinishedAt = time.Now().Add(-2 * time.Hour)
	if _, err = m.Generate(context.Background(), c, "official"); err == nil || !strings.Contains(err.Error(), "maximum age") {
		t.Fatalf("stale result gate did not reject publication: %v", err)
	}
	current, ok = m.Authorize(key)
	if !ok || current.CurrentRevision != item.CurrentRevision {
		t.Fatal("stale result gate changed current pointer")
	}
	after, err = s.Read("subscriptions/official/"+item.CurrentRevision+".json", 8<<20)
	if err != nil || string(after) != string(previous) {
		t.Fatal("stale result gate changed existing publication")
	}
}
