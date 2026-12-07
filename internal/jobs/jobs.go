package jobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/optimizer"
	"github.com/liyw0205/edgepick/internal/probe"
	"github.com/liyw0205/edgepick/internal/region"
	"github.com/liyw0205/edgepick/internal/source"
	"github.com/liyw0205/edgepick/internal/store"
)

var ErrBusy = errors.New("another optimization is running")

type Job struct {
	ID                   string             `json:"id"`
	ProfileID            string             `json:"profileId"`
	State                string             `json:"state"`
	Stage                string             `json:"stage"`
	ConfigRevision       int64              `json:"configRevision"`
	StartedAt            time.Time          `json:"startedAt"`
	FinishedAt           *time.Time         `json:"finishedAt,omitempty"`
	Progress             optimizer.Progress `json:"progress"`
	Warnings             []string           `json:"warnings"`
	Error                string             `json:"error,omitempty"`
	ResultCount          int                `json:"resultCount"`
	ResultsSaved         bool               `json:"resultsSaved"`
	Publication          *Publication       `json:"publication,omitempty"`
	PublishSubscriptions bool               `json:"publishSubscriptions"`
	RequestKey           string             `json:"requestKey,omitempty"`
}
type Manager struct {
	mu        sync.Mutex
	store     *store.Store
	jobs      []Job
	active    string
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	closing   bool
	Probe     optimizer.ProbeFunc
	Fetcher   source.Fetcher
	OnPublish func(context.Context, config.Config, string, func([]PublicationItem) error) ([]PublicationItem, error)
	Families  func() (bool, bool)
	Blocked   func() bool
}

