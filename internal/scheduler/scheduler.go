package scheduler

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/jobs"
	"github.com/liyw0205/edgepick/internal/store"
	"github.com/robfig/cron/v3"
)

type Schedule struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Enabled         bool       `json:"enabled"`
	ProfileID       string     `json:"profileId"`
	Publish         bool       `json:"publishSubscriptions"`
	Kind            string     `json:"kind"`
	IntervalMinutes int        `json:"intervalMinutes"`
	Time            string     `json:"time"`
	Cron            string     `json:"cron"`
	Timezone        string     `json:"timezone"`
	Revision        int64      `json:"revision"`
	NextAt          time.Time  `json:"nextAt"`
	LastAt          *time.Time `json:"lastAt,omitempty"`
	LastJob         string     `json:"lastJob,omitempty"`
	LastError       string     `json:"lastError,omitempty"`
	LastTrigger     string     `json:"lastTrigger,omitempty"`
	LastManual      bool       `json:"lastManual,omitempty"`
	LastExecution   *jobs.Job  `json:"lastExecution,omitempty"`
}
type Manager struct {
	mu       sync.Mutex
	store    *store.Store
	items    []Schedule
	Config   func() config.Config
	StartJob func(config.Config, string, bool, string) (jobs.Job, error)
	GetJob   func(string) (jobs.Job, bool)
	Now      func() time.Time
	Paused   func() bool
	stop     chan struct{}
	wg       sync.WaitGroup
	once     sync.Once
}

func Next(s Schedule, after time.Time) (time.Time, error) {
	zone, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return time.Time{}, errors.New("invalid IANA timezone")
	}
	if s.Kind == "interval" {
		if s.IntervalMinutes < 1 || s.IntervalMinutes > 525600 {
			return time.Time{}, errors.New("interval must be 1..525600 minutes")
		}
		return after.Add(time.Duration(s.IntervalMinutes) * time.Minute).UTC(), nil
	}
	expression := s.Cron
	if s.Kind == "daily" {
		parts := strings.Split(s.Time, ":")
		if len(parts) != 2 {
			return time.Time{}, errors.New("daily time must be HH:MM")
		}
		h, e1 := strconv.Atoi(parts[0])
		m, e2 := strconv.Atoi(parts[1])
		if e1 != nil || e2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
			return time.Time{}, errors.New("invalid daily time")
		}
		expression = fmt.Sprintf("%d %d * * *", m, h)
	} else if s.Kind != "cron" {
		return time.Time{}, errors.New("invalid schedule kind")
	}
	if len(strings.Fields(expression)) != 5 {
		return time.Time{}, errors.New("cron requires five fields")
	}
	parsed, err := cron.ParseStandard("CRON_TZ=" + zone.String() + " " + expression)
	if err != nil {
		return time.Time{}, errors.New("invalid five-field cron expression")
	}
	next := parsed.Next(after)
	localAfter := after.In(zone)
	afterMinute := localAfter.Hour()*60 + localAfter.Minute()
	// During a fall-back hour, skip wall-clock times already passed in the first fold.
	for tries := 0; tries < 120; tries++ {
		localNext := next.In(zone)
		nextMinute := localNext.Hour()*60 + localNext.Minute()
		if localNext.Year() != localAfter.Year() || localNext.YearDay() != localAfter.YearDay() || nextMinute > afterMinute {
			break
		}
		next = parsed.Next(next)
	}
	next = next.UTC()
	if next.IsZero() {
		return next, errors.New("schedule has no occurrence in the next five years")
	}
	return next, nil
}

