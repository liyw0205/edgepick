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
	"github.com/liyw0205/edgepick/internal/download"
	"github.com/liyw0205/edgepick/internal/maintenance"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/optimizer"
	"github.com/liyw0205/edgepick/internal/probe"
	"github.com/liyw0205/edgepick/internal/region"
	"github.com/liyw0205/edgepick/internal/source"
	"github.com/liyw0205/edgepick/internal/store"
)

var ErrBusy = errors.New("another optimization is running")

type Job struct {
	ID                   string                `json:"id"`
	OriginRunID          string                `json:"originRunId,omitempty"`
	RetestMode           string                `json:"retestMode,omitempty"`
	ResumedFromJobID     string                `json:"resumedFromJobId,omitempty"`
	DownloadResumeUntil  *time.Time            `json:"downloadResumeUntil,omitempty"`
	ProfileID            string                `json:"profileId"`
	State                string                `json:"state"`
	Stage                string                `json:"stage"`
	ConfigRevision       int64                 `json:"configRevision"`
	StartedAt            time.Time             `json:"startedAt"`
	FinishedAt           *time.Time            `json:"finishedAt,omitempty"`
	Progress             optimizer.Progress    `json:"progress"`
	Warnings             []string              `json:"warnings"`
	SourceReports        []model.SourceReport  `json:"sourceReports,omitempty"`
	Counts               *model.StageCounts    `json:"counts,omitempty"`
	Download             *model.DownloadReport `json:"download,omitempty"`
	Error                string                `json:"error,omitempty"`
	ResultCount          int                   `json:"resultCount"`
	ResultsSaved         bool                  `json:"resultsSaved"`
	Publication          *Publication          `json:"publication,omitempty"`
	PublishSubscriptions bool                  `json:"publishSubscriptions"`
	RequestKey           string                `json:"requestKey,omitempty"`
}
type Manager struct {
	mu          sync.Mutex
	store       *store.Store
	jobs        []Job
	active      string
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	closing     bool
	Probe       optimizer.ProbeFunc
	Fetcher     source.Fetcher
	Downloader  download.Tester
	OnPublish   func(context.Context, config.Config, string, func([]PublicationItem) error) ([]PublicationItem, error)
	Families    func() (bool, bool)
	Blocked     func() bool
	Maintenance *maintenance.Coordinator
	history     *optimizer.HistoryPool
}

