package subscription

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/region"
)

const DefaultNameTemplate = "{name}#{region}#{source}#{ip}#{latency}"

var nameTokens = map[string]bool{"source": true, "name": true, "region": true, "ip": true, "latency": true, "tcp": true, "ttfb": true, "total": true, "download": true, "port": true, "index": true}

func validateTemplate(template string) error {
	if len(template) > 512 || template != "" && strings.TrimSpace(template) == "" || strings.IndexFunc(template, unicode.IsControl) >= 0 {
		return errors.New("node name template exceeds 512 bytes or contains control characters")
	}
	for rest := template; rest != ""; {
		i := strings.IndexAny(rest, "{}")
		if i < 0 {
			break
		}
		if rest[i] != '{' {
			return errors.New("invalid node name placeholder")
		}
		end := strings.IndexByte(rest[i:], '}')
		if end < 0 || !nameTokens[rest[i+1:i+end]] {
			return errors.New("unknown node name placeholder; use source, name, region, ip, latency, tcp, ttfb, total, download, port or index")
		}
		rest = rest[i+end+1:]
	}
	return nil
}

func nodeName(s Subscription, r model.Result, index int) string {
	template := s.NameTemplate
	if template == "" {
		template = DefaultNameTemplate
	}
	bandwidth := "未测速"
	if speed := downloadSpeed(r); speed != nil {
		bandwidth = fmt.Sprintf("%.2fMiB/s", *speed)
	}
	return strings.NewReplacer(
		"{source}", r.Source, "{name}", s.Name, "{region}", region.Name(r.Colo),
		"{ip}", r.IP.Unmap().String(), "{latency}", fmt.Sprintf("%.2fms", r.LatencyMeanMs()),
		"{tcp}", fmt.Sprintf("%.2fms", r.TCPMeanMs), "{ttfb}", fmt.Sprintf("%.2fms", r.TTFBMeanMs), "{total}", fmt.Sprintf("%.2fms", r.TotalMeanMs),
		"{download}", bandwidth, "{port}", strconv.Itoa(r.Port), "{index}", strconv.Itoa(index),
	).Replace(template)
}

type NodeInfo struct {
	Name          string   `json:"name"`
	Address       string   `json:"address"`
	Port          int      `json:"port"`
	Source        string   `json:"source"`
	Region        string   `json:"region"`
	Latency       *float64 `json:"latencyMs"`
	SortMetric    string   `json:"sortMetric,omitempty"`
	SortValue     *float64 `json:"sortValueMs"`
	DownloadMiBps *float64 `json:"downloadMiBps,omitempty"`
	TLS           bool     `json:"tls"`
	ServerName    string   `json:"serverName"`
	Host          string   `json:"host"`
	Path          string   `json:"path"`
}

func (m *Manager) Nodes(id string) ([]NodeInfo, string, error) {
	var sub Subscription
	for _, item := range m.List() {
		if item.ID == id {
			sub = item
			break
		}
	}
	if sub.ID == "" {
		return nil, "", errors.New("subscription not found")
	}
	if sub.CurrentRevision == "" {
		return []NodeInfo{}, "", nil
	}
	var publication Publication
	if err := m.store.ReadJSON("subscriptions/"+id+"/"+sub.CurrentRevision+".json", &publication); err != nil {
		return nil, "", err
	}
	out := make([]NodeInfo, 0, len(publication.Nodes))
	for _, n := range publication.Nodes {
		var latency *float64
		if n.Source != "" {
			latency = &n.Latency
		}
		if n.Source == "" {
			// Legacy publications lack measurement metadata; never borrow newer results.
			if len(sub.ProfileIDs) == 1 {
				n.Source = sub.ProfileIDs[0]
			}
		}
		if n.Region == "" {
			n.Region = "未知地区"
		}
		info := NodeInfo{Name: n.Name, Address: n.Address, Port: n.Port, Source: n.Source, Region: n.Region, Latency: latency, TLS: n.TLS, ServerName: n.ServerName, Host: n.Host, Path: n.Path, SortMetric: n.SortMetric, DownloadMiBps: n.DownloadMiBps}
		if n.SortMetric != "" && n.SortMetric != bandwidthMetric {
			info.SortValue = &n.SortValue
		}
		out = append(out, info)
	}
	return out, publication.ID, nil
}

type PublicationInfo struct {
	ID                   string                        `json:"id"`
	SortMetric           string                        `json:"sortMetric"`
	SubscriptionRevision int64                         `json:"subscriptionRevision"`
	MinimumNodes         int                           `json:"minimumNodes"`
	MaxResultAgeHours    int                           `json:"maxResultAgeHours"`
	Sources              []SnapshotReference           `json:"sources"`
	Diagnostics          *model.PublicationDiagnostics `json:"diagnostics,omitempty"`
}

func (m *Manager) PublicationInfo(id string) (PublicationInfo, error) {
	for _, sub := range m.List() {
		if sub.ID != id {
			continue
		}
		if sub.CurrentRevision == "" {
			return PublicationInfo{}, nil
		}
		var p Publication
		if err := m.store.ReadJSON("subscriptions/"+id+"/"+sub.CurrentRevision+".json", &p); err != nil {
			return PublicationInfo{}, err
		}
		return PublicationInfo{ID: p.ID, SortMetric: p.SortMetric, SubscriptionRevision: p.SubscriptionRevision, MinimumNodes: p.MinimumNodes, MaxResultAgeHours: p.MaxResultAgeHours, Sources: p.Sources, Diagnostics: p.Diagnostics}, nil
	}
	return PublicationInfo{}, errors.New("subscription not found")
}