func Open(s *store.Store) (*Manager, error) {
	m := &Manager{store: s, Fetcher: source.Fetcher{Store: s}}
	m.Families = probe.NetworkFamilies
	if err := s.ReadJSON("state/jobs.json", &m.jobs); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for i := range m.jobs {
		if m.jobs[i].State == "running" || m.jobs[i].State == "queued" {
			now := time.Now().UTC()
			m.jobs[i].State = "interrupted"
			m.jobs[i].FinishedAt = &now
			m.jobs[i].Error = "service stopped before task completed"
			if m.jobs[i].Publication != nil {
				m.jobs[i].Publication.interrupt()
			}
		}
	}
	if err := m.persist(); err != nil {
		return nil, err
	}
	return m, nil
}
func (m *Manager) persist() error { return m.store.WriteJSON("state/jobs.json", m.jobs) }
func clone(j Job) Job {
	j.Warnings = append([]string{}, j.Warnings...)
	if j.Publication != nil {
		p := *j.Publication
		p.Items = append([]PublicationItem{}, p.Items...)
		j.Publication = &p
	}
	return j
}
func (m *Manager) List() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Job, len(m.jobs))
	for i, j := range m.jobs {
		out[len(out)-1-i] = clone(j)
	}
	return out
}
func (m *Manager) Active() string { m.mu.Lock(); defer m.mu.Unlock(); return m.active }
func (m *Manager) Get(id string) (Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.ID == id {
			return clone(j), true
		}
	}
	return Job{}, false
}
func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.ID == id {
			if m.active == id && m.cancel != nil {
				m.cancel()
			}
			return nil
		}
	}
	return os.ErrNotExist
}
func (m *Manager) Close() {
	m.mu.Lock()
	m.closing = true
	if m.cancel != nil {
		m.cancel()
	}
	m.mu.Unlock()
	m.wg.Wait()
}
func (m *Manager) Start(c config.Config, profile string, publish ...bool) (Job, error) {
	p := len(publish) > 0 && publish[0]
	return m.StartKey(c, profile, p, "")
}
func (m *Manager) StartKey(c config.Config, profile string, publish bool, key string) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Blocked != nil && m.Blocked() {
		return Job{}, errors.New("software update or configuration restore is running")
	}
	if key != "" {
		for _, j := range m.jobs {
			if j.RequestKey == key {
				return clone(j), nil
			}
		}
	}
	if m.closing {
		return Job{}, errors.New("service is shutting down")
	}
	if m.active != "" {
		return Job{}, ErrBusy
	}
	if _, ok := c.Profiles[profile]; !ok {
		return Job{}, errors.New("unknown profile")
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := Job{ID: time.Now().UTC().Format("20060102T150405") + "-" + store.Secret()[:12], ProfileID: profile, State: "running", Stage: "fetch", ConfigRevision: c.Revision, StartedAt: time.Now().UTC(), Warnings: []string{}}
	j.PublishSubscriptions = publish
	if publish {
		j.Publication = &Publication{State: "pending", Items: []PublicationItem{}}
	}
	j.RequestKey = key
	if j.PublishSubscriptions && (c.Edgetunnel.Host == "" || c.Edgetunnel.UUID == "") {
		cancel()
		return Job{}, errors.New("configure HOST and UUID before publishing subscriptions")
	}
	before := m.jobs
	m.jobs = append(m.jobs, clone(j))
	if len(m.jobs) > 100 {
		m.jobs = append([]Job{}, m.jobs[len(m.jobs)-100:]...)
	}
	if err := m.persist(); err != nil {
		m.jobs = before
		cancel()
		return Job{}, err
	}
	m.active = j.ID
	m.cancel = cancel
	m.wg.Add(1)
	go func() { defer m.wg.Done(); defer cancel(); m.run(ctx, c.Clone(), j) }()
	return clone(j), nil
}
func (m *Manager) edit(id string, fn func(*Job)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.jobs {
		if m.jobs[i].ID == id {
			fn(&m.jobs[i])
			return
		}
	}
}
func (m *Manager) finish(id string, err error, count int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.jobs {
		j := &m.jobs[i]
		if j.ID != id {
			continue
		}
		now := time.Now().UTC()
		j.FinishedAt = &now
		if !j.ResultsSaved || count > 0 {
			j.ResultCount = count
		}
		j.State = "succeeded"
		j.Stage = "done"
		if err != nil {
			j.State = "failed"
			if j.ResultsSaved {
				j.State = "partial"
			}
			j.Error = err.Error()
			if errors.Is(err, context.Canceled) {
				j.State = "cancelled"
			}
		}
		if j.Publication != nil && j.Publication.State == "pending" {
			j.Publication.State = "not_run"
		}
	}
	if persistErr := m.persist(); persistErr != nil {
		for i := range m.jobs {
			if m.jobs[i].ID == id {
				m.jobs[i].State = "failed"
				m.jobs[i].Error = "cannot persist final task status"
			}
		}
	}
	m.active = ""
	m.cancel = nil
}
func (m *Manager) run(ctx context.Context, c config.Config, j Job) {
	p := c.Profiles[j.ProfileID]
	options := c.Optimization
	probeFunc := m.Probe
	if probeFunc == nil {
		probeFunc = (probe.Prober{}).Probe
	}
	seed := time.Now().UnixNano()
	var warnings []string
	ipv4, ipv6 := true, true
	if m.Families != nil {
		ipv4, ipv6 = m.Families()
	}
	if p.Family == "ipv4" && !ipv4 || p.Family == "ipv6" && !ipv6 {
		m.finish(j.ID, errors.New("no route for selected address family; previous results preserved"), 0)
		return
	}
	var candidates []model.Candidate
	selected := map[string]bool{}
	for _, id := range p.SourceIDs {
		selected[id] = true
	}
	selectedSources := []config.Source{}
	for _, s := range c.Sources {
		if !s.Enabled || !selected[s.ID] {
			continue
		}
		if j.ProfileID == "official" && s.Kind != "official" {
			continue
		}
		if j.ProfileID == "relay" && s.Kind == "official" {
			continue
		}
		// Avoid downloading an unselected address family's official list.
		if s.ID == "official-v6" && p.Family == "ipv4" || s.ID == "official-v4" && p.Family == "ipv6" {
			continue
		}
		selectedSources = append(selectedSources, s)
	}
	if len(selectedSources) == 0 {
		m.finish(j.ID, errors.New("no enabled sources selected; previous results preserved"), 0)
		return
	}
	sourceLimit := options.CandidateLimitPerFamily
	if j.ProfileID == "relay" {
		sourceLimit = (options.CandidateLimitPerFamily + len(selectedSources) - 1) / len(selectedSources)
	}
	if sourceLimit < 1 {
		sourceLimit = 1
	}
	for _, s := range selectedSources {
		parsed, warning, err := m.Fetcher.Load(ctx, s, p, sourceLimit, seed)
		if err != nil {
			if ctx.Err() != nil {
				m.finish(j.ID, ctx.Err(), 0)
				return
			}
			warnings = append(warnings, s.Name+": "+err.Error())
			continue
		}
		if warning != "" {
			warnings = append(warnings, s.Name+": "+warning)
		}
		if len(parsed.Diagnostics) > 0 {
			warnings = append(warnings, fmt.Sprintf("%s: ignored %d invalid entries", s.Name, len(parsed.Diagnostics)))
		}
		for _, candidate := range parsed.Candidates {
			if !ipv4 && candidate.IP.Is4() || !ipv6 && candidate.IP.Is6() {
				continue
			}
			candidates = append(candidates, candidate)
		}
	}
	if p.Family == "dual" {
		if !ipv4 {
			warnings = append(warnings, "IPv4 route unavailable; IPv4 candidates skipped")
		}
		if !ipv6 {
			warnings = append(warnings, "IPv6 route unavailable; IPv6 candidates skipped")
		}
	}
	candidates = source.LimitFamilies(candidates, options.CandidateLimitPerFamily, seed)
	if len(candidates) == 0 {
		m.edit(j.ID, func(job *Job) { job.Warnings = warnings })
		m.finish(j.ID, errors.New("no candidates; previous results preserved"), 0)
		return
	}
	m.edit(j.ID, func(job *Job) { job.Stage = "probe"; job.Warnings = warnings; job.Progress.Total = len(candidates) })
	results, err := optimizer.Run(ctx, candidates, options, probeFunc, func(p optimizer.Progress) { m.edit(j.ID, func(job *Job) { job.Progress = p }) })
	if err != nil {
		m.finish(j.ID, err, 0)
		return
	}
	results = optimizer.Rank(results, options.SortMetric, options.TopN, options.PerRegionLimit)
	if len(results) == 0 {
		m.finish(j.ID, errors.New("no endpoint passed validation; previous results preserved"), 0)
		return
	}
	if ctx.Err() != nil {
		m.finish(j.ID, ctx.Err(), 0)
		return
	}
	m.edit(j.ID, func(job *Job) { job.Stage = "publish" })
	for i := range results {
		results[i].Region = region.Name(results[i].Colo)
		results[i].Source = j.ProfileID
	}
	snapshot := model.Snapshot{RunID: j.ID, ProfileID: j.ProfileID, ConfigRevision: c.Revision, StartedAt: j.StartedAt, FinishedAt: time.Now().UTC(), Seed: seed, Total: len(candidates), Results: results, Warnings: warnings}
	snapshot.SortMetric = options.SortMetric
	snapshot.Parameters = &model.RunParameters{Optimization: options, Profile: p}
	if err = m.publish(ctx, snapshot); err != nil {
		m.finish(j.ID, err, 0)
		return
	}
	var publicationErr error
	if j.PublishSubscriptions {
		publicationErr = m.publishSubscriptions(ctx, c, j)
	}
	if j.ProfileID == c.Optimization.ActiveProfile {
		if err = m.store.Write("ip_test.txt", Export(results)); err != nil {
			m.edit(j.ID, func(job *Job) { job.Warnings = append(job.Warnings, "cannot write ip_test.txt") })
		}
	}
	m.finish(j.ID, publicationErr, len(results))
}

