package subscription

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/optimizer"
	"github.com/liyw0205/edgepick/internal/region"
)

// Preview is a read-only candidate publication and its comparison to the current publication.
// It never changes a Subscription's CurrentRevision or writes publication files.
type Preview struct {
	SubscriptionID         string                        `json:"subscriptionId"`
	ConfigRevision         int64                         `json:"configRevision"`
	SubscriptionRevision   int64                         `json:"subscriptionRevision"`
	Sources                []SnapshotReference           `json:"sources"`
	Nodes                  []Node                        `json:"nodes"`
	Additions              []Node                        `json:"additions"`
	Removals               []Node                        `json:"removals"`
	Regions                map[string]int                `json:"regions"`
	PreviousRegions        map[string]int                `json:"previousRegions"`
	MeanLatencyMs          float64                       `json:"meanLatencyMs"`
	PreviousMeanLatencyMs  float64                       `json:"previousMeanLatencyMs"`
	DownloadCoverage       float64                       `json:"downloadCoveragePercent"`
	PreviousCoverage       float64                       `json:"previousDownloadCoveragePercent"`
	DropPercent            float64                       `json:"dropPercent"`
	WSVerificationRequired bool                          `json:"wsVerificationRequired"`
	WSVerificationPending  int                           `json:"wsVerificationPending"`
	ConfirmationRequired   bool                          `json:"confirmationRequired"`
	Diagnostics            *model.PublicationDiagnostics `json:"diagnostics"`
}

