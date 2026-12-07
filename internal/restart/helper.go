package restart

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/service"
	"github.com/liyw0205/edgepick/internal/store"
)

func RunHelper(dir, id string) error {
	return runHelper(dir, id, service.StartExecutable, service.Stop)
}

func runHelper(dir, id string, start func(string, string) (*service.Client, error), stop func(string) error) (result error) {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if !regexp.MustCompile(`^[a-f0-9]{24}$`).MatchString(id) {
		return errors.New("invalid restart identifier")
	}
	s := &store.Store{Dir: absolute}
	var p plan
	if err = s.ReadJSON(planPath, &p); err != nil {
		return err
	}
	if p.ID != id || p.DataDir != absolute || !filepath.IsAbs(p.Executable) || len(p.InstanceID) != 64 || p.Revision < 1 || p.Revision == math.MaxInt64 {
		return errors.New("invalid local restart plan")
	}
	var state State
	deadline := time.Now().Add(20 * time.Second)
	for {
		if err = s.ReadJSON(statePath, &state); err != nil {
			return err
		}
		if state.ID != id {
			return errors.New("restart request replaced")
		}
		if state.Phase == "restarting" {
			break
		}
		if state.Phase != "prepared" {
			return errors.New("restart request cancelled")
		}
		if time.Now().After(deadline) {
			return errors.New("restart response not committed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	finish := func(phase string, cause error, pending bool, instance string) error {
		state.Phase, state.ChangedAt, state.RecoveryPending, state.InstanceID = phase, time.Now().UTC(), pending, instance
		state.Error = ""
		if cause != nil {
			state.Error = cause.Error()
		}
		return (&store.Store{Dir: absolute}).WriteJSON(statePath, state)
	}
	defer func() {
		if result != nil {
			_ = finish("failed", result, true, "")
		}
	}()
	// Wait for the old process to remove its instance record and release the directory.
	deadline = time.Now().Add(20 * time.Second)
	var locked *store.Store
	for time.Now().Before(deadline) {
		if _, e := os.Stat(s.Path("instance.json")); errors.Is(e, os.ErrNotExist) {
			locked, err = store.Open(absolute)
			if err == nil {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if locked == nil {
		return errors.New("old service did not release the data directory")
	}
	var c config.Config
	err = locked.ReadJSON("config.json", &c)
	if err == nil {
		err = c.Validate()
	}
	if err != nil || c.Revision != p.Revision || c.Server != p.Target {
		_ = locked.Close()
		return errors.New("configuration changed before restart")
	}
	if err = locked.Close(); err != nil {
		return err
	}
	client, startErr := start(absolute, p.Executable)
	if startErr == nil {
		startErr = check(client, p, p.Target, p.Revision)
	}
	if startErr == nil {
		return finish("succeeded", nil, false, client.Instance.ID)
	}
	if client != nil {
		if err = stop(absolute); err != nil {
			return fmt.Errorf("new listener failed verification and could not stop: %w", err)
		}
	}
	locked, err = store.Open(absolute)
	if err != nil {
		return fmt.Errorf("cannot acquire directory for listener rollback: %w", err)
	}
	var current config.Config
	if err = locked.ReadJSON("config.json", &current); err != nil || current.Revision != p.Revision || current.Server != p.Target {
		_ = locked.Close()
		return errors.New("configuration changed; listener rollback refused")
	}
	current.Server.Bind, current.Server.Port = p.Previous.Bind, p.Previous.Port
	current.Revision++
	err = locked.WriteJSON("config.json", current)
	if err == nil {
		err = finish("rollback", startErr, true, "")
	}
	_ = locked.Close()
	if err != nil {
		return fmt.Errorf("cannot restore previous listener: %w", err)
	}
	client, err = start(absolute, p.Executable)
	if err == nil {
		err = check(client, p, current.Server, current.Revision)
	}
	if err != nil {
		return fmt.Errorf("previous listener restored but service recovery failed: %w", err)
	}
	return finish("rolled_back", fmt.Errorf("new listener failed: %v; previous listener and service restored", startErr), false, client.Instance.ID)
}

func check(client *service.Client, p plan, expected config.Server, revision int64) error {
	if client == nil || client.Instance.ID == p.InstanceID {
		return errors.New("new service instance not confirmed")
	}
	data, err := client.Request("GET", "/readyz", nil)
	if err != nil {
		return err
	}
	var ready struct {
		Ready bool `json:"ready"`
	}
	if json.Unmarshal(data, &ready) != nil || !ready.Ready {
		return errors.New("new service is not ready")
	}
	data, err = client.Request("GET", "/api/status", nil)
	if err != nil {
		return err
	}
	var status struct {
		Version    string `json:"version"`
		DataDir    string `json:"dataDir"`
		InstanceID string `json:"instanceId"`
		Revision   int64  `json:"configRevision"`
		Bind       string `json:"bind"`
		Port       int    `json:"port"`
	}
	if json.Unmarshal(data, &status) != nil || status.Version != p.Version || status.DataDir != p.DataDir || status.InstanceID != client.Instance.ID || status.Revision != revision || status.Bind != expected.Bind || status.Port != expected.Port {
		return errors.New("new service identity, configuration or listener mismatch")
	}
	return nil
}
