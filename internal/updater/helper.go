package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"time"

	"github.com/liyw0205/edgepick/internal/autostart"
	"github.com/liyw0205/edgepick/internal/service"
	"github.com/liyw0205/edgepick/internal/store"
)

func launchHelper(executable, id string) error {
	dir := filepath.Dir(filepath.Dir(filepath.Dir(executable)))
	installed, err := os.Executable()
	if err != nil {
		return err
	}
	if managed, err := autostart.New().LaunchHelper(installed, executable, dir, id); managed {
		return err
	}
	cmd := exec.Command(executable, "__update-helper", id)
	service.Detach(cmd)
	cmd.Env = append(os.Environ(), "EDGEPICK_UPDATE_DIR="+dir)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func RunHelper(dir, id string) (result error) {
	if !regexp.MustCompile(`^[a-f0-9]{24}$`).MatchString(id) {
		return errors.New("invalid update identifier")
	}
	var p Plan
	data, err := os.ReadFile(filepath.Join(dir, "updates", id, "plan.json"))
	if err != nil {
		return err
	}
	if err = json.Unmarshal(data, &p); err != nil {
		return err
	}
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if p.ID != id || p.DataDir != absolute || !filepath.IsAbs(p.Executable) || p.Staged != filepath.Join(absolute, "updates", id, "new-edgepick") && p.Staged != filepath.Join(absolute, "updates", id, "new-edgepick.exe") || !validTag(p.Version) || !SupportedTarget(p.Target) {
		return errors.New("invalid local update plan")
	}
	deadline := time.Now().Add(30 * time.Second)
	var s *store.Store
	for time.Now().Before(deadline) {
		if _, err = service.Connect(absolute); err != nil {
			if _, statErr := os.Stat(filepath.Join(absolute, "instance.json")); errors.Is(statErr, os.ErrNotExist) {
				s, err = store.Open(absolute)
				if err == nil {
					break
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if s == nil {
		return errors.New("old service did not release the data directory")
	}
	var state State
	if err = s.ReadJSON("updates/state.json", &state); err != nil {
		s.Close()
		return err
	}
	if state.ID != id || state.Phase != "restarting" {
		s.Close()
		return errors.New("update state changed before replacement")
	}
	finish := func(phase string, cause error) error {
		now := time.Now().UTC()
		state.Phase = phase
		state.ChangedAt = now
		state.FinishedAt = &now
		state.Error = ""
		if cause != nil {
			state.Error = cause.Error()
		}
		return s.WriteJSON("updates/state.json", state)
	}
	defer func() {
		if result == nil {
			return
		}
		s = &store.Store{Dir: absolute}
		state.RecoveryPending = true
		// Never restart an unverified replacement after a failed restore.
		if hash, e := digestFile(p.Executable); e == nil && hash == p.OldHash {
			if client, e := service.StartExecutable(absolute, p.Executable); e == nil {
				after, identityErr := identity(absolute)
				if checkService(client, absolute, p.OldVersion) == nil && identityErr == nil && persistentIdentityMatches(p.Identity, after, backupStatePath(absolute, id), absolute) {
					state.RecoveryPending = false
				}
			}
		}
		_ = finish("failed", result)
	}()
	oldHash, err := digestFile(p.Executable)
	if err != nil || oldHash != p.OldHash {
		_ = finish("failed", errors.New("running binary changed during update"))
		s.Close()
		return errors.New("old binary changed")
	}
	newHash, err := digestFile(p.Staged)
	if err != nil || newHash != p.NewHash {
		_ = finish("failed", errors.New("staged binary changed during update"))
		s.Close()
		return errors.New("staged binary changed")
	}
	before, err := identity(absolute)
	if err != nil || !reflect.DeepEqual(before, p.Identity) {
		_ = finish("failed", errors.New("configuration changed during update"))
		s.Close()
		return errors.New("configuration changed")
	}
	backupState := filepath.Join(absolute, "updates", id, "backup")
	if err = backupPersistent(s, backupState); err != nil {
		_ = finish("failed", err)
		s.Close()
		return err
	}
	// Stage beside the destination so the final rename remains on one filesystem.
	replacement := p.Executable + ".new-" + id
	backup := p.Executable + ".previous-" + id
	installed, err := os.Stat(p.Executable)
	if err != nil {
		_ = finish("failed", err)
		s.Close()
		return err
	}
	err = copyFile(p.Staged, replacement, installed.Mode().Perm())
	if err == nil {
		err = os.Chmod(replacement, installed.Mode().Perm())
	}
	if err != nil {
		_ = os.Remove(replacement)
		_ = finish("failed", err)
		s.Close()
		return err
	}
	if err = os.Rename(p.Executable, backup); err != nil {
		os.Remove(replacement)
		_ = finish("failed", errors.New("cannot move the installed executable; stop external supervisors before updating"))
		s.Close()
		return err
	}
	if err = os.Rename(replacement, p.Executable); err != nil {
		if restoreErr := os.Rename(backup, p.Executable); restoreErr != nil {
			s.Close()
			return fmt.Errorf("replacement failed: %v; previous executable restore failed: %w", err, restoreErr)
		}
		_ = finish("failed", err)
		s.Close()
		return err
	}
	s.Close()
	client, startErr := service.StartExecutable(absolute, p.Executable)
	if startErr == nil {
		startErr = checkService(client, absolute, p.Version)
	}
	if startErr == nil {
		after, e := identity(absolute)
		if e != nil || !persistentIdentityMatches(p.Identity, after, backupState, absolute) {
			startErr = errors.New("updated service changed persistent configuration")
		}
	}
	if startErr == nil {
		// The new service owns the lock; atomically publish the helper's completion.
		s = &store.Store{Dir: absolute}
		if err = finish("succeeded", nil); err != nil {
			return err
		}
		_ = os.Remove(backup)
		_ = os.Remove(p.Staged)
		return nil
	}
	if client != nil {
		if err = service.Stop(absolute); err != nil {
			return fmt.Errorf("update health check failed and new service could not stop: %w", err)
		}
	}
	s, err = store.Open(absolute)
	if err != nil {
		return err
	}
	state.Phase = "rollback"
	state.RecoveryPending = true
	state.ChangedAt = time.Now().UTC()
	if err = s.WriteJSON("updates/state.json", state); err != nil {
		s.Close()
		return err
	}
	failed := p.Executable + ".failed-" + id
	if err = os.Rename(p.Executable, failed); err != nil {
		s.Close()
		return err
	}
	if err = os.Rename(backup, p.Executable); err != nil {
		s.Close()
		return err
	}
	if err = restorePersistent(s, backupState); err != nil {
		_ = finish("failed", errors.New("previous binary restored but configuration restore failed"))
		s.Close()
		return err
	}
	_ = os.Remove(failed)
	s.Close()
	if hash, e := digestFile(p.Executable); e != nil || hash != p.OldHash {
		return errors.New("restored executable hash mismatch")
	}
	client, err = service.StartExecutable(absolute, p.Executable)
	if err != nil {
		return fmt.Errorf("rollback restored executable but service restart failed: %w", err)
	}
	if err = checkService(client, absolute, p.OldVersion); err != nil {
		return fmt.Errorf("rollback readiness failed: %w", err)
	}
	after, err := identity(absolute)
	if err != nil || !persistentIdentityMatches(p.Identity, after, backupState, absolute) {
		return errors.New("rollback configuration verification failed")
	}
	s = &store.Store{Dir: absolute}
	state.RecoveryPending = false
	return finish("rolled_back", fmt.Errorf("new service failed health checks: %v; previous executable and service restored", startErr))
}

func backupStatePath(dir, id string) string { return filepath.Join(dir, "updates", id, "backup") }

func checkService(client *service.Client, dir, version string) error {
	transport := &http.Transport{Proxy: nil}
	defer transport.CloseIdleConnections()
	health := &http.Client{Timeout: 3 * time.Second, Transport: transport}
	resp, err := health.Get("http://" + client.Instance.Address + "/readyz")
	if err != nil {
		return fmt.Errorf("service readiness request failed: %w", err)
	}
	defer resp.Body.Close()
	var ready struct {
		Ready bool `json:"ready"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&ready) != nil || !ready.Ready {
		return errors.New("service is not ready")
	}
	body, err := client.Request("GET", "/api/status", nil)
	if err != nil {
		return err
	}
	var info struct {
		Version string `json:"version"`
		DataDir string `json:"dataDir"`
	}
	if json.Unmarshal(body, &info) != nil || info.Version != version || info.DataDir != dir {
		return errors.New("service identity check failed")
	}
	return nil
}

var persistentFiles = []string{"config.json", "control.key", "auth.json", "state/subscriptions.json", "state/schedules.json"}

func backupPersistent(s *store.Store, dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	backup := &store.Store{Dir: dir}
	for _, name := range persistentFiles {
		data, err := os.ReadFile(s.Path(name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err = backup.Write(name, data); err != nil {
			return err
		}
	}
	return nil
}

func restorePersistent(s *store.Store, dir string) error {
	for _, name := range persistentFiles {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			if err = os.Remove(s.Path(name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if err = s.Write(name, data); err != nil {
			return err
		}
	}
	return nil
}

func VerifyLocalBinary(ctx context.Context, executable, version, target string) error {
	return inspectBinary(ctx, executable, version, target)
}
