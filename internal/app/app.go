package app

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"context"
	"github.com/liyw0205/edgepick/internal/auth"
	"github.com/liyw0205/edgepick/internal/backup"
	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/health"
	"github.com/liyw0205/edgepick/internal/jobs"
	"github.com/liyw0205/edgepick/internal/maintenance"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/restart"
	"github.com/liyw0205/edgepick/internal/retention"
	"github.com/liyw0205/edgepick/internal/risk"
	"github.com/liyw0205/edgepick/internal/scheduler"
	"github.com/liyw0205/edgepick/internal/store"
	"github.com/liyw0205/edgepick/internal/subscription"
	"github.com/liyw0205/edgepick/internal/updater"
)

var ErrConflict = errors.New("configuration changed; reload before saving")

type App struct {
	mu               sync.RWMutex
	Store            *store.Store
	Auth             *auth.Manager
	Jobs             *jobs.Manager
	Subscriptions    *subscription.Manager
	Scheduler        *scheduler.Manager
	Updater          *updater.Manager
	Backups          *backup.Manager
	Coordinator      maintenance.Coordinator
	Restart          *restart.Manager
	Retention        *retention.Manager
	Health           *health.Manager
	Risk             *risk.Manager
	backgroundCancel context.CancelFunc
	backgroundWG     sync.WaitGroup
	restoreMu        sync.Mutex
	restoring        atomic.Bool
	config           config.Config
	ControlKey       string
	InstanceID       string
	Version          string
	StartedAt        time.Time
	ListeningServer  config.Server
	ShellMode        bool
	Shutdown         chan struct{}
	shutdownOnce     sync.Once
}

func Open(dir, version string, target ...string) (*App, error) {
	return open(dir, version, true, 0, "", target...)
}

// OpenShell pins the listener before any background work can observe the config.
func OpenShell(dir, version string, port int, bind string, target ...string) (*App, error) {
	if port < 1 || port > 65535 {
		return nil, errors.New("invalid shell port")
	}
	if bind != "127.0.0.1" && bind != "0.0.0.0" {
		return nil, errors.New("invalid shell bind")
	}
	return open(dir, version, true, port, bind, target...)
}

