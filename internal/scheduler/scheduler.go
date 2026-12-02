package scheduler

import (
	"errors"
	"fmt"
	"os"
	"regexp"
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
}
type Manager struct {
	mu       sync.Mutex
	store    *store.Store
	items    []Schedule
	Config   func() config.Config
	StartJob func(config.Config, string, bool, string) (jobs.Job, error)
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
	defer m.mu.Unlock()
	return append([]Schedule{}, m.items...)
}
func (m *Manager) RunNow(id string) (jobs.Job, error) {
	m.mu.Lock()
	var item Schedule
	found := false
	for _, s := range m.items {
		if s.ID == id {
			item = s
			found = true
			break
		}
	}
	m.mu.Unlock()
	if !found {
		return jobs.Job{}, os.ErrNotExist
	}
	return m.StartJob(m.Config(), item.ProfileID, item.Publish, "")
}
func (m *Manager) Save(s Schedule, create bool) (Schedule, error) {
	if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`).MatchString(s.ID) || len(s.Name) < 1 || len(s.Name) > 128 || strings.ContainsAny(s.Name, "\r\n\x00") || (s.ProfileID != "official" && s.ProfileID != "relay") {
		return s, errors.New("invalid schedule ID, name or profile")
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
		next, nextErr := Next(s, now)
		if nextErr != nil {
			m.items[i].Enabled = false
			m.items[i].LastError = nextErr.Error()
		} else {
			m.items[i].NextAt = next
			m.items[i].LastAt = &now
			m.items[i].LastJob = j.ID
			m.items[i].LastError = ""
			if err != nil {
				if errors.Is(err, jobs.ErrBusy) {
					m.items[i].LastError = "skipped: another optimization is running"
				} else {
					m.items[i].LastError = err.Error()
				}
			}
		}
		if err := m.persist(); err != nil {
			m.items[i] = s
			m.items[i].LastError = "cannot persist schedule cursor"
			return
		}
	}
}