func Open(s *store.Store) (*Manager, error) {
	m := &Manager{store: s, Fetcher: source.Fetcher{Store: s}, history: optimizer.NewHistoryPool(2048, 30*24*time.Hour)}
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
		if m.jobs[i].DownloadResumeUntil != nil {
			if _, err := m.loadDownloadCheckpoint(m.jobs[i].ID, m.jobs[i].ProfileID); err != nil || m.jobs[i].ResultsSaved {
				m.jobs[i].DownloadResumeUntil = nil
				_ = s.Remove(downloadCheckpointPath(m.jobs[i].ID))
			} else if m.jobs[i].State == "interrupted" {
				m.jobs[i].Stage = "download"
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
	if j.DownloadResumeUntil != nil {
		until := *j.DownloadResumeUntil
		j.DownloadResumeUntil = &until
	}
	j.Download = j.Download.Clone()
	j.Warnings = append([]string{}, j.Warnings...)
	j.SourceReports = model.CloneSourceReports(j.SourceReports)
	j.Progress = j.Progress.Clone()
	if j.Counts != nil {
		counts := *j.Counts
		j.Counts = &counts
	}
	if j.Publication != nil {
		p := *j.Publication
		p.Items = clonePublicationItems(p.Items)
		j.Publication = &p
	}
	return j
}

func (m *Manager) recordSourceReport(id string, report model.SourceReport) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.jobs {
		if m.jobs[i].ID == id {
			m.jobs[i].SourceReports = append(m.jobs[i].SourceReports, report)
			return m.persist()
		}
	}
	return os.ErrNotExist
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
	return m.start(c, profile, publish, key, "", nil, "", "", "")
}

// StartHealthReoptimization starts an explicitly requested replacement probe
// job under the health repair lease. The returned job remains observable in
// the standard jobs list.
func (m *Manager) StartHealthReoptimization(c config.Config, profile string) (Job, error) {
	return m.start(c, profile, false, "", "", nil, "", "", "health-repair")
}

// StartRetest uses only endpoints from an immutable saved snapshot.
func (m *Manager) StartRetest(c config.Config, profile, runID string, endpoints []string, publish bool) (Job, error) {
	return m.StartRetestMode(c, profile, runID, endpoints, publish, "replace")
}

// StartRetestMode verifies a fixed historical selection and applies the result
// using only (keep current pointer), merge (merge into the current snapshot),
// or replace (legacy behavior).
func (m *Manager) StartRetestMode(c config.Config, profile, runID string, endpoints []string, publish bool, mode string) (Job, error) {
	if runID == "" || len(endpoints) == 0 || len(endpoints) > 1000 {
		return Job{}, errors.New("retest requires a saved run and between 1 and 1000 endpoints")
	}
	if mode != "only" && mode != "merge" && mode != "replace" {
		return Job{}, errors.New("invalid retest mode")
	}
	if mode == "only" && publish {
		return Job{}, errors.New("only retest cannot publish subscriptions")
	}
	return m.start(c, profile, publish, "", runID, endpoints, "", mode, "")
}

func (m *Manager) start(c config.Config, profile string, publish bool, key, origin string, endpoints []string, resumeID, retestMode, repairLease string) (Job, error) {
	var release func()
	var err error
	if repairLease != "" {
		release, err = m.Maintenance.WorkRepair(repairLease)
	} else {
		release, err = m.Maintenance.Work()
	}
	if err != nil {
		return Job{}, err
	}
	started := false
	defer func() {
		if !started {
			release()
		}
	}()
	m.mu.Lock()
	defer m.mu.Unlock()
	if repairLease == "" && m.Blocked != nil && m.Blocked() {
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
	var checkpoint *downloadCheckpoint
	if resumeID != "" {
		found := false
		for _, previous := range m.jobs {
			if previous.ID == resumeID && previous.ProfileID == profile && previous.DownloadResumeUntil != nil && !previous.ResultsSaved && previous.State != "running" && previous.State != "queued" {
				found = true
			}
		}
		if !found {
			return Job{}, errors.New("task has no resumable download checkpoint")
		}
		checkpoint, err = m.loadDownloadCheckpoint(resumeID, profile)
		if err != nil {
			return Job{}, err
		}
		if !c.Optimization.Download.Enabled {
			return Job{}, errors.New("enable download testing before resuming")
		}
		if err := c.Optimization.Download.Validate(); err != nil {
			return Job{}, err
		}
		c = c.Clone()
		downloadOptions, activeProfile := c.Optimization.Download, c.Optimization.ActiveProfile
		verifyWS := c.Optimization.VerifyWSBeforePublish
		c.Optimization = checkpoint.Snapshot.Parameters.Optimization
		c.Optimization.Download, c.Optimization.ActiveProfile = downloadOptions, activeProfile
		c.Optimization.VerifyWSBeforePublish = verifyWS
		c.Profiles[profile] = checkpoint.Snapshot.Parameters.Profile
	}
	var candidates []model.Candidate
	if origin != "" {
		var err error
		candidates, err = m.retestCandidates(c.Profiles[profile], profile, origin, endpoints)
		if err != nil {
			return Job{}, err
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := Job{ID: time.Now().UTC().Format("20060102T150405") + "-" + store.Secret()[:12], ProfileID: profile, State: "running", Stage: "fetch", ConfigRevision: c.Revision, StartedAt: time.Now().UTC(), Warnings: []string{}, SourceReports: []model.SourceReport{}}
	j.PublishSubscriptions = publish
	j.OriginRunID = origin
	j.RetestMode = retestMode
	if origin != "" {
		j.Stage = "probe"
	}
	if checkpoint != nil {
		j.Stage, j.ResumedFromJobID = "download", resumeID
		j.OriginRunID = checkpoint.Snapshot.OriginRunID
		j.Warnings = append([]string{}, checkpoint.Snapshot.Warnings...)
		j.SourceReports = model.CloneSourceReports(checkpoint.Snapshot.SourceReports)
		j.Counts = checkpoint.Snapshot.Counts
		j.Progress = checkpoint.Progress.Clone()
	}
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
	if len(before) >= 100 {
		_ = m.store.Remove(downloadCheckpointPath(before[0].ID))
	}
	m.active = j.ID
	m.cancel = cancel
	m.wg.Add(1)
	started = true
	go func() {
		defer m.wg.Done()
		defer release()
		defer cancel()
		if checkpoint != nil {
			m.complete(ctx, c.Clone(), j, checkpoint.Snapshot, checkpoint.ProbedAt)
		} else {
			m.run(ctx, c.Clone(), j, candidates)
		}
	}()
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
func (m *Manager) run(ctx context.Context, c config.Config, j Job, candidates []model.Candidate) {
	p := c.Profiles[j.ProfileID]
	options := c.Optimization
	probeFunc := m.Probe
	if probeFunc == nil {
		probeFunc = (probe.Prober{}).Probe
	}
	seed := time.Now().UnixNano()
	var warnings []string
	if candidateHistoryEnabled(options.NetworkID) {
		warnings = append(warnings, "网络配置为手动选择；更换网络配置后请重新运行优化")
	}
	m.edit(j.ID, func(job *Job) { job.Counts = &model.StageCounts{} })
	ipv4, ipv6 := true, true
	if m.Families != nil {
		ipv4, ipv6 = m.Families()
	}
	if !ipv4 && !ipv6 || p.Family == "ipv4" && !ipv4 || p.Family == "ipv6" && !ipv6 {
		m.finish(j.ID, errors.New("所选地址族当前没有可用网络：已保留上次结果。请检查设备网络或切换 IPv4/IPv6 后重试。"), 0)
		return
	}
	var sourceReports []model.SourceReport
	if j.OriginRunID == "" {
		available := p
		if p.Family == "dual" {
			if !ipv4 {
				available.Family = "ipv6"
				warnings = append(warnings, "当前 IPv4 网络不可用，已跳过 IPv4 候选")
			} else if !ipv6 {
				available.Family = "ipv4"
				warnings = append(warnings, "当前 IPv6 网络不可用，已跳过 IPv6 候选")
			}
		}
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
			if s.ID == "official-v6" && available.Family == "ipv4" || s.ID == "official-v4" && available.Family == "ipv6" {
				continue
			}
			selectedSources = append(selectedSources, s)
		}
		if len(selectedSources) == 0 {
			m.finish(j.ID, errors.New("没有启用可用来源：已保留上次结果。请在来源设置中启用至少一个来源。"), 0)
			return
		}
		m.edit(j.ID, func(job *Job) { job.Counts.SourcesSelected = len(selectedSources) })
		// CIDR lists must be sampled before expanding to endpoints. Explicit
		// source rows are considered in full before the global family cap.
		prefixLimit := min(options.SourceCandidateLimit, options.CandidateLimitPerFamily)
		for i, s := range selectedSources {
			maxCacheAge := time.Duration(options.SourceCacheMaxAgeHours) * time.Hour
			parsed, warning, err := m.Fetcher.LoadForJob(ctx, s, available, options.SourceCandidateLimit, prefixLimit, seed+int64(i), maxCacheAge)
			m.edit(j.ID, func(job *Job) {
				if err == nil {
					job.Counts.SourcesSucceeded++
				} else {
					job.Counts.SourcesFailed++
				}
				if parsed.Report != nil && parsed.Report.CacheUsed {
					job.Counts.SourcesCached++
				}
				job.Counts.ParsedCandidates += parsed.Matched
			})
			if parsed.Report != nil {
				sourceReports = append(sourceReports, *parsed.Report)
				if reportErr := m.recordSourceReport(j.ID, *parsed.Report); reportErr != nil {
					m.finish(j.ID, fmt.Errorf("cannot persist source report: %w", reportErr), 0)
					return
				}
			}
			if err != nil {
				if ctx.Err() != nil {
					m.finish(j.ID, ctx.Err(), 0)
					return
				}
				warnings = append(warnings, s.Name+"："+err.Error())
				continue
			}
			if warning != "" {
				warnings = append(warnings, s.Name+"："+warning)
			}
			if len(parsed.Diagnostics) > 0 {
				warnings = append(warnings, fmt.Sprintf("%s：已跳过 %d 条无效记录", s.Name, len(parsed.Diagnostics)))
			}
			candidates = append(candidates, parsed.Candidates...)
		}
		candidates = source.LimitFamilies(candidates, options.CandidateLimitPerFamily, seed)
		if candidateHistoryEnabled(options.NetworkID) && m.history != nil {
			namespace := candidateHistoryNamespace(options.NetworkID, j.ProfileID)
			candidates = m.history.Mix(namespace, candidates, 0.20, time.Now().UTC())
		}
	}
	m.edit(j.ID, func(job *Job) { job.Counts.Candidates = len(candidates) })
	if len(candidates) == 0 {
		m.edit(j.ID, func(job *Job) { job.Warnings = warnings })
		message := "本次未获取到可用候选（已保留上次结果）"
		var details []string
		for _, warning := range warnings {
			if warning = strings.TrimSpace(warning); warning != "" {
				details = append(details, warning)
			}
		}
		if len(details) > 0 {
			message += "：" + strings.Join(details, "；")
		} else {
			message += "。请检查来源和连接目标后重试。"
		}
		m.finish(j.ID, errors.New(message), 0)
		return
	}
	m.edit(j.ID, func(job *Job) { job.Stage = "probe"; job.Warnings = warnings; job.Progress.Total = len(candidates) })
	results, err := optimizer.Run(ctx, candidates, options, probeFunc, func(p optimizer.Progress) {
		m.edit(j.ID, func(job *Job) {
			job.Progress = p
			job.Counts.ProbePassed, job.Counts.ProbeFailed, job.Counts.ProbeCancelled = p.Passed, p.Failed, p.Cancelled
		})
	})
	if err != nil {
		m.finish(j.ID, err, 0)
		return
	}
	if j.OriginRunID == "" && candidateHistoryEnabled(options.NetworkID) && m.history != nil {
		m.history.Add(candidateHistoryNamespace(options.NetworkID, j.ProfileID), candidates, time.Now().UTC())
	}
	measuredAt := time.Now().UTC()
	for i := range results {
		if results[i].MeasuredAt.IsZero() {
			results[i].MeasuredAt = measuredAt
		}
	}
	results = optimizer.Filter(results, p, options.SortMetric)
	m.edit(j.ID, func(job *Job) { job.Counts.QualityFiltered = job.Counts.ProbePassed - len(results) })
	finishedProbe, _ := m.Get(j.ID)
	snapshot := model.Snapshot{RunID: j.ID, ProfileID: j.ProfileID, ConfigRevision: c.Revision, StartedAt: j.StartedAt, Seed: seed, Total: len(candidates), Results: results, Warnings: warnings, SourceReports: sourceReports, OriginRunID: j.OriginRunID, Counts: finishedProbe.Counts, Diagnostics: finishedProbe.Progress.Diagnostics, Parameters: &model.RunParameters{Optimization: options, Profile: p}}
	m.complete(ctx, c, j, snapshot, time.Now().UTC())
}

// candidateHistoryNamespace keeps manually selected network profiles and
// optimizer profiles isolated without recording network secrets or fingerprints.
func candidateHistoryNamespace(networkID, profileID string) string {
	return "network:" + networkID + ":profile:" + profileID
}

func candidateHistoryEnabled(networkID string) bool { return networkID != "" }

func (m *Manager) complete(ctx context.Context, c config.Config, j Job, snapshot model.Snapshot, probedAt time.Time) {
	options, p := c.Optimization, c.Profiles[j.ProfileID]
	results := snapshot.Results
	snapshot.RunID, snapshot.ConfigRevision, snapshot.StartedAt = j.ID, c.Revision, j.StartedAt
	snapshot.ResumedFromJobID, snapshot.ProbeFinishedAt = j.ResumedFromJobID, probedAt
	snapshot.Parameters = &model.RunParameters{Optimization: options, Profile: p}
	var downloadReport *model.DownloadReport
	var err error
	if options.Download.Enabled {
		if len(results) > 0 {
			if err := m.saveDownloadCheckpoint(j.ID, snapshot, probedAt); err != nil {
				m.finish(j.ID, fmt.Errorf("cannot save download checkpoint: %w", err), 0)
				return
			}
		}
		m.edit(j.ID, func(job *Job) { job.Stage = "download" })
		results, downloadReport, err = m.Downloader.RunRanked(ctx, results, options.Download, options.SortMetric, func(report *model.DownloadReport) { m.edit(j.ID, func(job *Job) { job.Download = report }) })
		if err != nil {
			m.finish(j.ID, err, 0)
			return
		}
	}
	// Sample the full pool (download passes and untested backups) before TopN
	// and regional quotas, so WS failures can be replaced at publication time.
	publicationCandidates := optimizer.DownloadCandidates(results, options.SortMetric, 1000)
	results = optimizer.Rank(results, options.SortMetric, options.TopN, options.PerRegionLimit)
	m.edit(j.ID, func(job *Job) {
		job.Counts.Retained = len(results)
		job.Counts.Filtered = job.Counts.ProbePassed - len(results)
	})
	if len(results) == 0 {
		message := "没有端点通过最终校验（已保留上次结果）。请检查网络、端口和来源配置后重试。"
		if downloadReport != nil && downloadReport.Eligible > 0 {
			message = fmt.Sprintf("没有端点通过下载测试（已保留上次结果；%s）。请检查下载源和网络后重试。", downloadStopReason(downloadReport.StopReason))
		}
		m.finish(j.ID, errors.New(message), 0)
		return
	}
	if ctx.Err() != nil {
		m.finish(j.ID, ctx.Err(), 0)
		return
	}
	if j.OriginRunID != "" && j.RetestMode == "merge" {
		current, loadErr := m.Results(j.ProfileID, "")
		if loadErr != nil {
			m.finish(j.ID, errors.New("cannot merge retest: current results are unavailable"), 0)
			return
		}
		var old []model.Result
		if loadErr = m.store.ReadJSON(filepath.Join("results", j.ProfileID, current.RunID, "publication-candidates.json"), &old); loadErr != nil {
			old = current.Results
		}
		results = mergeRetestResults(old, results, options.SortMetric, options.TopN, options.PerRegionLimit)
		publicationCandidates = mergeRetestResults(old, publicationCandidates, options.SortMetric, 1000, 0)
	}
	m.edit(j.ID, func(job *Job) { job.Stage = "publish" })
	for i := range results {
		results[i].Region = region.Name(results[i].Colo)
		results[i].Source = j.ProfileID
	}
	snapshot.Results, snapshot.FinishedAt = results, time.Now().UTC()
	snapshot.Total = len(results)
	snapshot.SortMetric = options.SortMetric
	snapshot.OriginRunID = j.OriginRunID
	if options.Download.Enabled {
		snapshot.Parameters.Optimization.Download = options.Download.Effective()
	}
	snapshot.Parameters.Optimization.Download = snapshot.Parameters.Optimization.Download.Redacted()
	snapshot.Download = downloadReport
	finishedProbe, _ := m.Get(j.ID)
	snapshot.Counts, snapshot.Diagnostics = finishedProbe.Counts, finishedProbe.Progress.Diagnostics
	if j.OriginRunID != "" && j.RetestMode == "only" {
		if err = ctx.Err(); err == nil {
			err = m.store.WriteJSON(filepath.Join("results", j.ProfileID, j.ID, "snapshot.json"), snapshot)
		}
		if err != nil {
			m.finish(j.ID, err, 0)
			return
		}
		m.edit(j.ID, func(job *Job) {
			job.ResultsSaved = true
			job.DownloadResumeUntil = nil
		})
		_ = m.store.Remove(downloadCheckpointPath(j.ID))
		m.finish(j.ID, nil, len(results))
		return
	}
	if err = m.store.WriteJSON(filepath.Join("results", j.ProfileID, j.ID, "publication-candidates.json"), publicationCandidates); err != nil {
		m.finish(j.ID, err, 0)
		return
	}
	if err = m.publish(ctx, snapshot); err != nil {
		m.finish(j.ID, err, 0)
		return
	}
	m.edit(j.ID, func(job *Job) { job.DownloadResumeUntil = nil })
	_ = m.store.Remove(downloadCheckpointPath(j.ID))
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

func downloadStopReason(reason string) string {
	labels := map[string]string{
		"source_unavailable": "测速源预检失败", "no_endpoint_passed": "没有端点通过测试", "rate_limited": "测速源限流",
		"byte_budget": "达到任务流量上限", "time_budget": "达到任务时间上限", "candidate_limit": "达到候选测试数量上限",
		"cancelled": "任务已取消", "complete": "测速完成", "byte_limit": "达到单端点流量上限", "time_limit": "达到单端点采样时限",
	}
	if label, ok := labels[reason]; ok {
		return label
	}
	return "下载测试未通过"
}

func (m *Manager) publishSubscriptions(ctx context.Context, c config.Config, j Job) error {
	report := func(items []PublicationItem) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		for i := range m.jobs {
			if m.jobs[i].ID == j.ID {
				m.jobs[i].Stage = "subscriptions"
				m.jobs[i].Publication = &Publication{State: "running", Items: clonePublicationItems(items)}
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
	p := &Publication{Items: clonePublicationItems(items)}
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

// PublicationResults keeps backups eligible until WS verification has finished.
// Legacy snapshots without a candidate pool retain their original behavior.
func (m *Manager) PublicationResults(profile, runID string) (model.Snapshot, error) {
	snapshot, err := m.Results(profile, runID)
	if err != nil {
		return snapshot, err
	}
	var candidates []model.Result
	err = m.store.ReadJSON(filepath.Join("results", profile, snapshot.RunID, "publication-candidates.json"), &candidates)
	if errors.Is(err, os.ErrNotExist) {
		return snapshot, nil
	}
	if err != nil {
		return model.Snapshot{}, err
	}
	if len(candidates) == 0 || len(candidates) > 1000 {
		return model.Snapshot{}, errors.New("invalid publication candidate pool")
	}
	for _, candidate := range candidates {
		if !candidate.TraceVerified || candidate.Download != nil && candidate.Download.State != "passed" {
			return model.Snapshot{}, errors.New("unverified publication candidate")
		}
	}
	snapshot.Results = candidates
	return snapshot, nil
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