func Open(s *store.Store, c func() config.Config, start func(config.Config, string, bool, string) (jobs.Job, error)) (*Manager, error) {
	m := &Manager{store: s, Config: c, StartJob: start, Now: time.Now, stop: make(chan struct{}), items: []Schedule{}}
	if err := s.ReadJSON("state/schedules.json", &m.items); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return m, nil
}
func (m *Manager) Run() {
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		m.Tick()
		for {
			select {
			case <-m.stop:
				return
			case <-ticker.C:
				m.Tick()
			}
		}
	}()
}
func (m *Manager) Close()         { m.once.Do(func() { close(m.stop) }); m.wg.Wait() }
func (m *Manager) persist() error { return m.store.WriteJSON("state/schedules.json", m.items) }
func (m *Manager) List() []Schedule {
	m.mu.Lock()
	items := append([]Schedule{}, m.items...)
	m.mu.Unlock()
	for i := range items {
		s := &items[i]
		if s.LastAt != nil {
			at := *s.LastAt
			s.LastAt = &at
		}
		if s.LastJob == "" {
			continue
		}
		j := jobs.Job{ID: s.LastJob, State: "expired"}
		if m.GetJob != nil {
			if found, ok := m.GetJob(s.LastJob); ok {
				j = found
			}
		}
		s.LastExecution = &j
	}
	return items
}
func (m *Manager) RunNow(id string) (jobs.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, s := range m.items {
		if s.ID == id {
			j, err := m.StartJob(m.Config(), s.ProfileID, s.Publish, "")
			m.items[i].record(m.Now().UTC(), j, err, true)
			if persistErr := m.persist(); persistErr != nil {
				return j, fmt.Errorf("cannot persist manual schedule execution: %w", persistErr)
			}
			return j, err
		}
	}
	return jobs.Job{}, os.ErrNotExist
}

func (s *Schedule) record(at time.Time, j jobs.Job, err error, manual bool) {
	s.LastAt, s.LastJob, s.LastError = &at, j.ID, ""
	s.LastManual, s.LastTrigger, s.LastExecution = manual, "started", nil
	if err != nil {
		s.LastTrigger, s.LastError = "failed", err.Error()
		if errors.Is(err, jobs.ErrBusy) {
			s.LastTrigger = "skipped"
		}
	}
}
func (m *Manager) Save(s Schedule, create bool) (Schedule, error) {
	if err := validateSettings(s, m.Now()); err != nil {
		return s, err
	}
	next, err := Next(s, m.Now())
	if err != nil {
		return s, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, old := range m.items {
		if old.ID != s.ID {
			continue
		}
		if create || old.Revision != s.Revision {
			return s, errors.New("schedule revision conflict")
		}
		s.NextAt = next
		s.Revision++
		s.LastAt = old.LastAt
		s.LastJob = old.LastJob
		s.LastError = old.LastError
		s.LastTrigger = old.LastTrigger
		s.LastManual = old.LastManual
		s.LastExecution = nil
		m.items[i] = s
		if err = m.persist(); err != nil {
			m.items[i] = old
		}
		return s, err
	}
	if !create {
		return s, os.ErrNotExist
	}
	if len(m.items) >= 32 {
		return s, errors.New("schedule limit reached")
	}
	s.Revision = 1
	s.NextAt = next
	s.LastAt = nil
	s.LastJob = ""
	s.LastError = ""
	s.LastTrigger = ""
	s.LastManual = false
	s.LastExecution = nil
	m.items = append(m.items, s)
	if err = m.persist(); err != nil {
		m.items = m.items[:len(m.items)-1]
	}
	return s, err
}
func (m *Manager) Remove(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, s := range m.items {
		if s.ID == id {
			before := append([]Schedule{}, m.items...)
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

// Request keys make a restart between job creation and cursor persistence idempotent.
func (m *Manager) Tick() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Paused != nil && m.Paused() {
		return
	}
	now := m.Now().UTC()
	for i, s := range m.items {
		if !s.Enabled || s.NextAt.After(now) {
			continue
		}
		j, err := m.StartJob(m.Config(), s.ProfileID, s.Publish, "schedule:"+s.ID+":"+s.NextAt.Format(time.RFC3339Nano))
		m.items[i].record(now, j, err, false)
		next, nextErr := Next(s, now)
		if nextErr != nil {
			m.items[i].Enabled = false
			m.items[i].LastError = nextErr.Error()
		} else {
			m.items[i].NextAt = next
		}
		if err := m.persist(); err != nil {
			m.items[i] = s
			m.items[i].LastError = "cannot persist schedule cursor"
			return
		}
	}
}
