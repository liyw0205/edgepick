package restart

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/liyw0205/edgepick/internal/autostart"
	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/maintenance"
	"github.com/liyw0205/edgepick/internal/service"
	"github.com/liyw0205/edgepick/internal/store"
)

const statePath = "restart/state.json"
const planPath = "restart/plan.json"

type State struct {
	ID                 string        `json:"id"`
	Phase              string        `json:"phase"`
	ConfigRevision     int64         `json:"configRevision"`
	PreviousInstanceID string        `json:"previousInstanceId"`
	InstanceID         string        `json:"instanceId,omitempty"`
	Previous           config.Server `json:"previous"`
	Target             config.Server `json:"target"`
	ChangedAt          time.Time     `json:"changedAt"`
	Error              string        `json:"error,omitempty"`
	RecoveryPending    bool          `json:"recoveryPending,omitempty"`
}

func (s State) Busy() bool {
	return s.Phase == "prepared" || s.Phase == "restarting" || s.Phase == "rollback" || s.RecoveryPending
}

type plan struct {
	ID         string        `json:"id"`
	DataDir    string        `json:"dataDir"`
	Executable string        `json:"executable"`
	Version    string        `json:"version"`
	InstanceID string        `json:"instanceId"`
	Revision   int64         `json:"revision"`
	Previous   config.Server `json:"previous"`
	Target     config.Server `json:"target"`
}

type Manager struct {
	mu          sync.Mutex
	store       *store.Store
	Maintenance *maintenance.Coordinator
	Launch      func(executable, dir, id string) error
	release     func()
}

func New(s *store.Store, coordinator *maintenance.Coordinator) *Manager {
	return &Manager{store: s, Maintenance: coordinator, Launch: launch}
}

func (m *Manager) read() (State, error) {
	var state State
	err := m.store.ReadJSON(statePath, &state)
	if errors.Is(err, os.ErrNotExist) {
		return State{}, nil
	}
	return state, err
}

func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.read()
	if err != nil {
		return State{Phase: "failed", Error: "cannot read service restart state", RecoveryPending: true}
	}
	if state.Busy() && !state.RecoveryPending && time.Since(state.ChangedAt) > 2*time.Minute {
		state.RecoveryPending = state.Phase != "prepared"
		state.Phase, state.Error, state.ChangedAt = "interrupted", "restart helper did not finish; check the local server log", time.Now().UTC()
		if err := m.store.WriteJSON(statePath, state); err != nil {
			state.RecoveryPending = true
		}
	}
	if !state.Busy() && m.release != nil {
		m.release()
		m.release = nil
	}
	return state
}

// Prepare launches a waiting helper. Commit is called only after the HTTP response is flushed.
func (m *Manager) Prepare(c config.Config, listening config.Server, instance, version string) (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	previous, err := m.read()
	if err != nil {
		return State{}, err
	}
	if previous.Busy() {
		return previous, maintenance.ErrBusy
	}
	release, err := m.Maintenance.Start("restart")
	if err != nil {
		return State{}, err
	}
	prepared := false
	defer func() {
		if !prepared {
			release()
		}
	}()
	if c.Server.Bind == listening.Bind && c.Server.Port == listening.Port {
		return State{}, errors.New("no listener change to apply")
	}
	listener, err := net.Listen("tcp", c.Server.Address())
	if err != nil {
		return State{}, err
	}
	_ = listener.Close()
	executable, err := os.Executable()
	if err != nil {
		return State{}, err
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return State{}, err
	}
	id := store.Secret()[:24]
	p := plan{ID: id, DataDir: m.store.Dir, Executable: executable, Version: version, InstanceID: instance, Revision: c.Revision, Previous: listening, Target: c.Server}
	if err = m.store.WriteJSON(planPath, p); err != nil {
		return State{}, err
	}
	state := State{ID: id, Phase: "prepared", ConfigRevision: c.Revision, PreviousInstanceID: instance, Previous: listening, Target: c.Server, ChangedAt: time.Now().UTC()}
	if err = m.store.WriteJSON(statePath, state); err != nil {
		return State{}, err
	}
	if err = m.Launch(executable, m.store.Dir, id); err != nil {
		state.Phase, state.Error = "failed", "cannot launch restart helper: "+err.Error()
		if writeErr := m.store.WriteJSON(statePath, state); writeErr != nil {
			return state, errors.Join(err, writeErr)
		}
		return state, err
	}
	prepared, m.release = true, release
	return state, nil
}

func (m *Manager) Commit(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.read()
	if err != nil {
		return err
	}
	if state.ID != id || state.Phase != "prepared" {
		return errors.New("restart request changed")
	}
	state.Phase, state.ChangedAt = "restarting", time.Now().UTC()
	return m.store.WriteJSON(statePath, state)
}

func (m *Manager) Abort(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.read()
	if err != nil {
		return err
	}
	if state.ID != id || state.Phase != "prepared" {
		return errors.New("restart request changed")
	}
	state.Phase, state.Error, state.ChangedAt = "failed", "restart response was not delivered", time.Now().UTC()
	if err = m.store.WriteJSON(statePath, state); err != nil {
		return err
	}
	if m.release != nil {
		m.release()
		m.release = nil
	}
	return nil
}

func launch(executable, dir, id string) error {
	if managed, err := autostart.New().LaunchRestartHelper(executable, dir, id); managed {
		return err
	}
	cmd := exec.Command(executable, "__restart-helper", id)
	cmd.Env = append(os.Environ(), "EDGEPICK_RESTART_DIR="+dir)
	service.Detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