// OpenIdle shares configuration validation without starting background schedules.
func OpenIdle(dir, version string, target ...string) (*App, error) {
	return open(dir, version, false, 0, "", target...)
}
func open(dir, version string, runScheduler bool, shellPort int, shellBind string, target ...string) (*App, error) {
	s, err := store.Open(dir)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = s.Close()
		}
	}()
	if err := backup.Recover(s); err != nil {
		return nil, err
	}
	c, err := config.Load(s)
	if err != nil {
		return nil, err
	}
	if shellPort != 0 {
		c.Server = config.Server{Bind: shellBind, Port: shellPort}
	}
	keyBytes, err := os.ReadFile(s.Path("control.key"))
	key := string(keyBytes)
	if errors.Is(err, os.ErrNotExist) {
		key = store.Secret()
		err = s.Write("control.key", []byte(key))
	}
	if err != nil {
		return nil, err
	}
	if len(key) != 64 {
		return nil, errors.New("invalid local control key")
	}
	authManager, err := auth.Open(s)
	if err != nil {
		return nil, err
	}
	jobManager, err := jobs.Open(s)
	if err != nil {
		return nil, err
	}
	a := &App{Store: s, Auth: authManager, Jobs: jobManager, config: c, ControlKey: key, InstanceID: store.Secret(), Version: version, StartedAt: time.Now(), Shutdown: make(chan struct{})}
	a.ListeningServer = c.Server
	a.ShellMode = shellPort != 0
	a.Restart = restart.New(s, &a.Coordinator)
	a.Backups = backup.New(s)
	targetName := ""
	if len(target) > 0 {
		targetName = target[0]
	}
	a.Updater, err = updater.Open(s, version, targetName)
	if err != nil {
		a.Jobs.Close()
		return nil, err
	}
	a.Updater.Shutdown = a.RequestShutdown
	a.Updater.Maintenance = &a.Coordinator
	a.Jobs.Maintenance = &a.Coordinator
	a.Jobs.Blocked = a.Maintenance
	a.Subscriptions, err = subscription.Open(s, a.Jobs.PublicationResults)
	if err != nil {
		a.Jobs.Close()
		return nil, err
	}
	a.Subscriptions.Blocked = a.Maintenance
	a.Subscriptions.Maintenance = &a.Coordinator
	a.Retention = retention.New(s, a.Jobs, a.Subscriptions, a.Updater)
	a.Retention.Blocked = a.Maintenance
	a.Retention.CurrentConfig = a.Config
	a.Health, err = health.Open(s, a.Jobs, &a.Coordinator)
	if err != nil {
		a.Jobs.Close()
		return nil, err
	}
	a.Health.Blocked = a.Maintenance
	a.Health.PublishedCandidates = func(profile string) ([]model.Candidate, error) {
		seen := map[string]bool{}
		var candidates []model.Candidate
		for _, item := range a.Subscriptions.List() {
			includesProfile := false
			for _, id := range item.ProfileIDs {
				if id == profile {
					includesProfile = true
					break
				}
			}
			if !includesProfile || item.CurrentRevision == "" {
				continue
			}
			nodes, _, err := a.Subscriptions.Nodes(item.ID)
			if err != nil {
				return nil, fmt.Errorf("read current subscription nodes: %w", err)
			}
			for _, node := range nodes {
				if node.Source != profile {
					continue
				}
				ip, err := netip.ParseAddr(node.Address)
				if err != nil || node.Port < 1 || node.Port > 65535 {
					return nil, errors.New("invalid endpoint in current subscription publication")
				}
				scheme := "http"
				if node.TLS {
					scheme = "https"
				}
				candidate := model.Candidate{IP: ip, Port: node.Port, Scheme: scheme, SourceIDs: []string{profile}}
				if !seen[candidate.Key()] {
					seen[candidate.Key()] = true
					candidates = append(candidates, candidate)
				}
			}
		}
		if len(candidates) == 0 {
			return nil, errors.New("no current published subscription endpoints for this profile")
		}
		return candidates, nil
	}
	a.Health.Fallback = func(ctx context.Context, profile string, summary health.Summary) error {
		if len(summary.FailedEndpoints) == 0 {
			return errors.New("no failed endpoint list is available for safe subscription fallback")
		}
		attempted := 0
		var failures []string
		c := a.Config()
		for _, item := range a.Subscriptions.List() {
			includesProfile := false
			for _, id := range item.ProfileIDs {
				if id == profile {
					includesProfile = true
					break
				}
			}
			if !includesProfile || item.CurrentRevision == "" {
				continue
			}
			attempted++
			if _, err := a.Subscriptions.GenerateForHealthRepairExcluding(ctx, c, item.ID, summary.FailedEndpoints); err != nil {
				failures = append(failures, item.ID+": "+err.Error())
			}
		}
		if attempted == 0 {
			return errors.New("no published subscriptions reference this profile")
		}
		if len(failures) > 0 {
			return errors.New(strings.Join(failures, "; "))
		}
		return nil
	}
	a.Health.Reoptimize = func(_ context.Context, profile string, _ health.Summary) error {
		_, err := a.Jobs.StartHealthReoptimization(a.Config(), profile)
		return err
	}
	a.Risk, err = risk.Open(s, a.Jobs, &a.Coordinator)
	if err != nil {
		a.Health.Close()
		a.Jobs.Close()
		return nil, err
	}
	a.Risk.Blocked = a.Maintenance
	a.Updater.Begin = func() error {
		if a.restoring.Load() || a.Restart.State().Busy() || a.Jobs.Active() != "" || a.Subscriptions.Busy() {
			return errors.New("wait for optimization and subscription generation to finish before updating")
		}
		return nil
	}
	a.Jobs.OnPublish = func(ctx context.Context, c config.Config, profile string, report func([]jobs.PublicationItem) error) ([]jobs.PublicationItem, error) {
		ctx = subscription.WithVerificationRound(ctx)
		items := []jobs.PublicationItem{}
		for _, sub := range a.Subscriptions.List() {
			for _, p := range sub.ProfileIDs {
				if p == profile {
					items = append(items, jobs.PublicationItem{SubscriptionID: sub.ID, Name: sub.Name, State: "pending"})
					break
				}
			}
		}
		if err := report(items); err != nil {
			return items, err
		}
		for i := range items {
			if ctx.Err() != nil {
				items[i].State = "not_run"
				continue
			}
			items[i].State = "running"
			if err := report(items); err != nil {
				return items, err
			}
			publication, err := a.Subscriptions.Generate(ctx, c, items[i].SubscriptionID)
			items[i].Report = publication.GenerationReport
			if err != nil {
				items[i].State = "failed"
				items[i].Error = err.Error()
				if errors.Is(err, context.Canceled) {
					items[i].State = "cancelled"
				}
			} else {
				items[i].State = "succeeded"
				items[i].PublicationID = publication.CurrentRevision
			}
			if err := report(items); err != nil {
				return items, err
			}
		}
		return items, nil
	}
	a.Scheduler, err = scheduler.Open(s, a.Config, a.Jobs.StartKey)
	if err != nil {
		a.Jobs.Close()
		return nil, err
	}
	a.Scheduler.Paused = a.Maintenance
	a.Scheduler.GetJob = a.Jobs.Get
	if runScheduler {
		a.Scheduler.Run()
		a.runMaintenance()
	}
	ok = true
	return a, nil
}

