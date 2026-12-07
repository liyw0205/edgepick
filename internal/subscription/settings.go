package subscription

import (
	"encoding/hex"
	"errors"
	"math"
)

// Settings includes subscription keys but never published nodes or files.
func (m *Manager) Settings() []Subscription {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Subscription, len(m.items))
	for i, s := range m.items {
		out[i] = cloneItem(s, true)
		out[i].CurrentRevision = ""
		out[i].NodeCount = 0
		out[i].GeneratedAt = nil
	}
	return out
}

func ValidateSettings(items []Subscription) error {
	if len(items) < 2 || len(items) > 32 {
		return errors.New("backup must contain 2..32 subscriptions")
	}
	ids, keys := map[string]bool{}, map[string]bool{}
	for _, s := range items {
		if err := valid(s); err != nil {
			return err
		}
		key, err := hex.DecodeString(s.Key)
		if err != nil || len(key) != 32 || ids[s.ID] || keys[s.Key] || s.Revision < 1 || s.Revision == math.MaxInt64 {
			return errors.New("invalid or duplicate subscription ID/key/revision")
		}
		if s.CurrentRevision != "" || s.GeneratedAt != nil || s.NodeCount != 0 || s.GenerationReport != nil {
			return errors.New("backup must not include subscription publication state")
		}
		ids[s.ID], keys[s.Key] = true, true
	}
	if !ids["official"] || !ids["relay"] {
		return errors.New("backup is missing built-in subscriptions")
	}
	return nil
}

// ReplaceSettings holds generation and settings locks until persistence commits.
func (m *Manager) ReplaceSettings(items []Subscription, commit func([]Subscription) error) error {
	if err := ValidateSettings(items); err != nil {
		return err
	}
	m.generateMu.Lock()
	defer m.generateMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	next := make([]Subscription, len(items))
	for i, s := range items {
		next[i] = cloneItem(s, true)
		next[i].Revision = s.Revision + 1
		for _, old := range m.items {
			if old.ID == s.ID && old.Revision >= s.Revision {
				if old.Revision == math.MaxInt64 {
					return errors.New("subscription revision exhausted")
				}
				next[i].Revision = old.Revision + 1
			}
		}
	}
	if err := commit(next); err != nil {
		return err
	}
	m.items = next
	return nil
}
