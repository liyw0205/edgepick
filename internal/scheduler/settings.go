package scheduler

import (
	"errors"
	"math"
	"regexp"
	"strings"
	"time"
)

func validateSettings(s Schedule, now time.Time) error {
	if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`).MatchString(s.ID) || len(s.Name) < 1 || len(s.Name) > 128 || strings.ContainsAny(s.Name, "\r\n\x00") || (s.ProfileID != "official" && s.ProfileID != "relay") {
		return errors.New("invalid schedule ID, name or profile")
	}
	_, err := Next(s, now)
	return err
}

func (m *Manager) Settings() []Schedule {
	items := m.List()
	for i := range items {
		items[i].NextAt = time.Time{}
		items[i].LastAt = nil
		items[i].LastJob = ""
		items[i].LastError = ""
		items[i].LastTrigger = ""
		items[i].LastManual = false
		items[i].LastExecution = nil
	}
	return items
}

func ValidateSettings(items []Schedule, now time.Time) error {
	if len(items) > 32 {
		return errors.New("backup schedule limit exceeded")
	}
	seen := map[string]bool{}
	for _, s := range items {
		if err := validateSettings(s, now); err != nil {
			return err
		}
		if seen[s.ID] || s.Revision < 1 || s.Revision == math.MaxInt64 || !s.NextAt.IsZero() || s.LastAt != nil || s.LastJob != "" || s.LastError != "" || s.LastTrigger != "" || s.LastManual || s.LastExecution != nil {
			return errors.New("invalid schedule backup state or duplicate ID")
		}
		seen[s.ID] = true
	}
	return nil
}

// The callback follows the scheduler -> app lock order used by Tick.
func (m *Manager) ReplaceSettings(items []Schedule, commit func([]Schedule) error) error {
	if err := ValidateSettings(items, m.Now()); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := append([]Schedule{}, items...)
	for i := range next {
		next[i].Revision = items[i].Revision + 1
		for _, old := range m.items {
			if old.ID == next[i].ID && old.Revision >= items[i].Revision {
				if old.Revision == math.MaxInt64 {
					return errors.New("schedule revision exhausted")
				}
				next[i].Revision = old.Revision + 1
			}
		}
		var err error
		next[i].NextAt, err = Next(next[i], m.Now())
		if err != nil {
			return err
		}
	}
	if err := commit(next); err != nil {
		return err
	}
	m.items = next
	return nil
}
