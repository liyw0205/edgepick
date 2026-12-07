package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/liyw0205/edgepick/internal/maintenance"
	"github.com/liyw0205/edgepick/internal/store"
	"golang.org/x/mod/semver"
)

type State struct {
	ID              string     `json:"id"`
	Phase           string     `json:"phase"`
	Version         string     `json:"version"`
	PreviousVersion string     `json:"previousVersion,omitempty"`
	RecoveryPending bool       `json:"recoveryPending,omitempty"`
	Error           string     `json:"error,omitempty"`
	DownloadedBytes int64      `json:"downloadedBytes"`
	TotalBytes      int64      `json:"totalBytes"`
	StartedAt       time.Time  `json:"startedAt"`
	ChangedAt       time.Time  `json:"changedAt"`
	FinishedAt      *time.Time `json:"finishedAt,omitempty"`
}

func (s State) Busy() bool { return busyPhase(s.Phase) || s.RecoveryPending }

type Info struct {
	Current     string    `json:"current"`
	Latest      string    `json:"latest"`
	Target      string    `json:"target"`
	Available   bool      `json:"available"`
	Installable bool      `json:"installable"`
	Notes       string    `json:"notes"`
	URL         string    `json:"url"`
	State       State     `json:"state"`
	PublishedAt time.Time `json:"publishedAt"`
	Channel     string    `json:"channel"`
	CheckedAt   time.Time `json:"checkedAt"`
	AssetName   string    `json:"assetName"`
}
type Plan struct {
	ID         string            `json:"id"`
	DataDir    string            `json:"dataDir"`
	Executable string            `json:"executable"`
	Staged     string            `json:"staged"`
	OldHash    string            `json:"oldHash"`
	NewHash    string            `json:"newHash"`
	OldVersion string            `json:"oldVersion"`
	Version    string            `json:"version"`
	Target     string            `json:"target"`
	Identity   map[string]string `json:"identity"`
}
type Manager struct {
	mu                          sync.Mutex
	store                       *store.Store
	current, target, executable string
	state                       State
	Source                      Source
	Begin                       func() error
	Maintenance                 *maintenance.Coordinator
	Shutdown                    func()
	Launch                      func(string, string) error
	cancel                      context.CancelFunc
	wg                          sync.WaitGroup
	closing                     bool
}

func busyPhase(phase string) bool {
	return phase == "downloading" || phase == "verifying" || phase == "restarting" || phase == "rollback"
}
func Open(s *store.Store, current, target string) (*Manager, error) {
	if target == "" {
		target = NativeTarget()
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return nil, err
	}
	m := &Manager{store: s, current: current, target: target, executable: exe, Launch: launchHelper}
	if err = s.ReadJSON("updates/state.json", &m.state); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if m.state.Phase == "downloading" || m.state.Phase == "verifying" {
		m.state.Phase = "interrupted"
		m.state.Error = "service stopped during update preparation"
		now := time.Now().UTC()
		m.state.FinishedAt = &now
		if err = m.persist(); err != nil {
			return nil, err
		}
	}
	return m, nil
}
func (m *Manager) persist() error { return m.store.WriteJSON("updates/state.json", m.state) }
func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state.Phase == "restarting" || m.state.Phase == "rollback" || m.state.RecoveryPending {
		var persisted State
		if m.store.ReadJSON("updates/state.json", &persisted) == nil && persisted.ID == m.state.ID {
			m.state = persisted
		}
		if busyPhase(m.state.Phase) && !m.state.ChangedAt.IsZero() && time.Since(m.state.ChangedAt) > 2*time.Minute {
			m.state.Phase = "interrupted"
			m.state.RecoveryPending = true
			m.state.Error = "update helper did not finish; inspect update state and server logs before retrying"
			now := time.Now().UTC()
			m.state.FinishedAt = &now
			_ = m.persist()
		}
	}
	return m.state
}
func (m *Manager) Busy() bool { return m.State().Busy() }
func (m *Manager) Close() {
	m.mu.Lock()
	m.closing = true
	if m.cancel != nil {
		m.cancel()
	}
	m.mu.Unlock()
	m.wg.Wait()
}
func (m *Manager) Check(ctx context.Context, tag string, settings ...Settings) (Info, error) {
	i := Info{Current: m.current, Target: m.target, State: m.State()}
	source, err := m.configuredSource(settings)
	if err != nil {
		return i, err
	}
	r, err := source.Fetch(ctx, tag)
	if err != nil {
		return i, err
	}
	i.Latest = r.Tag
	i.Notes = r.Notes
	i.URL = r.URL
	i.PublishedAt = r.PublishedAt
	i.Channel = source.Settings.Channel
	i.CheckedAt = time.Now().UTC()
	i.AssetName = "edgepick-" + m.target + ".zip"
	i.Available = !semver.IsValid(m.current) || semver.Compare(r.Tag, m.current) > 0
	archive, sums := false, false
	for _, a := range r.Assets {
		if a.Name == "edgepick-"+m.target+".zip" {
			archive = true
		}
		if a.Name == "SHA256SUMS" {
			sums = true
		}
	}
	i.State = m.State()
	i.Installable = SupportedTarget(m.target) && archive && sums && i.Available && !i.State.Busy()
	return i, nil
}
func (m *Manager) configuredSource(settings []Settings) (Source, error) {
	selection := m.Source.Settings
	if len(settings) > 0 {
		selection = settings[0]
	}
	return m.Source.configured(selection, m.current)
}

