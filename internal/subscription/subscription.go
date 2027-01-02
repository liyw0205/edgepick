package subscription

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/maintenance"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/optimizer"
	"github.com/liyw0205/edgepick/internal/probe"
	"github.com/liyw0205/edgepick/internal/region"
	"github.com/liyw0205/edgepick/internal/store"
)

type Subscription struct {
	ID                 string                        `json:"id"`
	Name               string                        `json:"name"`
	NameTemplate       string                        `json:"nameTemplate"`
	ProfileIDs         []string                      `json:"profileIds"`
	Family             string                        `json:"family"`
	Scheme             string                        `json:"scheme"`
	NodeLimit          int                           `json:"nodeLimit"`
	MinimumNodes       int                           `json:"minimumNodes"`
	MaxResultAgeHours  int                           `json:"maxResultAgeHours"`
	SortMetric         string                        `json:"sortMetric,omitempty"`
	QualityPolicy      string                        `json:"qualityPolicy,omitempty"`
	IncludeRegions     []string                      `json:"includeRegions,omitempty"`
	Ports              []int                         `json:"ports,omitempty"`
	MinDownloadMiBps   float64                       `json:"minDownloadMiBps,omitempty"`
	MaxLatencyMs       float64                       `json:"maxLatencyMs,omitempty"`
	MaxLossPercent     *float64                      `json:"maxLossPercent,omitempty"`
	MinCoveragePercent int                           `json:"minCoveragePercent,omitempty"`
	MaxDropPercent     int                           `json:"maxDropPercent,omitempty"`
	TargetID           string                        `json:"targetId,omitempty"`
	NetworkID          string                        `json:"networkId,omitempty"`
	Revision           int64                         `json:"revision"`
	CurrentRevision    string                        `json:"currentRevision"`
	NodeCount          int                           `json:"nodeCount"`
	GeneratedAt        *time.Time                    `json:"generatedAt,omitempty"`
	Key                string                        `json:"key,omitempty"`
	GenerationReport   *model.PublicationDiagnostics `json:"generationReport,omitempty"`
}
type Publication struct {
	ID                   string                        `json:"id"`
	CreatedAt            time.Time                     `json:"createdAt"`
	ConfigRevision       int64                         `json:"configRevision"`
	SubscriptionRevision int64                         `json:"subscriptionRevision,omitempty"`
	MinimumNodes         int                           `json:"minimumNodes,omitempty"`
	MaxResultAgeHours    int                           `json:"maxResultAgeHours,omitempty"`
	SortMetric           string                        `json:"sortMetric,omitempty"`
	Sources              []SnapshotReference           `json:"sources,omitempty"`
	Nodes                []Node                        `json:"nodes"`
	Files                map[string][]byte             `json:"files"`
	Diagnostics          *model.PublicationDiagnostics `json:"diagnostics,omitempty"`
}
type SnapshotReference struct {
	ProfileID      string    `json:"profileId"`
	RunID          string    `json:"runId"`
	FinishedAt     time.Time `json:"finishedAt"`
	SortMetric     string    `json:"sortMetric,omitempty"`
	ConfigRevision int64     `json:"configRevision"`
}
type Manager struct {
	mu               sync.Mutex
	generateMu       sync.Mutex
	store            *store.Store
	items            []Subscription
	Results          func(string, string) (model.Snapshot, error)
	Verify           func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error
	Blocked          func() bool
	Maintenance      *maintenance.Coordinator
	active           atomic.Bool
	wsCache          *wsVerdictCache
	wsRevision       int64
	progressMu       sync.Mutex
	progressID       string
	progressCancel   context.CancelFunc
	progressReport   *model.PublicationDiagnostics
	progressSnapshot *model.PublicationDiagnostics
}