// BuildPreview computes the candidate set with the same filter/rank/retention rules
// used by publication. Snapshot order follows sub.ProfileIDs, as in Generate.
func BuildPreview(sub Subscription, cfg config.Config, snapshots []model.Snapshot, current Publication, confirmed bool) (Preview, error) {
	if err := validateQualityPolicy(sub); err != nil {
		return Preview{}, err
	}
	target, err := ResolveSubscriptionTarget(cfg, sub)
	if err != nil {
		return Preview{}, err
	}
	cfg.Edgetunnel = target
	if len(snapshots) != len(sub.ProfileIDs) {
		return Preview{}, errors.New("preview requires one saved snapshot per selected profile")
	}
	p := Preview{SubscriptionID: sub.ID, ConfigRevision: cfg.Revision, SubscriptionRevision: sub.Revision, Regions: map[string]int{}, PreviousRegions: map[string]int{}, Diagnostics: &model.PublicationDiagnostics{MinimumNodes: sub.MinimumNodes, MaxResultAgeHours: sub.MaxResultAgeHours}, WSVerificationRequired: cfg.Optimization.VerifyWSBeforePublish || sub.QualityPolicy == "strict"}
	metric, inherit := sub.SortMetric, sub.SortMetric == "" || sub.SortMetric == "inherit"
	if inherit {
		metric = ""
	}
	limits := map[string]config.Optimization{}
	all := []model.Result{}
	for i, snapshot := range snapshots {
		profile := sub.ProfileIDs[i]
		if snapshot.ProfileID != "" && snapshot.ProfileID != profile {
			return Preview{}, fmt.Errorf("snapshot profile mismatch for %s", profile)
		}
		if sub.MaxResultAgeHours > 0 && (snapshot.FinishedAt.IsZero() || time.Since(snapshot.FinishedAt) > time.Duration(sub.MaxResultAgeHours)*time.Hour) {
			return Preview{}, fmt.Errorf("saved results for %s exceed the configured maximum age", profile)
		}
		p.Sources = append(p.Sources, SnapshotReference{ProfileID: profile, RunID: snapshot.RunID, FinishedAt: snapshot.FinishedAt, SortMetric: snapshot.SortMetric, ConfigRevision: snapshot.ConfigRevision})
		if snapshot.Parameters != nil {
			limits[profile] = snapshot.Parameters.Optimization
		}
		if inherit {
			if !optimizer.ValidMetric(snapshot.SortMetric) {
				return Preview{}, fmt.Errorf("saved results for %s have unknown sort metric", profile)
			}
			if metric != "" && metric != snapshot.SortMetric {
				return Preview{}, errors.New("saved profiles use different sort metrics; select an explicit subscription sort metric")
			}
			metric = snapshot.SortMetric
		}
		for _, r := range snapshot.Results {
			p.Diagnostics.Candidates++
			if r.Download != nil && (r.Download.State == "passed" || r.Download.State == "failed") {
				p.Diagnostics.DownloadMeasured++
			}
			r.Source, r.Region = profile, region.Name(r.Colo)
			if !qualityPasses(sub, r) || !r.TraceVerified || (sub.Family == "ipv4" && !r.IP.Is4()) || (sub.Family == "ipv6" && !r.IP.Is6()) || (sub.Scheme != "all" && sub.Scheme != r.Scheme) {
				continue
			}
			all = append(all, r)
		}
	}
	if p.Diagnostics.Candidates > 0 {
		p.Diagnostics.CoveragePercent = float64(p.Diagnostics.DownloadMeasured) * 100 / float64(p.Diagnostics.Candidates)
	}
	sort.SliceStable(all, func(i, j int) bool { return subscriptionLess(all[i], all[j], metric, inherit, sub.QualityPolicy) })
	seen, pc, rc, names := map[string]bool{}, map[string]int{}, map[string]map[string]int{}, map[string]bool{"EdgePick": true, "Auto": true, "direct": true}
	for _, r := range all {
		key := r.IP.Unmap().String() + "/" + r.Scheme
		if seen[key] {
			continue
		}
		lim := limits[r.Source]
		if lim.TopN > 0 && pc[r.Source] >= lim.TopN {
			continue
		}
		if rc[r.Source] == nil {
			rc[r.Source] = map[string]int{}
		}
		if lim.PerRegionLimit > 0 && rc[r.Source][r.Region] >= lim.PerRegionLimit {
			continue
		}
		seen[key] = true
		pc[r.Source]++
		rc[r.Source][r.Region]++
		base := nodeName(sub, r, len(p.Nodes)+1)
		name := base
		for suffix := 2; names[name]; suffix++ {
			name = fmt.Sprintf("%s#%d", base, suffix)
		}
		names[name] = true
		sni := cfg.Edgetunnel.ServerName
		if sni == "" {
			sni = cfg.Edgetunnel.Host
		}
		n := Node{Name: name, Address: r.IP.Unmap().String(), Port: r.Port, UUID: cfg.Edgetunnel.UUID, TLS: r.Scheme == "https", ServerName: sni, Host: cfg.Edgetunnel.Host, Path: cfg.Edgetunnel.WSPath, Source: r.Source, Region: r.Region, Latency: r.LatencyMeanMs(), SortMetric: metric, DownloadMiBps: downloadSpeed(r)}
		if metric != bandwidthMetric {
			n.SortValue = optimizer.Metric(r, metric)
		}
		p.Nodes = append(p.Nodes, n)
		if len(p.Nodes) >= sub.NodeLimit {
			break
		}
	}
	if p.Diagnostics.Candidates > 0 {
		p.DownloadCoverage = p.Diagnostics.CoveragePercent
	}
	p.Diagnostics.Nodes = len(p.Nodes)
	if p.WSVerificationRequired {
		p.WSVerificationPending = len(p.Nodes)
	}
	p.PreviousCoverage = coverage(current)
	p.PreviousMeanLatencyMs, p.PreviousRegions = measureNodes(current.Nodes)
	p.MeanLatencyMs, p.Regions = measureNodes(p.Nodes)
	old := map[string]Node{}
	for _, n := range current.Nodes {
		old[nodeKey(n)] = n
	}
	newSet := map[string]bool{}
	for _, n := range p.Nodes {
		k := nodeKey(n)
		newSet[k] = true
		if _, ok := old[k]; !ok {
			p.Additions = append(p.Additions, n)
		}
	}
	for k, n := range old {
		if !newSet[k] {
			p.Removals = append(p.Removals, n)
		}
	}
	if len(current.Nodes) > 0 && len(p.Nodes) < len(current.Nodes) {
		p.DropPercent = float64(len(current.Nodes)-len(p.Nodes)) * 100 / float64(len(current.Nodes))
	}
	p.ConfirmationRequired = sub.MaxDropPercent > 0 && p.DropPercent > float64(sub.MaxDropPercent)
	if p.ConfirmationRequired && !confirmed {
		return p, errors.New("preview node-count drop exceeds maxDropPercent; explicit confirmation required")
	}
	return p, nil
}