func (m *Manager) publishSubscriptions(ctx context.Context, c config.Config, j Job) error {
	report := func(items []PublicationItem) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		for i := range m.jobs {
			if m.jobs[i].ID == j.ID {
				m.jobs[i].Stage = "subscriptions"
				m.jobs[i].Publication = &Publication{State: "running", Items: append([]PublicationItem{}, items...)}
				return m.persist()
			}
		}
		return os.ErrNotExist
	}
	var items []PublicationItem
	var err error
	if m.OnPublish != nil {
		items, err = m.OnPublish(ctx, c, j.ProfileID, report)
	}
	p := &Publication{Items: append([]PublicationItem{}, items...)}
	resultErr := p.complete()
	if err != nil {
		p.State = "failed"
		for i := range p.Items {
			if p.Items[i].State == "pending" || p.Items[i].State == "running" {
				p.Items[i].State = "not_run"
			}
		}
		resultErr = fmt.Errorf("IP results saved; subscription publication stopped: %w", err)
	}
	if ctx.Err() != nil && resultErr != nil {
		p.State = "cancelled"
		resultErr = fmt.Errorf("IP results saved; subscription publication cancelled: %w", ctx.Err())
	}
	m.edit(j.ID, func(job *Job) { job.Publication = p })
	return resultErr
}
func (m *Manager) publish(ctx context.Context, snapshot model.Snapshot) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	path := filepath.Join("results", snapshot.ProfileID, snapshot.RunID, "snapshot.json")
	if err := m.store.WriteJSON(path, snapshot); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := m.store.WriteJSON("state/"+snapshot.ProfileID+"-current.json", map[string]string{"runId": snapshot.RunID}); err != nil {
		return err
	}
	for i := range m.jobs {
		if m.jobs[i].ID == snapshot.RunID {
			m.jobs[i].Stage = "published"
			m.jobs[i].ResultsSaved = true
			m.jobs[i].ResultCount = len(snapshot.Results)
		}
	}
	return m.persist()
}
func (m *Manager) Results(profile, runID string) (model.Snapshot, error) {
	if profile != "official" && profile != "relay" {
		return model.Snapshot{}, errors.New("unknown profile")
	}
	if runID == "" {
		var pointer struct {
			RunID string `json:"runId"`
		}
		if err := m.store.ReadJSON("state/"+profile+"-current.json", &pointer); err != nil {
			return model.Snapshot{}, err
		}
		runID = pointer.RunID
	}
	if strings.ContainsAny(runID, "/\\.") || len(runID) > 64 || runID == "" {
		return model.Snapshot{}, errors.New("invalid run id")
	}
	var snapshot model.Snapshot
	err := m.store.ReadJSON(filepath.Join("results", profile, runID, "snapshot.json"), &snapshot)
	for i := range snapshot.Results {
		snapshot.Results[i].Region = region.Name(snapshot.Results[i].Colo)
		snapshot.Results[i].Source = profile
	}
	return snapshot, err
}
func (m *Manager) History(profile string) []string {
	if profile != "official" && profile != "relay" {
		return []string{}
	}
	entries, err := os.ReadDir(m.store.Path("results/" + profile))
	if err != nil {
		return []string{}
	}
	var ids []string
	for _, entry := range entries {
		if entry.IsDir() {
			ids = append(ids, entry.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	return ids
}
func Export(results []model.Result) []byte {
	var text strings.Builder
	for _, r := range results {
		fmt.Fprintf(&text, "%s#CF-%s-%.2fms\n", r.Address(), r.Colo, r.LatencyMeanMs())
	}
	return []byte(text.String())
}