func (m *Manager) Releases(ctx context.Context, settings Settings) ([]Release, error) {
	source, err := m.configuredSource([]Settings{settings})
	if err != nil {
		return nil, err
	}
	return source.List(ctx)
}

func (m *Manager) Install(tag string, settings ...Settings) (State, error) {
	release, err := m.Maintenance.Start("update")
	if err != nil {
		return State{}, err
	}
	started := false
	defer func() {
		if !started {
			release()
		}
	}()
	m.State()
	source, err := m.configuredSource(settings)
	if err != nil {
		return State{}, err
	}
	if _, err := source.Settings.Resolve(); err != nil {
		return State{}, err
	}
	if tag != "" && !validTag(tag) {
		return State{}, errors.New("invalid SemVer release tag")
	}
	if !SupportedTarget(m.target) {
		return State{}, errors.New("unsupported update platform")
	}
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return State{}, errors.New("service is shutting down")
	}
	if m.state.Busy() {
		defer m.mu.Unlock()
		return m.state, errors.New("an update is already running")
	}
	old := m.state
	if err := m.archiveLocked(); err != nil {
		m.mu.Unlock()
		return old, fmt.Errorf("cannot preserve update history: %w", err)
	}
	now := time.Now().UTC()
	m.state = State{ID: store.Secret()[:24], Phase: "downloading", Version: tag, PreviousVersion: m.current, StartedAt: now, ChangedAt: now}
	if err := m.persist(); err != nil {
		m.state = old
		m.mu.Unlock()
		return old, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.wg.Add(1)
	m.mu.Unlock()
	if m.Begin != nil {
		if err := m.Begin(); err != nil {
			_ = m.setPhase("failed", err)
			cancel()
			m.wg.Done()
			return m.State(), err
		}
	}
	m.mu.Lock()
	state := m.state
	m.mu.Unlock()
	started = true
	go func() {
		defer m.wg.Done()
		defer func() {
			if !m.Busy() {
				release()
			}
		}()
		defer cancel()
		if err := m.prepare(ctx, tag, state.ID, source); err != nil {
			m.setPhase("failed", err)
		}
	}()
	return state, nil
}
func (m *Manager) setPhase(phase string, err error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old := m.state
	m.state.Phase = phase
	m.state.ChangedAt = time.Now().UTC()
	if err != nil {
		m.state.Error = err.Error()
	}
	if !busyPhase(phase) {
		now := time.Now().UTC()
		m.state.FinishedAt = &now
	}
	if writeErr := m.persist(); writeErr != nil {
		m.state = old
		return writeErr
	}
	return nil
}
func (m *Manager) prepare(ctx context.Context, tag, id string, source Source) error {
	r, err := source.Fetch(ctx, tag)
	if err != nil {
		return err
	}
	if semver.IsValid(m.current) && semver.Compare(r.Tag, m.current) <= 0 {
		return errors.New("updates must be newer than the running version; downgrades are not supported")
	}
	m.mu.Lock()
	m.state.Version = r.Tag
	err = m.persist()
	m.mu.Unlock()
	if err != nil {
		return err
	}
	dir := m.store.Path("updates/" + id)
	staged, newHash, err := source.stage(ctx, r, m.target, dir, func(downloaded, total int64) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.state.ID == id && m.state.Phase == "downloading" {
			// Polls read live progress; phase changes persist it without per-chunk disk writes.
			m.state.DownloadedBytes = downloaded
			m.state.TotalBytes = total
		}
	}, func() error { return m.setPhase("verifying", nil) })
	if err != nil {
		return err
	}
	if err = m.setPhase("verifying", nil); err != nil {
		return err
	}
	if err = inspectBinary(ctx, staged, r.Tag, m.target); err != nil {
		return err
	}
	oldHash, err := digestFile(m.executable)
	if err != nil {
		return err
	}
	identity, err := identity(m.store.Dir)
	if err != nil {
		return err
	}
	p := Plan{ID: id, DataDir: m.store.Dir, Executable: m.executable, Staged: staged, OldHash: oldHash, NewHash: newHash, OldVersion: m.current, Version: r.Tag, Target: m.target, Identity: identity}
	if err = m.store.WriteJSON("updates/"+id+"/plan.json", p); err != nil {
		return err
	}
	helper := filepath.Join(dir, "helper")
	if strings.HasSuffix(m.executable, ".exe") {
		helper += ".exe"
	}
	if err = copyFile(m.executable, helper, 0700); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err = m.setPhase("restarting", nil); err != nil {
		return err
	}
	if err = m.Launch(helper, id); err != nil {
		return err
	}
	if m.Shutdown != nil {
		m.Shutdown()
	}
	return nil
}
func inspectBinary(ctx context.Context, executable, version, target string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, "version", "--json")
	var output limitedBuffer
	cmd.Stdout = &output
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return errors.New("new binary failed its version preflight")
	}
	var reported struct {
		Version string `json:"version"`
		Target  string `json:"target"`
	}
	if json.Unmarshal(output.data, &reported) != nil || reported.Version != version || reported.Target != target {
		return errors.New("binary version or platform does not match release")
	}
	return nil
}

type limitedBuffer struct{ data []byte }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if len(b.data)+len(p) > 4096 {
		return 0, errors.New("binary output exceeds limit")
	}
	b.data = append(b.data, p...)
	return len(p), nil
}
func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}
func identity(dir string) (map[string]string, error) {
	out := map[string]string{}
	for _, name := range []string{"config.json", "control.key", "state/subscriptions.json", "state/schedules.json"} {
		hash, err := digestFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			out[name] = ""
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("cannot verify update state: %s", name)
		}
		out[name] = hash
	}
	return out, nil
}