// PreviewPublication loads current saved inputs and compares them without
// writing a publication or changing the subscription's current revision.
func (m *Manager) PreviewPublication(c config.Config, id string) (Preview, error) {
	var item Subscription
	for _, candidate := range m.List() {
		if candidate.ID == id {
			item = candidate
			break
		}
	}
	if item.ID == "" {
		return Preview{}, errors.New("subscription not found")
	}
	snapshots := make([]model.Snapshot, 0, len(item.ProfileIDs))
	for _, profile := range item.ProfileIDs {
		snapshot, err := m.Results(profile, "")
		if err != nil {
			return Preview{}, fmt.Errorf("no saved results for %s", profile)
		}
		snapshots = append(snapshots, snapshot)
	}
	var current Publication
	if item.CurrentRevision != "" {
		if err := m.store.ReadJSON("subscriptions/"+id+"/"+item.CurrentRevision+".json", &current); err != nil {
			return Preview{}, errors.New("current publication is unavailable; previous revision remains unchanged")
		}
	}
	return BuildPreview(item, c, snapshots, current, true)
}

// PreviewCurrent confirms that a previously acknowledged preview still refers
// to the current subscription revision, configuration, and saved snapshots.
func (m *Manager) PreviewCurrent(c config.Config, id string, preview Preview) bool {
	if preview.SubscriptionID != id || preview.ConfigRevision != c.Revision {
		return false
	}
	var item Subscription
	for _, candidate := range m.List() {
		if candidate.ID == id {
			item = candidate
			break
		}
	}
	if item.ID == "" || item.Revision != preview.SubscriptionRevision {
		return false
	}
	snapshots := make([]model.Snapshot, 0, len(item.ProfileIDs))
	for _, profile := range item.ProfileIDs {
		snapshot, err := m.Results(profile, "")
		if err != nil {
			return false
		}
		snapshots = append(snapshots, snapshot)
	}
	return preview.Current(c.Revision, item.Revision, snapshots)
}

// PreviewCurrent reports whether the saved preview inputs still match publication inputs.
func (p Preview) Current(configRevision, subscriptionRevision int64, snapshots []model.Snapshot) bool {
	if p.ConfigRevision != configRevision || p.SubscriptionRevision != subscriptionRevision || len(p.Sources) != len(snapshots) {
		return false
	}
	for i, ref := range p.Sources {
		if snapshots[i].RunID != ref.RunID || snapshots[i].ConfigRevision != ref.ConfigRevision || (snapshots[i].ProfileID != "" && snapshots[i].ProfileID != ref.ProfileID) {
			return false
		}
	}
	return true
}

func nodeKey(n Node) string { return fmt.Sprintf("%s/%d/%t", n.Address, n.Port, n.TLS) }
func measureNodes(nodes []Node) (float64, map[string]int) {
	var total float64
	regions := map[string]int{}
	for _, n := range nodes {
		total += n.Latency
		regions[n.Region]++
	}
	if len(nodes) > 0 {
		total /= float64(len(nodes))
	}
	return total, regions
}
func coverage(p Publication) float64 {
	if p.Diagnostics != nil {
		return p.Diagnostics.CoveragePercent
	}
	measured := 0
	for _, n := range p.Nodes {
		if n.DownloadMiBps != nil {
			measured++
		}
	}
	if len(p.Nodes) == 0 {
		return 0
	}
	return float64(measured) * 100 / float64(len(p.Nodes))
}