func Open(s *store.Store, results func(string, string) (model.Snapshot, error)) (*Manager, error) {
	m := &Manager{store: s, Results: results, Verify: (probe.Prober{}).VerifyWS, wsCache: newWSCache()}
	if err := s.ReadJSON("state/subscriptions.json", &m.items); errors.Is(err, os.ErrNotExist) {
		for _, id := range []string{"official", "relay"} {
			m.items = append(m.items, Subscription{ID: id, Name: "EdgePick " + id, NameTemplate: DefaultNameTemplate, ProfileIDs: []string{id}, Family: "dual", Scheme: "all", NodeLimit: 50, Revision: 1, Key: store.Secret()})
		}
		if err = m.persist(); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	changed := false
	for i := range m.items {
		if m.items[i].NameTemplate == "{source}#{name}#{region}#{ip}#{latency}" {
			m.items[i].NameTemplate = DefaultNameTemplate
			m.items[i].Revision++
			changed = true
		}
	}
	if changed {
		if err := m.persist(); err != nil {
			return nil, err
		}
	}
	return m, nil
}
func (m *Manager) persist() error { return m.store.WriteJSON("state/subscriptions.json", m.items) }
func cloneItem(s Subscription, secret bool) Subscription {
	if s.SortMetric == "" {
		s.SortMetric = "inherit"
	}
	if s.NameTemplate == "" {
		s.NameTemplate = DefaultNameTemplate
	}
	s.ProfileIDs = append([]string{}, s.ProfileIDs...)
	s.IncludeRegions = append([]string{}, s.IncludeRegions...)
	s.Ports = append([]int{}, s.Ports...)
	if !secret {
		s.Key = ""
	}
	return s
}
func (m *Manager) List() []Subscription {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Subscription, len(m.items))
	for i, s := range m.items {
		out[i] = cloneItem(s, false)
	}
	return out
}

const bandwidthMetric = "downloadMiBps"

