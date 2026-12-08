package risk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/jobs"
	"github.com/liyw0205/edgepick/internal/maintenance"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

type Item struct {
	Endpoint  string          `json:"endpoint"`
	Candidate model.Candidate `json:"candidate"`
	State     string          `json:"state"`
	Info      *Info           `json:"info,omitempty"`
	CheckedAt *time.Time      `json:"checkedAt,omitempty"`
	ScoreAt   *time.Time      `json:"scoreAt,omitempty"`
	Cached    bool            `json:"cached"`
	Error     string          `json:"error,omitempty"`
}
type Task struct {
	ID          string     `json:"id"`
	ProfileID   string     `json:"profileId"`
	RunID       string     `json:"runId"`
	State       string     `json:"state"`
	Fingerprint string     `json:"fingerprint"`
	Provider    string     `json:"provider"`
	StartedAt   time.Time  `json:"startedAt"`
	FinishedAt  *time.Time `json:"finishedAt,omitempty"`
	Items       []Item     `json:"items"`
	Error       string     `json:"error,omitempty"`
}
type cachedScore struct {
	Info Info      `json:"info"`
	At   time.Time `json:"at"`
}
type diskState struct {
	Tasks   []Task                 `json:"tasks"`
	Cache   map[string]cachedScore `json:"cache"`
	RetryAt time.Time              `json:"retryAt,omitempty"`
}
type Manager struct {
	mu          sync.Mutex
	store       *store.Store
	jobs        *jobs.Manager
	state       diskState
	active      string
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	closing     bool
	Maintenance *maintenance.Coordinator
	Blocked     func() bool
	Check       func(context.Context) error
	Measure     func(context.Context, model.Candidate, config.Edgetunnel) (Info, error)
	interval    time.Duration
}

