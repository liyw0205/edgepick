package retention

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/jobs"
	"github.com/liyw0205/edgepick/internal/maintenance"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
	"github.com/liyw0205/edgepick/internal/subscription"
	"github.com/liyw0205/edgepick/internal/updater"
)

var (
	runIDPattern          = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}-[a-f0-9]{12}$`)
	publicationIDPattern  = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}-[a-f0-9]{12}$`)
	subscriptionIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	updateIDPattern       = regexp.MustCompile(`^[a-f0-9]{24}$`)
)

var ErrChanged = errors.New("历史项目已变化，请重新扫描后再删除")

type Item struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Label     string    `json:"label"`
	ProfileID string    `json:"profileId,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	Bytes     int64     `json:"bytes"`
}

type target struct {
	item Item
	path string
	tree bool
}

type Manager struct {
	store         *store.Store
	jobs          *jobs.Manager
	subscriptions *subscription.Manager
	updater       *updater.Manager
	Maintenance   *maintenance.Coordinator
	Blocked       func() bool
	CurrentConfig func() config.Config
}

func New(s *store.Store, j *jobs.Manager, subs *subscription.Manager, u *updater.Manager) *Manager {
	return &Manager{store: s, jobs: j, subscriptions: subs, updater: u, Maintenance: j.Maintenance}
}

func (m *Manager) List() ([]Item, error) {
	release, err := m.Maintenance.Work()
	if err != nil {
		return nil, err
	}
	defer release()
	targets, err := m.targets()
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(targets))
	for _, candidate := range targets {
		items = append(items, candidate.item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].ID > items[j].ID
		}
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})
	return items, nil
}

func (m *Manager) Delete(id string) error {
	if m.Blocked != nil && m.Blocked() {
		return maintenance.ErrBusy
	}
	release, err := m.Maintenance.Start("cleanup")
	if err != nil {
		return err
	}
	defer release()
	if len(id) > 256 {
		return ErrChanged
	}
	targets, err := m.targets()
	if err != nil {
		return err
	}
	for _, candidate := range targets {
		if candidate.item.ID != id {
			continue
		}
		if candidate.tree {
			return m.store.RemoveTree(candidate.path)
		}
		return m.store.Remove(candidate.path)
	}
	return ErrChanged
}

func (m *Manager) targets() ([]target, error) {
	var out []target
	protectedRuns := map[string]bool{}
	protectedProfiles := map[string]bool{}
	for _, sub := range m.subscriptions.List() {
		if sub.CurrentRevision == "" {
			continue
		}
		publication, err := m.subscriptions.PublicationInfo(sub.ID)
		if err != nil {
			for _, profile := range sub.ProfileIDs {
				protectedProfiles[profile] = true
			}
			continue
		}
		for _, source := range publication.Sources {
			protectedRuns[source.ProfileID+":"+source.RunID] = true
		}
	}
	active := m.jobs.Active()
	if active != "" {
		if job, ok := m.jobs.Get(active); ok {
			protectedRuns[job.ProfileID+":"+active] = true
			if job.OriginRunID != "" {
				protectedRuns[job.ProfileID+":"+job.OriginRunID] = true
			}
		}
	}
	for _, profile := range []string{"official", "relay"} {
		current, err := m.jobs.Results(profile, "")
		if err != nil || current.ProfileID != profile || !runIDPattern.MatchString(current.RunID) {
			protectedProfiles[profile] = true
		} else {
			protectedRuns[profile+":"+current.RunID] = true
		}
		if protectedProfiles[profile] {
			continue
		}
		base := filepath.Join("results", profile)
		entries, err := m.readDir(base)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		// Retained child snapshots preserve the historical input of a retest.
		for _, entry := range entries {
			if !entry.IsDir() || !runIDPattern.MatchString(entry.Name()) {
				continue
			}
			var snapshot model.Snapshot
			if m.store.ReadJSON(filepath.Join(base, entry.Name(), "snapshot.json"), &snapshot) == nil && snapshot.ProfileID == profile && runIDPattern.MatchString(snapshot.OriginRunID) {
				protectedRuns[profile+":"+snapshot.OriginRunID] = true
			}
		}
		for _, entry := range entries {
			if !entry.IsDir() || !runIDPattern.MatchString(entry.Name()) || protectedRuns[profile+":"+entry.Name()] {
				continue
			}
			path := filepath.Join(base, entry.Name())
			var snapshot model.Snapshot
			if err := m.store.ReadJSON(filepath.Join(path, "snapshot.json"), &snapshot); err != nil || snapshot.RunID != entry.Name() || snapshot.ProfileID != profile {
				continue
			}
			size, err := m.treeSize(path)
			if err != nil {
				return nil, err
			}
			createdAt := snapshot.FinishedAt
			if createdAt.IsZero() {
				info, err := os.Stat(m.store.Path(path))
				if err != nil {
					return nil, err
				}
				createdAt = info.ModTime().UTC()
			}
			out = append(out, target{item: Item{ID: "result:" + profile + ":" + entry.Name(), Kind: "result", Label: profileName(profile) + " · " + entry.Name(), ProfileID: profile, CreatedAt: createdAt, Bytes: size}, path: path, tree: true})
		}
	}

	if !m.subscriptions.Busy() {
		current := map[string]string{}
		for _, item := range m.subscriptions.List() {
			current[item.ID] = item.CurrentRevision
		}
		base := "subscriptions"
		directories, err := m.readDir(base)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for _, directory := range directories {
			subscriptionID := directory.Name()
			if !directory.IsDir() || !subscriptionIDPattern.MatchString(subscriptionID) {
				continue
			}
			currentRevision := current[subscriptionID]
			dir := filepath.Join(base, subscriptionID)
			entries, err := m.readDir(dir)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			for _, entry := range entries {
				name := entry.Name()
				if entry.IsDir() || !strings.HasSuffix(name, ".json") {
					continue
				}
				revision := strings.TrimSuffix(name, ".json")
				if revision == currentRevision || !publicationIDPattern.MatchString(revision) {
					continue
				}
				path := filepath.Join(dir, name)
				var publication subscription.Publication
				if err := m.store.ReadJSON(path, &publication); err != nil || publication.ID != revision {
					continue
				}
				info, err := os.Lstat(m.store.Path(path))
				if err != nil {
					return nil, err
				}
				if !info.Mode().IsRegular() {
					continue
				}
				createdAt := publication.CreatedAt
				if createdAt.IsZero() {
					createdAt = info.ModTime().UTC()
				}
				out = append(out, target{item: Item{ID: "subscription:" + subscriptionID + ":" + revision, Kind: "subscription", Label: "订阅发布 · " + subscriptionID + " · " + revision, CreatedAt: createdAt, Bytes: info.Size()}, path: path})
			}
		}
	}

	updateState := m.updater.State()
	entries, err := m.readDir("updates")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, entry := range entries {
		id := entry.Name()
		if !entry.IsDir() || !updateIDPattern.MatchString(id) || (id == updateState.ID && updateState.Busy()) {
			continue
		}
		path := filepath.Join("updates", id)
		size, err := m.treeSize(path)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(m.store.Path(path))
		if err != nil {
			return nil, err
		}
		out = append(out, target{item: Item{ID: "update:" + id, Kind: "update", Label: "更新临时文件 · " + id, CreatedAt: info.ModTime().UTC(), Bytes: size}, path: path, tree: true})
	}
	return out, nil
}

func (m *Manager) readDir(name string) ([]os.DirEntry, error) {
	if _, err := m.store.Read(filepath.Join(name, ".history-scan"), 1); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return os.ReadDir(m.store.Path(name))
}

func (m *Manager) treeSize(name string) (int64, error) {
	var size int64
	err := filepath.WalkDir(m.store.Path(name), func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symbolic link in history path %s", name)
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported file in history path %s", name)
		}
		size += info.Size()
		return nil
	})
	return size, err
}

func profileName(id string) string {
	if id == "official" {
		return "官方优选"
	}
	return "中转优选"
}
