package retention

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/maintenance"
	"github.com/liyw0205/edgepick/internal/source"
)

type Preview struct {
	Items []Item `json:"items"`
	Bytes int64  `json:"bytes"`
	Token string `json:"token"`
}

type Run struct {
	CheckedAt time.Time `json:"checkedAt"`
	Removed   int       `json:"removed"`
	Bytes     int64     `json:"bytes"`
	Error     string    `json:"error,omitempty"`
}

func (m *Manager) LastRun() (Run, error) {
	var run Run
	err := m.store.ReadJSON("state/retention.json", &run)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return run, err
}

func (m *Manager) Preview(c config.Config) (Preview, error) {
	release, err := m.Maintenance.Work()
	if err != nil {
		return Preview{}, err
	}
	defer release()
	_, preview, err := m.selectTargets(c, time.Now().UTC())
	return preview, err
}

// Apply rechecks protected references under the same exclusive lease as deletion.
// A nonempty token requires the exact previewed set, including file sizes and ages.
func (m *Manager) Apply(c config.Config, token string) (run Run, err error) {
	if m.Blocked != nil && m.Blocked() {
		return run, maintenance.ErrBusy
	}
	release, err := m.Maintenance.Start("cleanup")
	if err != nil {
		return run, err
	}
	defer release()
	if m.CurrentConfig != nil {
		current := m.CurrentConfig()
		if current.Revision != c.Revision {
			return run, ErrChanged
		}
		c = current
	}
	run.CheckedAt = time.Now().UTC()
	defer func() {
		if err != nil {
			run.Error = err.Error()
		}
		if saveErr := m.store.WriteJSON("state/retention.json", run); saveErr != nil {
			err = errors.Join(err, saveErr)
		}
	}()
	targets, preview, err := m.selectTargets(c, run.CheckedAt)
	if err != nil {
		return run, err
	}
	if token != "" && token != preview.Token {
		return run, ErrChanged
	}
	for _, candidate := range targets {
		if candidate.tree {
			err = m.store.RemoveTree(candidate.path)
		} else {
			err = m.store.Remove(candidate.path)
		}
		if err != nil {
			return run, err
		}
		run.Removed++
		run.Bytes += candidate.item.Bytes
	}
	return run, nil
}

func (m *Manager) selectTargets(c config.Config, now time.Time) ([]target, Preview, error) {
	if err := c.Retention.Validate(); err != nil {
		return nil, Preview{}, err
	}
	policy := c.Retention.Effective()
	all, err := m.targets()
	if err != nil {
		return nil, Preview{}, err
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].item.CreatedAt.Equal(all[j].item.CreatedAt) {
			return all[i].item.ID > all[j].item.ID
		}
		return all[i].item.CreatedAt.After(all[j].item.CreatedAt)
	})
	counts := map[string]int{}
	selected := []target{}
	for _, candidate := range all {
		item := candidate.item
		age := policy.MinAgeDays
		switch item.Kind {
		case "result":
			group := "result:" + item.ProfileID
			counts[group]++
			if counts[group] <= policy.KeepRuns {
				continue
			}
		case "subscription":
			parts := strings.Split(item.ID, ":")
			group := "subscription:" + parts[1]
			counts[group]++
			if counts[group] <= policy.KeepPublications {
				continue
			}
		case "update":
			age = policy.UpdateAgeDays
		default:
			continue
		}
		if now.Sub(item.CreatedAt) < time.Duration(age)*24*time.Hour {
			continue
		}
		selected = append(selected, candidate)
	}
	stale, err := m.staleSources(c, now.Add(-time.Duration(policy.SourceAgeDays)*24*time.Hour))
	if err != nil {
		return nil, Preview{}, err
	}
	selected = append(selected, stale...)
	sort.Slice(selected, func(i, j int) bool { return selected[i].item.ID < selected[j].item.ID })
	preview := Preview{Items: []Item{}}
	for _, candidate := range selected {
		preview.Items = append(preview.Items, candidate.item)
		preview.Bytes += candidate.item.Bytes
	}
	data, err := json.Marshal(struct {
		Revision int64
		Items    []Item
	}{c.Revision, preview.Items})
	if err != nil {
		return nil, Preview{}, err
	}
	sum := sha256.Sum256(data)
	preview.Token = hex.EncodeToString(sum[:])
	return selected, preview, nil
}

func (m *Manager) staleSources(c config.Config, before time.Time) ([]target, error) {
	protected := map[string]bool{}
	for _, item := range c.Sources {
		for _, path := range source.Paths(item) {
			protected[filepath.Clean(path)] = true
		}
	}
	pattern := regexp.MustCompile(`^[a-f0-9]{64}\.json$`)
	out := []target{}
	for _, base := range []string{"sources", "sources/reports"} {
		entries, err := m.readDir(base)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			path := filepath.Join(base, entry.Name())
			if !pattern.MatchString(entry.Name()) || protected[path] {
				continue
			}
			info, err := os.Lstat(m.store.Path(path))
			if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() || !info.ModTime().Before(before) {
				continue
			}
			kind := "source_cache"
			if base == "sources/reports" {
				kind = "source_report"
			}
			out = append(out, target{item: Item{ID: kind + ":" + strings.TrimSuffix(entry.Name(), ".json"), Kind: kind, Label: kind, CreatedAt: info.ModTime().UTC(), Bytes: info.Size()}, path: path})
		}
	}
	return out, nil
}
