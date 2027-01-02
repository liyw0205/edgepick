package health

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/jobs"
	"github.com/liyw0205/edgepick/internal/maintenance"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/optimizer"
	"github.com/liyw0205/edgepick/internal/store"
)

type Summary struct {
	ID                   string                  `json:"id"`
	ProfileID            string                  `json:"profileId"`
	RunID                string                  `json:"runId"`
	ConfigRevision       int64                   `json:"configRevision"`
	State                string                  `json:"state"`
	StartedAt            time.Time               `json:"startedAt"`
	FinishedAt           *time.Time              `json:"finishedAt,omitempty"`
	LastSuccessAt        *time.Time              `json:"lastSuccessAt,omitempty"`
	Total                int                     `json:"total"`
	Passed               int                     `json:"passed"`
	Failed               int                     `json:"failed"`
	Cancelled            int                     `json:"cancelled"`
	Unfinished           int                     `json:"unfinished"`
	Capability           string                  `json:"capability"`
	TraceVerified        bool                    `json:"traceVerified"`
	WSVerified           bool                    `json:"wsVerified"`
	ProxyTrafficMeasured bool                    `json:"proxyTrafficMeasured"`
	AvailabilityPercent  int                     `json:"availabilityPercent"`
	OverallOffline       bool                    `json:"overallOffline"`
	ConsecutiveFailures  int                     `json:"consecutiveFailures"`
	Alert                string                  `json:"alert,omitempty"`
	FailedEndpoints      []string                `json:"failedEndpoints,omitempty"`
	Diagnostics          *model.ProbeDiagnostics `json:"diagnostics,omitempty"`
	Error                string                  `json:"error,omitempty"`
	FallbackStatus       string                  `json:"fallbackStatus,omitempty"`
	ReoptimizeStatus     string                  `json:"reoptimizeStatus,omitempty"`
}

type Manager struct {
	mu          sync.Mutex
	store       *store.Store
	jobs        *jobs.Manager
	states      map[string]Summary
	active      string
	cancel      context.CancelFunc
	closing     bool
	wg          sync.WaitGroup
	Maintenance *maintenance.Coordinator
	Blocked     func() bool
	Probe       optimizer.ProbeFunc
	// PublishedCandidates, when set by the application, supplies the nodes from
	// current subscription publications rather than the optimizer ranking.
	PublishedCandidates func(profile string) ([]model.Candidate, error)
	// Fallback and Reoptimize are injectable integration points. They are called
	// only after a completed degraded check; nil means unsupported, never success.
	Fallback   func(context.Context, string, Summary) error
	Reoptimize func(context.Context, string, Summary) error
}