func valid(s Subscription) error {
	if err := validateQualityPolicy(s); err != nil {
		return err
	}
	if s.SortMetric != "" && s.SortMetric != "inherit" && s.SortMetric != bandwidthMetric && !optimizer.ValidMetric(s.SortMetric) {
		return errors.New("invalid subscription sort metric")
	}
	if err := validateTemplate(s.NameTemplate); err != nil {
		return err
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`).MatchString(s.ID) || len(s.Name) < 1 || len(s.Name) > 128 || strings.ContainsAny(s.Name, "\r\n\x00") || s.NodeLimit < 1 || s.NodeLimit > 1000 {
		return errors.New("invalid subscription ID, name or node limit")
	}
	if s.MinimumNodes < 0 || s.MinimumNodes > s.NodeLimit || s.MaxResultAgeHours < 0 || s.MaxResultAgeHours > 87600 {
		return errors.New("minimum nodes must not exceed node limit; result age must be 0..87600 hours")
	}
	if s.Family != "dual" && s.Family != "ipv4" && s.Family != "ipv6" {
		return errors.New("invalid family")
	}
	if s.Scheme != "all" && s.Scheme != "http" && s.Scheme != "https" {
		return errors.New("invalid scheme")
	}
	if len(s.ProfileIDs) < 1 || len(s.ProfileIDs) > 2 {
		return errors.New("select one or two profiles")
	}
	seen := map[string]bool{}
	for _, p := range s.ProfileIDs {
		if (p != "official" && p != "relay") || seen[p] {
			return errors.New("invalid profile")
		}
		seen[p] = true
	}
	return nil
}
func (m *Manager) Save(s Subscription, create bool) (Subscription, error) {
	s.GenerationReport = nil
	if s.NameTemplate == "" {
		s.NameTemplate = DefaultNameTemplate
	}
	if err := valid(s); err != nil {
		return Subscription{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, old := range m.items {
		if old.ID != s.ID {
			continue
		}
		if create || s.Revision != old.Revision {
			return Subscription{}, errors.New("subscription revision conflict")
		}
		s.Key = old.Key
		s.CurrentRevision = old.CurrentRevision
		s.NodeCount = old.NodeCount
		s.GeneratedAt = old.GeneratedAt
		s.Revision++
		m.items[i] = s
		if err := m.persist(); err != nil {
			m.items[i] = old
			return Subscription{}, err
		}
		return cloneItem(s, false), nil
	}
	if !create {
		return Subscription{}, os.ErrNotExist
	}
	if len(m.items) >= 32 {
		return Subscription{}, errors.New("subscription limit reached")
	}
	s.Key = store.Secret()
	s.Revision = 1
	s.CurrentRevision = ""
	s.GeneratedAt = nil
	s.NodeCount = 0
	m.items = append(m.items, s)
	if err := m.persist(); err != nil {
		m.items = m.items[:len(m.items)-1]
		return Subscription{}, err
	}
	return cloneItem(s, false), nil
}
func (m *Manager) Rotate(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, s := range m.items {
		if s.ID == id {
			m.items[i].Key = store.Secret()
			m.items[i].Revision++
			if err := m.persist(); err != nil {
				m.items[i] = s
				return err
			}
			return nil
		}
	}
	return os.ErrNotExist
}

func (m *Manager) Delete(id string) error {
	if id == "official" || id == "relay" {
		return errors.New("built-in subscriptions cannot be deleted")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, item := range m.items {
		if item.ID == id {
			before := append([]Subscription{}, m.items...)
			m.items = append(m.items[:i], m.items[i+1:]...)
			if err := m.persist(); err != nil {
				m.items = before
				return err
			}
			return nil
		}
	}
	return os.ErrNotExist
}
func (m *Manager) Links(id, base string) (map[string]string, error) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("select a valid public HTTP(S) origin")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.items {
		if s.ID == id {
			out := map[string]string{}
			for _, format := range []string{"sub", "v2ray", "clash", "singbox", "vless"} {
				v := *u
				v.Path = "/" + format
				v.RawQuery = url.Values{"token": {s.Key}}.Encode()
				out[format] = v.String()
			}
			return out, nil
		}
	}
	return nil, os.ErrNotExist
}
func (m *Manager) Authorize(key string) (Subscription, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.items {
		if len(key) == 64 && subtle.ConstantTimeCompare([]byte(key), []byte(s.Key)) == 1 {
			return cloneItem(s, true), true
		}
	}
	return Subscription{}, false
}
func (m *Manager) Content(s Subscription, format string) ([]byte, string, string, error) {
	if s.CurrentRevision == "" {
		return nil, "", "", errors.New("subscription has not been generated")
	}
	var p Publication
	if err := m.store.ReadJSON("subscriptions/"+s.ID+"/"+s.CurrentRevision+".json", &p); err != nil {
		return nil, "", "", err
	}
	data, ok := p.Files[format]
	if !ok {
		return nil, "", "", errors.New("format unavailable")
	}
	sum := sha256.Sum256(data)
	contentType := "text/plain; charset=utf-8"
	if format == "clash" {
		contentType = "application/yaml; charset=utf-8"
	}
	if format == "singbox" {
		contentType = "application/json; charset=utf-8"
	}
	return data, contentType, `"` + hex.EncodeToString(sum[:]) + `"`, nil
}

func downloadSpeed(r model.Result) *float64 {
	if r.Download == nil || r.Download.State != "passed" {
		return nil
	}
	return &r.Download.MiBps
}

func subscriptionLess(a, b model.Result, metric string, inherit bool, policy string) bool {
	if policy == "quality" || policy == "strict" {
		if a.LossPercent != b.LossPercent {
			return a.LossPercent < b.LossPercent
		}
		if x, y := downloadSpeed(a), downloadSpeed(b); (x == nil) != (y == nil) {
			return x != nil
		} else if x != nil && *x != *y {
			return *x > *y
		}
	} else if policy == "balanced" {
		if a.TraceVerified != b.TraceVerified {
			return a.TraceVerified
		}
		if x, y := downloadSpeed(a), downloadSpeed(b); (x == nil) != (y == nil) {
			return x != nil
		}
	}
	if inherit {
		return optimizer.Less(a, b, metric)
	}
	if metric == bandwidthMetric {
		x, y := downloadSpeed(a), downloadSpeed(b)
		if (x == nil) != (y == nil) {
			return x != nil
		}
		if x != nil && *x != *y {
			return *x > *y
		}
		metric = "tcpMeanMs"
	}
	// Explicit latency ordering must not inherit the download-first tier.
	// Clear only the local copies, preserving measurements for names and details.
	a.Download, b.Download = nil, nil
	return optimizer.Less(a, b, metric)
}

// Generate always performs fresh checks when enabled for automatic publication.
func (m *Manager) Generate(ctx context.Context, c config.Config, id string) (Subscription, error) {
	return m.generate(ctx, c, id, false, false, "")
}

// GenerateFromSaved allows manual retries to reuse WS results. An explicit
// recheck verifies this request even if the saved default is off.
func (m *Manager) GenerateFromSaved(ctx context.Context, c config.Config, id string, forceVerify bool) (Subscription, error) {
	return m.GenerateFromSavedWithConfirmation(ctx, c, id, forceVerify, false)
}

// GenerateFromSavedWithConfirmation includes explicit acknowledgement of a
// configured projected node-count drop while preserving the legacy entry point.
func (m *Manager) GenerateFromSavedWithConfirmation(ctx context.Context, c config.Config, id string, forceVerify, confirmDrop bool) (Subscription, error) {
	if forceVerify {
		c.Optimization.VerifyWSBeforePublish = true
	}
	return m.generate(ctx, c, id, !forceVerify, confirmDrop, "")
}

// GenerateForHealthRepair regenerates from the existing saved candidate pool
// while the coordinator holds its exclusive health-repair lease.
func (m *Manager) GenerateForHealthRepair(ctx context.Context, c config.Config, id string) (Subscription, error) {
	return m.GenerateForHealthRepairExcluding(ctx, c, id, nil)
}

// GenerateForHealthRepairExcluding regenerates only from the saved candidate
// pool, omitting endpoints that failed the completed health check.
func (m *Manager) GenerateForHealthRepairExcluding(ctx context.Context, c config.Config, id string, failedEndpoints []string) (Subscription, error) {
	c.Optimization.VerifyWSBeforePublish = true
	return m.generate(ctx, c, id, false, true, "health-repair", failedEndpoints)
}

// Switch the publication pointer only after all four formats are saved.
func (m *Manager) generate(ctx context.Context, c config.Config, id string, reuseWS, confirmDrop bool, repairLease string, failedEndpoints ...[]string) (out Subscription, err error) {
	var release func()
	if repairLease != "" {
		release, err = m.Maintenance.WorkRepair(repairLease)
	} else {
		release, err = m.Maintenance.Work()
	}
	if err != nil {
		return Subscription{}, err
	}
	defer release()
	exclude := map[string]bool{}
	if len(failedEndpoints) > 0 {
		for _, key := range failedEndpoints[0] {
			exclude[key] = true
		}
	}
	report := &model.PublicationDiagnostics{}
	defer func() { out.GenerationReport = report }()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	m.generateMu.Lock()
	defer m.generateMu.Unlock()
	if err := ctx.Err(); err != nil {
		return Subscription{}, err
	}
	m.progressMu.Lock()
	m.progressID, m.progressCancel, m.progressReport, m.progressSnapshot = id, cancel, report, report.Clone()
	m.progressMu.Unlock()
	defer func() {
		m.progressMu.Lock()
		if m.progressID == id {
			m.progressID, m.progressCancel, m.progressReport, m.progressSnapshot = "", nil, nil, nil
		}
		m.progressMu.Unlock()
	}()
	m.active.Store(true)
	defer m.active.Store(false)
	if repairLease == "" && m.Blocked != nil && m.Blocked() {
		return Subscription{}, errors.New("software update or configuration restore is running")
	}
	m.mu.Lock()
	var s Subscription
	for _, item := range m.items {
		if item.ID == id {
			s = cloneItem(item, true)
			break
		}
	}
	m.mu.Unlock()
	if s.ID == "" {
		return s, os.ErrNotExist
	}
	target, targetErr := ResolveSubscriptionTarget(c, s)
	if targetErr != nil {
		return s, targetErr
	}
	c.Edgetunnel = target
	if c.Edgetunnel.Host == "" || c.Edgetunnel.UUID == "" {
		return s, errors.New("configure HOST and UUID for the selected connection target before generating subscriptions")
	}
	if m.wsRevision != c.Revision {
		m.wsCache.invalidate()
		m.wsRevision = c.Revision
	}
	report.MinimumNodes, report.MaxResultAgeHours = s.MinimumNodes, s.MaxResultAgeHours
	var results []model.Result
	previewSnapshots := make([]model.Snapshot, 0, len(s.ProfileIDs))
	var sources []SnapshotReference
	limits := map[string]config.Optimization{}
	metric := s.SortMetric
	inherit := metric == "inherit" || metric == ""
	if inherit {
		metric = ""
	}
	for _, profile := range s.ProfileIDs {
		snapshot, err := m.Results(profile, "")
		if err != nil {
			return s, fmt.Errorf("no saved results for %s", profile)
		}
		previewSnapshots = append(previewSnapshots, snapshot)
		if s.MaxResultAgeHours > 0 {
			age := time.Since(snapshot.FinishedAt)
			if snapshot.FinishedAt.IsZero() || age > time.Duration(s.MaxResultAgeHours)*time.Hour {
				return s, fmt.Errorf("saved results for %s exceed the configured maximum age; previous revision preserved", profile)
			}
		}
		sources = append(sources, SnapshotReference{ProfileID: profile, RunID: snapshot.RunID, FinishedAt: snapshot.FinishedAt, SortMetric: snapshot.SortMetric, ConfigRevision: snapshot.ConfigRevision})
		if snapshot.Parameters != nil {
			limits[profile] = snapshot.Parameters.Optimization
		}
		if inherit {
			if !optimizer.ValidMetric(snapshot.SortMetric) {
				return s, fmt.Errorf("saved results for %s have unknown sort metric; select an explicit subscription sort metric (TCP for legacy compatibility)", profile)
			}
			if metric != "" && metric != snapshot.SortMetric {
				return s, errors.New("saved profiles use different sort metrics; select an explicit subscription sort metric")
			}
			metric = snapshot.SortMetric
		}
		for _, r := range snapshot.Results {
			if exclude[r.Key()] {
				continue
			}
			report.Candidates++
			if r.Download != nil && (r.Download.State == "passed" || r.Download.State == "failed") {
				report.DownloadMeasured++
			}
			r.Source = profile
			r.Region = region.Name(r.Colo)
			if !qualityPasses(s, r) {
				report.QualityFiltered++
				continue
			}
			if !r.TraceVerified || s.Family == "ipv4" && !r.IP.Is4() || s.Family == "ipv6" && !r.IP.Is6() || s.Scheme != "all" && s.Scheme != r.Scheme {
				report.Filtered++
				continue
			}
			results = append(results, r)
		}
	}
	if s.MaxDropPercent > 0 && s.CurrentRevision != "" {
		var current Publication
		if err := m.store.ReadJSON("subscriptions/"+s.ID+"/"+s.CurrentRevision+".json", &current); err != nil {
			return s, errors.New("cannot verify node-count protection because the current publication is unavailable")
		}
		if _, err := BuildPreview(s, c, previewSnapshots, current, confirmDrop); err != nil {
			return s, err
		}
	}
	if report.Candidates > 0 {
		report.CoveragePercent = float64(report.DownloadMeasured) * 100 / float64(report.Candidates)
	}
	m.updateProgress(report)
	sort.SliceStable(results, func(i, j int) bool {
		return subscriptionLess(results[i], results[j], metric, inherit, s.QualityPolicy)
	})
	// Only distinct, WS-valid nodes consume profile and regional retention slots.
	profileCounts, regionCounts := map[string]int{}, map[string]map[string]int{}
	seen := map[string]bool{}
	names := map[string]bool{"EdgePick": true, "Auto": true, "direct": true}
	nodes := []Node{}
	sni := c.Edgetunnel.ServerName
	if sni == "" {
		sni = c.Edgetunnel.Host
	}
	addNode := func(r model.Result) {
		ip := r.IP.Unmap().String()
		key := ip + "/" + r.Scheme
		if seen[key] {
			return
		}
		options := limits[r.Source]
		if options.TopN > 0 && profileCounts[r.Source] >= options.TopN {
			return
		}
		if regionCounts[r.Source] == nil {
			regionCounts[r.Source] = map[string]int{}
		}
		if options.PerRegionLimit > 0 && regionCounts[r.Source][r.Region] >= options.PerRegionLimit {
			return
		}
		seen[key] = true
		profileCounts[r.Source]++
		regionCounts[r.Source][r.Region]++
		baseName := nodeName(s, r, len(nodes)+1)
		name := baseName
		for suffix := 2; names[name]; suffix++ {
			name = fmt.Sprintf("%s#%d", baseName, suffix)
		}
		names[name] = true
		node := Node{Name: name, Address: ip, Port: r.Port, UUID: c.Edgetunnel.UUID, TLS: r.Scheme == "https", ServerName: sni, Host: c.Edgetunnel.Host, Path: c.Edgetunnel.WSPath, Source: r.Source, Region: r.Region, Latency: r.LatencyMeanMs(), SortMetric: metric, DownloadMiBps: downloadSpeed(r)}
		if metric != bandwidthMetric {
			node.SortValue = optimizer.Metric(r, metric)
		}
		nodes = append(nodes, node)
	}
	var wsStarted time.Time
	if c.Optimization.VerifyWSBeforePublish || s.QualityPolicy == "strict" {
		wsStarted = time.Now()
		round := verificationRound(ctx)
		namespace := CacheNamespace(s.TargetID, s.NetworkID)
		// Merge hits and live checks in rank order, not completion order.
		report.Diagnostics = &model.ProbeDiagnostics{}
		// WS verification only needs a fast handshake, so cap its timeouts below
		// the full latency-probe values to cut the slow-endpoint tail.
		verifyOptions := c.Optimization
		if verifyOptions.ProbeTimeoutMs > 3000 {
			verifyOptions.ProbeTimeoutMs = 3000
		}
		if verifyOptions.ConnectTimeoutMs > 1500 {
			verifyOptions.ConnectTimeoutMs = 1500
		}
		batch := max(c.Optimization.Workers, s.NodeLimit)
		if batch < 1 {
			batch = 1
		}
		type verified struct {
			r        model.Result
			ok       bool
			err      error
			cached   bool
			roundHit bool
		}
		for start := 0; start < len(results) && len(nodes) < s.NodeLimit; start += batch {
			group := results[start:min(start+batch, len(results))]
			out := make([]verified, len(group))
			work := make(chan int)
			var wg sync.WaitGroup
			for w := 0; w < c.Optimization.Workers && w < len(group); w++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for i := range work {
						r := group[i]
						var err error
						cached := false
						roundHit := false
						if round != nil {
							err, roundHit = round.get(r, c.Edgetunnel, round.now(), namespace)
						} else if reuseWS && s.QualityPolicy != "strict" {
							err, cached = m.wsCache.get(r, c.Edgetunnel, m.wsCache.now(), namespace)
						}
						if !cached && !roundHit {
							err = m.Verify(ctx, r.Candidate, verifyOptions, c.Edgetunnel)
							if ctx.Err() == nil {
								m.wsCache.put(r, c.Edgetunnel, err, m.wsCache.now(), namespace)
								if round != nil {
									round.put(r, c.Edgetunnel, err, round.now(), namespace)
								}
							}
						}
						r.WSVerified = err == nil
						out[i] = verified{r, err == nil, err, cached, roundHit}
					}
				}()
			}
			aborted := false
			for i := range group {
				select {
				case work <- i:
				case <-ctx.Done():
					aborted = true
				}
				if aborted {
					break
				}
			}
			close(work)
			wg.Wait()
			for _, v := range out {
				if !v.r.IP.IsValid() {
					continue
				}
				report.WSAttempted++
				if v.ok {
					report.WSPassed++
				}
				if v.cached {
					report.WSCached++
					continue
				}
				if v.roundHit {
					report.WSRoundReused++
					continue
				}
				report.WSHandshakes++
				optimizer.RecordProbe(report.Diagnostics, v.r.Candidate, nil, v.err)
			}
			m.updateProgress(report)
			for _, v := range out {
				if !v.ok {
					continue
				}
				addNode(v.r)
				if len(nodes) >= s.NodeLimit {
					break
				}
			}
			if ctx.Err() != nil {
				return s, ctx.Err()
			}
		}
	} else {
		for _, r := range results {
			addNode(r)
			if len(nodes) >= s.NodeLimit {
				break
			}
		}
	}
	if !wsStarted.IsZero() && report.WSAttempted > 0 {
		report.WSElapsedMs = float64(time.Since(wsStarted)) / float64(time.Millisecond)
	}
	report.Nodes = len(nodes)
	m.updateProgress(report)
	if len(nodes) == 0 {
		return s, errors.New("no nodes passed subscription filters and WS verification; previous revision preserved")
	}
	if s.MinimumNodes > 0 && len(nodes) < s.MinimumNodes {
		return s, fmt.Errorf("only %d nodes passed subscription filters; minimum is %d; previous revision preserved", len(nodes), s.MinimumNodes)
	}
	// The projected count is only an upper bound when WS checks are enabled.
	if !confirmDrop && s.MaxDropPercent > 0 && s.NodeCount > len(nodes) && (s.NodeCount-len(nodes))*100 > s.NodeCount*s.MaxDropPercent {
		return s, fmt.Errorf("node count fell from %d to %d after verification; previous revision preserved", s.NodeCount, len(nodes))
	}
	// WS verification can take long enough for a previously fresh snapshot to expire.
	if s.MaxResultAgeHours > 0 {
		for _, source := range sources {
			if time.Since(source.FinishedAt) > time.Duration(s.MaxResultAgeHours)*time.Hour {
				return s, fmt.Errorf("saved results for %s exceeded the maximum age during verification; previous revision preserved", source.ProfileID)
			}
		}
	}
	now := time.Now().UTC()
	p := Publication{ID: now.Format("20060102T150405") + "-" + store.Secret()[:12], CreatedAt: now, ConfigRevision: c.Revision, Nodes: nodes, Files: map[string][]byte{}}
	p.SubscriptionRevision = s.Revision
	p.MinimumNodes = s.MinimumNodes
	p.MaxResultAgeHours = s.MaxResultAgeHours
	p.SortMetric = metric
	p.Sources = sources
	p.Diagnostics = report
	for _, format := range []string{"vless", "v2ray", "clash", "singbox"} {
		data, _, err := Encode(nodes, format)
		if err != nil {
			return s, err
		}
		p.Files[format] = data
	}
	if err := m.store.WriteJSON("subscriptions/"+s.ID+"/"+p.ID+".json", p); err != nil {
		return s, err
	}
	if ctx.Err() != nil {
		return s, ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	index := -1
	for i, item := range m.items {
		if item.ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return s, os.ErrNotExist
	}
	if m.items[index].Revision != s.Revision {
		return s, errors.New("subscription changed during generation; retry")
	}
	old := s
	s.CurrentRevision = p.ID
	s.NodeCount = len(nodes)
	s.GeneratedAt = &now
	s.Revision++
	m.items[index] = s
	if err := m.persist(); err != nil {
		m.items[index] = old
		return old, err
	}
	return cloneItem(s, false), nil
}

func (m *Manager) Busy() bool { return m.active.Load() }
