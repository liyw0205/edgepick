package health

import (
	"context"
	"encoding/json"
	"errors"
	"os"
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
	ID             string                  `json:"id"`
	ProfileID      string                  `json:"profileId"`
	RunID          string                  `json:"runId"`
	ConfigRevision int64                   `json:"configRevision"`
	State          string                  `json:"state"`
	StartedAt      time.Time               `json:"startedAt"`
	FinishedAt     *time.Time              `json:"finishedAt,omitempty"`
	LastSuccessAt  *time.Time              `json:"lastSuccessAt,omitempty"`
	Total          int                     `json:"total"`
	Passed         int                     `json:"passed"`
	Failed         int                     `json:"failed"`
	Cancelled      int                     `json:"cancelled"`
	Unfinished     int                     `json:"unfinished"`
	Diagnostics    *model.ProbeDiagnostics `json:"diagnostics,omitempty"`
	Error          string                  `json:"error,omitempty"`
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
	snapshot, err := m.jobs.Results(profile, "")
	if err != nil {
		return Summary{}, err
	}
	settings := c.Health.Effective()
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
	candidates, err := m.jobs.RetestCandidates(p, profile, snapshot.RunID, keys)
	if err != nil {
		return Summary{}, err
	}
	previous, existed := m.states[profile]
	state := Summary{ID: store.Secret()[:24], ProfileID: profile, RunID: snapshot.RunID, ConfigRevision: c.Revision, State: "running", StartedAt: time.Now().UTC(), Total: len(candidates), Unfinished: len(candidates), LastSuccessAt: previous.LastSuccessAt}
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
		_, probeErr := optimizer.Run(ctx, candidates, options, probe, func(p optimizer.Progress) { progress = p })
		m.mu.Lock()
		defer m.mu.Unlock()
		state.Passed, state.Failed, state.Cancelled = progress.Passed, progress.Failed, progress.Cancelled
		state.Unfinished = state.Total - progress.Done
		state.Diagnostics = progress.Diagnostics
		now := time.Now().UTC()
		state.FinishedAt = &now
		state.State = "succeeded"
		if state.Passed != state.Total {
			state.State = "degraded"
		}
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
		if state.State == "succeeded" {
			state.LastSuccessAt = &now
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