func Open(s *store.Store, j *jobs.Manager, coordinator *maintenance.Coordinator) (*Manager, error) {
	m := &Manager{store: s, jobs: j, states: map[string]Summary{}, Maintenance: coordinator}
	err := s.ReadJSON("state/health.json", &m.states)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if m.states == nil {
		m.states = map[string]Summary{}
	}
	changed := false
	for profile, state := range m.states {
		if state.State == "running" {
			now := time.Now().UTC()
			state.State = "interrupted"
			state.FinishedAt = &now
			state.Error = "service stopped during health check"
			m.states[profile] = state
			changed = true
		}
	}
	if changed {
		if err = m.persist(); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (m *Manager) persist() error { return m.store.WriteJSON("state/health.json", m.states) }

func applyOutcome(state *Summary, now time.Time, minimumPercent, consecutiveLimit int) {
	state.AvailabilityPercent = 0
	if state.Total > 0 {
		state.AvailabilityPercent = state.Passed * 100 / state.Total
	}
	state.OverallOffline = state.Passed == 0
	state.State = "succeeded"
	if state.AvailabilityPercent < minimumPercent {
		state.State = "degraded"
	}
	if state.State == "succeeded" {
		state.LastSuccessAt = &now
		state.ConsecutiveFailures = 0
		state.Alert = ""
	} else {
		state.ConsecutiveFailures++
		if state.ConsecutiveFailures >= consecutiveLimit {
			state.Alert = "health availability below configured threshold across consecutive runs"
		}
	}
}

func (m *Manager) States() map[string]Summary {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, _ := json.Marshal(m.states)
	out := map[string]Summary{}
	_ = json.Unmarshal(data, &out)
	return out
}

func (m *Manager) Start(c config.Config, profile string) (Summary, error) {
	release, err := m.Maintenance.Work()
	if err != nil {
		return Summary{}, err
	}
	started := false
	defer func() {
		if !started {
			release()
		}
	}()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing || m.active != "" || m.jobs.Active() != "" || m.Blocked != nil && m.Blocked() {
		return Summary{}, maintenance.ErrBusy
	}
	if err = c.Health.Validate(); err != nil {
		return Summary{}, err
	}
	p, ok := c.Profiles[profile]
	if !ok {
		return Summary{}, errors.New("unknown profile")
	}
	settings := c.Health.Effective()
	var candidates []model.Candidate
	runID := ""
	if m.PublishedCandidates != nil {
		candidates, err = m.PublishedCandidates(profile)
		if err != nil {
			return Summary{}, err
		}
	} else {
		// Snapshot fallback is compatibility behavior, not a claim that these
		// endpoints are the nodes users actually receive from subscriptions.
		snapshot, snapshotErr := m.jobs.Results(profile, "")
		if snapshotErr != nil {
			return Summary{}, snapshotErr
		}
		runID = snapshot.RunID
		keys := []string{}
		for _, result := range snapshot.Results {
			keys = append(keys, result.Key())
			if len(keys) >= settings.MaxEndpoints {
				break
			}
		}
		if len(keys) == 0 {
			return Summary{}, errors.New("no saved endpoints for health check")
		}
		candidates, err = m.jobs.RetestCandidates(p, profile, snapshot.RunID, keys)
		if err != nil {
			return Summary{}, err
		}
	}
	if len(candidates) > settings.MaxEndpoints {
		candidates = candidates[:settings.MaxEndpoints]
	}
	if len(candidates) == 0 {
		return Summary{}, errors.New("no published endpoints for health check")
	}
	previous, existed := m.states[profile]
	capability := "trace_endpoint_probe"
	if m.PublishedCandidates != nil {
		capability = "published_node_trace_probe"
	}
	state := Summary{ID: store.Secret()[:24], ProfileID: profile, RunID: runID, ConfigRevision: c.Revision, State: "running", StartedAt: time.Now().UTC(), Total: len(candidates), Unfinished: len(candidates), LastSuccessAt: previous.LastSuccessAt, Capability: capability, ConsecutiveFailures: previous.ConsecutiveFailures}
	m.states[profile] = state
	if err = m.persist(); err != nil {
		if existed {
			m.states[profile] = previous
		} else {
			delete(m.states, profile)
		}
		return Summary{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(settings.TimeoutSeconds)*time.Second)
	m.active, m.cancel = state.ID, cancel
	options := c.Optimization
	options.Samples = 1
	options.Workers = min(2, options.Workers)
	options.Download.Enabled = false
	probe := m.Probe
	if probe == nil {
		probe = m.jobs.Probe
	}
	started = true
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer release()
		defer cancel()
		var progress optimizer.Progress
		failed := map[string]bool{}
		var failedMu sync.Mutex
		check := func(ctx context.Context, candidate model.Candidate, options config.Optimization) (model.Result, error) {
			result, err := probe(ctx, candidate, options)
			if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				failedMu.Lock()
				failed[candidate.Key()] = true
				failedMu.Unlock()
			}
			return result, err
		}
		_, probeErr := optimizer.Run(ctx, candidates, options, check, func(p optimizer.Progress) { progress = p })
		m.mu.Lock()
		defer m.mu.Unlock()
		state.Passed, state.Failed, state.Cancelled = progress.Passed, progress.Failed, progress.Cancelled
		state.Unfinished = state.Total - progress.Done
		state.Diagnostics = progress.Diagnostics
		state.TraceVerified = progress.Passed > 0
		state.FailedEndpoints = make([]string, 0, len(failed))
		for endpoint := range failed {
			state.FailedEndpoints = append(state.FailedEndpoints, endpoint)
		}
		sort.Strings(state.FailedEndpoints)
		now := time.Now().UTC()
		state.FinishedAt = &now
		applyOutcome(&state, now, settings.MinimumAvailablePercent, settings.ConsecutiveFailures)
		if probeErr != nil {
			state.State = "failed"
			state.Error = "health probe failed"
		}
		if errors.Is(probeErr, context.Canceled) {
			state.State = "cancelled"
			state.Error = "health check cancelled"
		}
		if errors.Is(probeErr, context.DeadlineExceeded) {
			state.State = "timed_out"
			state.Error = "health check time budget exhausted"
		}
		// Repair integrations are deliberately opt-in and run only for a fully
		// completed degraded observation. The health work lease is atomically
		// exchanged for an exclusive repair lease before invoking callbacks.
		if probeErr == nil && state.State == "degraded" && !state.OverallOffline && (c.Health.FallbackEnabled || c.Health.ReoptimizeEnabled) {
			// End the shared health-work lease, then atomically request an
			// exclusive repair lease. If anything else entered the gap, Start
			// fails and no repair callback is run.
			release()
			repairRelease, leaseErr := m.Maintenance.Start("health-repair")
			if leaseErr != nil {
				if c.Health.FallbackEnabled {
					state.FallbackStatus = "skipped: maintenance busy"
				}
				if c.Health.ReoptimizeEnabled {
					state.ReoptimizeStatus = "skipped: maintenance busy"
				}
			} else {
				state.FallbackStatus, state.ReoptimizeStatus = runRepairs(ctx, c.Health, probeErr, m.Fallback, m.Reoptimize, profile, &state)
				repairRelease()
			}
		} else if state.OverallOffline {
			if c.Health.FallbackEnabled {
				state.FallbackStatus = "skipped: all endpoints offline; possible network outage"
			}
			if c.Health.ReoptimizeEnabled {
				state.ReoptimizeStatus = "skipped: all endpoints offline; possible network outage"
			}
		}
		m.states[profile] = state
		if err := m.persist(); err != nil {
			state.State = "failed"
			state.Error = "health summary could not be saved"
			m.states[profile] = state
		}
		m.active = ""
		m.cancel = nil
	}()
	return state, nil
}

func runRepairs(ctx context.Context, options config.HealthOptions, probeErr error, fallback, reoptimize func(context.Context, string, Summary) error, profile string, state *Summary) (string, string) {
	if probeErr != nil || state.State != "degraded" || ctx.Err() != nil {
		return "", ""
	}
	if state.OverallOffline {
		return "skipped: all endpoints offline; possible network outage", "skipped: all endpoints offline; possible network outage"
	}
	fallbackStatus, reoptimizeStatus := "", ""
	if options.FallbackEnabled {
		fallbackStatus = invokeRepair(ctx, fallback, profile, state)
	}
	if ctx.Err() != nil {
		return fallbackStatus, ""
	}
	if options.ReoptimizeEnabled {
		reoptimizeStatus = invokeRepair(ctx, reoptimize, profile, state)
	}
	return fallbackStatus, reoptimizeStatus
}

func invokeRepair(ctx context.Context, repair func(context.Context, string, Summary) error, profile string, state *Summary) string {
	if repair == nil {
		return "unsupported: no repair integration configured"
	}
	if err := repair(ctx, profile, *state); err != nil {
		message := "repair callback failed"
		if state.Error != "" {
			state.Error += "; "
		}
		state.Error += message + ": " + err.Error()
		return "failed"
	}
	// Callback completion is not evidence that availability recovered.
	return "callback_completed_recovery_unverified"
}

func (m *Manager) Cancel() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil {
		m.cancel()
	}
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