func (a *App) Close() error {
	if a.backgroundCancel != nil {
		a.backgroundCancel()
	}
	a.backgroundWG.Wait()
	a.Health.Close()
	a.Risk.Close()
	a.Updater.Close()
	a.Scheduler.Close()
	a.Jobs.Close()
	return a.Store.Close()
}
func (a *App) Config() config.Config { a.mu.RLock(); defer a.mu.RUnlock(); return a.config.Clone() }
func (a *App) StartUpdate(tag string, revision int64, downloadSource ...string) (updater.State, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if revision != a.config.Revision {
		return updater.State{}, ErrConflict
	}
	if a.config.Server != a.ListeningServer {
		return updater.State{}, errors.New("restart the service to apply listener changes before updating")
	}
	settings := updater.Settings{Channel: a.config.Update.Channel, Source: "direct"}
	if len(downloadSource) > 0 {
		settings.Source = downloadSource[0]
	}
	return a.Updater.Install(tag, settings)
}
func (a *App) RequestShutdown() { a.shutdownOnce.Do(func() { close(a.Shutdown) }) }
func (a *App) CheckControl(key string) bool {
	return subtle.ConstantTimeCompare([]byte(key), []byte(a.ControlKey)) == 1
}
func (a *App) PublicConfig() map[string]any {
	c := a.Config()
	configured := c.Edgetunnel.UUID != ""
	c.Edgetunnel.UUID = ""
	targetUUIDs := make(map[string]bool, len(c.Targets))
	for i := range c.Targets {
		targetUUIDs[c.Targets[i].ID] = c.Targets[i].UUID != ""
		c.Targets[i].UUID = ""
	}
	for i := range c.Sources {
		c.Sources[i].Content = ""
	}
	b, _ := json.Marshal(c)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	out["uuidConfigured"] = configured
	if targets, ok := out["targets"].([]any); ok {
		for _, value := range targets {
			if item, ok := value.(map[string]any); ok {
				id, _ := item["id"].(string)
				item["uuidConfigured"] = targetUUIDs[id]
			}
		}
	}
	return out
}

// Config patches preserve omitted fields, especially the write-only UUID.
func merge(target, patch map[string]any) {
	for k, v := range patch {
		if child, ok := v.(map[string]any); ok {
			if previous, ok := target[k].(map[string]any); ok {
				merge(previous, child)
				continue
			}
		}
		target[k] = v
	}
}
func (a *App) PatchConfig(patch map[string]any) (config.Config, bool, error) {
	release, err := a.Coordinator.Work()
	if err != nil {
		return config.Config{}, false, err
	}
	defer release()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.Maintenance() {
		return config.Config{}, false, errors.New("configuration is locked during software update")
	}
	rawRevision, ok := patch["revision"].(float64)
	if !ok || rawRevision != float64(a.config.Revision) {
		return config.Config{}, false, ErrConflict
	}
	delete(patch, "uuidConfigured")
	if incoming, ok := patch["sources"].([]any); ok {
		contents := map[string]string{}
		for _, item := range a.config.Sources {
			contents[item.ID] = item.Content
		}
		for _, value := range incoming {
			if item, ok := value.(map[string]any); ok {
				if _, present := item["content"]; !present {
					if id, ok := item["id"].(string); ok && contents[id] != "" {
						item["content"] = contents[id]
					}
				}
			}
		}
	}
	if incoming, ok := patch["targets"].([]any); ok {
		stored := make(map[string]string, len(a.config.Targets))
		for _, target := range a.config.Targets {
			stored[target.ID] = target.UUID
		}
		for _, value := range incoming {
			item, ok := value.(map[string]any)
			if !ok {
				continue
			}
			id, _ := item["id"].(string)
			clear, _ := item["clearUUID"].(bool)
			delete(item, "clearUUID")
			configured, _ := item["uuidConfigured"].(bool)
			delete(item, "uuidConfigured")
			uuid, present := item["uuid"].(string)
			if !clear && stored[id] != "" && (!present || uuid == "" && configured) {
				item["uuid"] = stored[id]
			}
		}
	}
	b, _ := json.Marshal(a.config)
	var current map[string]any
	_ = json.Unmarshal(b, &current)
	merge(current, patch)
	b, err = json.Marshal(current)
	if err != nil {
		return config.Config{}, false, err
	}
	var next config.Config
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&next); err != nil {
		return config.Config{}, false, err
	}
	next = config.NormalizeConfigTargets(next)
	next.Revision = a.config.Revision + 1
	if a.ShellMode && next.Server != a.ListeningServer {
		return config.Config{}, false, errors.New("请从应用控制台修改监听端口")
	}
	if err = next.Validate(); err != nil {
		return config.Config{}, false, err
	}
	validTargets := make(map[string]bool, len(next.Targets))
	for _, target := range next.Targets {
		validTargets[target.ID] = true
	}
	for _, item := range a.Subscriptions.List() {
		if item.TargetID != "" && !validTargets[item.TargetID] {
			return config.Config{}, false, errors.New("cannot remove a connection target used by a subscription")
		}
	}
	changed := next.Server.Bind != a.config.Server.Bind || next.Server.Port != a.config.Server.Port
	restart := next.Server.Bind != a.ListeningServer.Bind || next.Server.Port != a.ListeningServer.Port
	if changed && restart {
		listener, err := net.Listen("tcp", next.Server.Address())
		if err != nil {
			return config.Config{}, false, fmt.Errorf("cannot use new listen address: %w", err)
		}
		_ = listener.Close()
	}
	if err = a.Store.WriteJSON("config.json", next); err != nil {
		return config.Config{}, false, err
	}
	a.config = next
	return next.Clone(), restart, nil
}