func Open(s *store.Store, j *jobs.Manager, coordinator *maintenance.Coordinator) (*Manager, error) {
	core := Core{}
	m := &Manager{store: s, jobs: j, Maintenance: coordinator, Check: core.Check, Measure: core.Measure, interval: time.Second}
	if err := s.ReadJSON("state/exit-risk.json", &m.state); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if len(m.state.Tasks) > 20 || len(m.state.Cache) > 200 {
		return nil, errors.New("invalid exit risk state")
	}
	if m.state.Cache == nil {
		m.state.Cache = map[string]cachedScore{}
	}
	changed := false
	for i := range m.state.Tasks {
		task := &m.state.Tasks[i]
		if len(task.Items) > 20 {
			return nil, errors.New("invalid exit risk task")
		}
		if task.State == "running" {
			task.State = "interrupted"
			task.Error = "service stopped; resume unfinished items"
			changed = true
		}
		for k := range task.Items {
			if task.Items[k].State == "running" {
				task.Items[k].State = "pending"
				changed = true
			}
		}
	}
	if changed {
		if err := m.persist(); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func fingerprint(c config.Edgetunnel) string {
	data, _ := json.Marshal(c)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func (m *Manager) persist() error { return m.store.WriteJSON("state/exit-risk.json", m.state) }
func cloneTask(task Task) Task {
	data, _ := json.Marshal(task)
	var out Task
	_ = json.Unmarshal(data, &out)
	return out
}
func (m *Manager) Tasks() []Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, _ := json.Marshal(m.state.Tasks)
	out := []Task{}
	_ = json.Unmarshal(data, &out)
	return out
}

func (m *Manager) Start(c config.Config, profile, run string, keys []string, resumeID string) (Task, error) {
	release, err := m.Maintenance.Work()
	if err != nil {
		return Task{}, err
	}
	started := false
	defer func() {
		if !started {
			release()
		}
	}()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing || m.active != "" || m.Blocked != nil && m.Blocked() {
		return Task{}, maintenance.ErrBusy
	}
	if c.Edgetunnel.Host == "" || c.Edgetunnel.UUID == "" {
		return Task{}, errors.New("configure HOST and UUID before checking exit risk")
	}
	if time.Now().Before(m.state.RetryAt) {
		return Task{}, errors.New("provider Retry-After has not elapsed")
	}
	if len(keys) > 20 {
		return Task{}, errors.New("select at most 20 endpoints")
	}
	task := Task{ID: store.Secret()[:24], ProfileID: profile, RunID: run, State: "running", Fingerprint: fingerprint(c.Edgetunnel), Provider: "IPPure", StartedAt: time.Now().UTC(), Items: []Item{}}
	index := -1
	if resumeID != "" {
		if len(keys) != 0 {
			return Task{}, errors.New("resume cannot change endpoint selection")
		}
		for i, old := range m.state.Tasks {
			if old.ID == resumeID {
				index = i
				task = old
				break
			}
		}
		if index < 0 || task.ProfileID != profile || task.RunID != run || task.Fingerprint != fingerprint(c.Edgetunnel) || task.State == "succeeded" {
			return Task{}, errors.New("resume task or node settings changed")
		}
		task.Items = append([]Item{}, task.Items...)
		for _, item := range task.Items {
			keys = append(keys, item.Endpoint)
		}
	} else if len(keys) == 0 {
		return Task{}, errors.New("select 1 to 20 endpoints")
	}
	p, ok := c.Profiles[profile]
	if !ok {
		return Task{}, errors.New("unknown profile")
	}
	snapshot, err := m.jobs.Results(profile, run)
	if err != nil {
		return Task{}, err
	}
	task.RunID = snapshot.RunID
	verified := map[string]bool{}
	for _, result := range snapshot.Results {
		verified[result.Key()] = result.TraceVerified
	}
	for _, key := range keys {
		if !verified[key] {
			return Task{}, errors.New("select only trace-verified saved endpoints")
		}
	}
	candidates, err := m.jobs.RetestCandidates(p, profile, snapshot.RunID, keys)
	if err != nil {
		return Task{}, err
	}
	if resumeID == "" {
		for _, candidate := range candidates {
			task.Items = append(task.Items, Item{Endpoint: candidate.Key(), Candidate: candidate, State: "pending"})
		}
	} else {
		for i := range candidates {
			task.Items[i].Candidate = candidates[i]
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	if err = m.Check(ctx); err != nil {
		cancel()
		return Task{}, err
	}
	task.State, task.Error, task.FinishedAt = "running", "", nil
	before := m.state.Tasks
	if index >= 0 {
		m.state.Tasks = append([]Task{}, before...)
		m.state.Tasks[index] = cloneTask(task)
	} else {
		m.state.Tasks = append([]Task{cloneTask(task)}, before...)
		if len(m.state.Tasks) > 20 {
			m.state.Tasks = m.state.Tasks[:20]
		}
	}
	if err = m.persist(); err != nil {
		m.state.Tasks = before
		cancel()
		return Task{}, err
	}
	m.active, m.cancel = task.ID, cancel
	m.wg.Add(1)
	started = true
	settings := c.Edgetunnel
	workerTask := cloneTask(task)
	go func() { defer m.wg.Done(); defer release(); defer cancel(); m.run(ctx, workerTask, settings) }()
	return task, nil
}

func (m *Manager) saveTask(task Task) error {
	for i := range m.state.Tasks {
		if m.state.Tasks[i].ID == task.ID {
			m.state.Tasks[i] = cloneTask(task)
			return m.persist()
		}
	}
	return errors.New("exit risk task unavailable")
}
func (m *Manager) run(ctx context.Context, task Task, settings config.Edgetunnel) {
	for i := range task.Items {
		if task.Items[i].State == "passed" || task.Items[i].State == "unknown" {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		item := &task.Items[i]
		item.State = "running"
		item.Error = ""
		m.mu.Lock()
		err := m.saveTask(task)
		m.mu.Unlock()
		if err != nil {
			task.Error = "cannot persist exit risk progress"
			break
		}
		itemCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		info, measureErr := m.Measure(itemCtx, item.Candidate, settings)
		cancel()
		now := time.Now().UTC()
		item.CheckedAt = &now
		item.State = "failed"
		m.mu.Lock()
		if measureErr != nil {
			item.Error = measureErr.Error()
			var limited *RateLimit
			if errors.As(measureErr, &limited) {
				m.state.RetryAt = limited.RetryAfter
				task.Error = limited.Error()
			}
		} else {
			// Exit identity is measured on every node before any score cache reuse.
			key := info.IP.String()
			item.Cached = false
			item.ScoreAt = &now
			if cached, ok := m.state.Cache[key]; ok && time.Since(cached.At) >= 0 && time.Since(cached.At) < 6*time.Hour && info.IP.Is4() {
				info.Score = cached.Info.Score
				info.UnknownReason = cached.Info.UnknownReason
				item.Cached = true
				at := cached.At
				item.ScoreAt = &at
			} else if info.Score != nil {
				m.state.Cache[key] = cachedScore{Info: info, At: now}
			}
			for key, value := range m.state.Cache {
				if time.Since(value.At) > 6*time.Hour {
					delete(m.state.Cache, key)
				}
			}
			for len(m.state.Cache) > 200 {
				var oldest string
				var at time.Time
				for key, value := range m.state.Cache {
					if oldest == "" || value.At.Before(at) {
						oldest, at = key, value.At
					}
				}
				delete(m.state.Cache, oldest)
			}
			item.Info = &info
			item.State = "passed"
			if info.Score == nil {
				item.State = "unknown"
			}
		}
		err = m.saveTask(task)
		m.mu.Unlock()
		if err != nil {
			task.Error = "cannot persist exit risk progress"
			break
		}
		if task.Error != "" {
			break
		}
		if i+1 < len(task.Items) {
			timer := time.NewTimer(m.interval)
			select {
			case <-ctx.Done():
				timer.Stop()
			case <-timer.C:
			}
		}
	}
	task.State = "succeeded"
	for i := range task.Items {
		if task.Items[i].State == "running" {
			task.Items[i].State = "pending"
		}
		if task.Items[i].State != "passed" && task.Items[i].State != "unknown" {
			task.State = "partial"
		}
	}
	if task.Error != "" {
		task.State = "failed"
	}
	if ctx.Err() != nil {
		task.State = "cancelled"
		task.Error = "exit risk task cancelled or timed out"
	}
	now := time.Now().UTC()
	task.FinishedAt = &now
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.saveTask(task); err != nil {
		for i := range m.state.Tasks {
			if m.state.Tasks[i].ID == task.ID {
				m.state.Tasks[i].State = "failed"
				m.state.Tasks[i].Error = "cannot persist exit risk progress"
			}
		}
	}
	m.active = ""
	m.cancel = nil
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
