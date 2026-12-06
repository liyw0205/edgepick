package backup

import (
	"errors"
	"fmt"
	"os"

	"github.com/liyw0205/edgepick/internal/store"
)

const journalName = "state/restore-pending.json"

var settingsPaths = []string{"config.json", "state/subscriptions.json", "state/schedules.json"}
var ErrRollback = errors.New("配置回滚未完成，请修复存储问题并重启服务")

type originalFile struct {
	Exists bool   `json:"exists"`
	Data   []byte `json:"data"`
}

type journal struct {
	Files map[string]originalFile `json:"files"`
}

// A persisted undo journal makes interruption between file replacements recoverable.
func Commit(s *store.Store, values map[string]any) error {
	if len(values) != len(settingsPaths) {
		return errors.New("invalid restore transaction")
	}
	before := journal{Files: map[string]originalFile{}}
	for _, path := range settingsPaths {
		if _, ok := values[path]; !ok {
			return errors.New("missing restore settings")
		}
		b, err := s.Read(path, MaxSettingsBytes)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		before.Files[path] = originalFile{Exists: err == nil, Data: b}
	}
	if err := s.WriteJSON(journalName, before); err != nil {
		return err
	}
	for _, path := range settingsPaths {
		if err := s.WriteJSON(path, values[path]); err != nil {
			if rollbackErr := Recover(s); rollbackErr != nil {
				return errors.Join(err, ErrRollback, rollbackErr)
			}
			return err
		}
	}
	if err := s.Remove(journalName); err != nil {
		// Remove may have unlinked successfully but failed to sync its directory.
		if writeErr := s.WriteJSON(journalName, before); writeErr != nil {
			return errors.Join(err, ErrRollback, writeErr)
		}
		if rollbackErr := Recover(s); rollbackErr != nil {
			return errors.Join(err, ErrRollback, rollbackErr)
		}
		return err
	}
	return nil
}

// Recover runs before any manager loads persisted configuration.
func Recover(s *store.Store) error {
	var pending journal
	if err := s.ReadJSON(journalName, &pending); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("read restore rollback journal: %w", err)
	}
	if len(pending.Files) != len(settingsPaths) {
		return errors.New("invalid restore rollback journal")
	}
	for _, path := range settingsPaths {
		f, ok := pending.Files[path]
		if !ok || len(f.Data) > MaxSettingsBytes || !f.Exists && len(f.Data) != 0 {
			return errors.New("invalid restore rollback file")
		}
	}
	for _, path := range settingsPaths {
		f := pending.Files[path]
		var err error
		if f.Exists {
			err = s.Write(path, f.Data)
		} else {
			err = s.Remove(path)
			if errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		}
		if err != nil {
			return fmt.Errorf("restore rollback failed: %w", err)
		}
	}
	return s.Remove(journalName)
}

func Pending(s *store.Store) bool {
	_, err := s.Read(journalName, 64<<20)
	return !errors.Is(err, os.ErrNotExist)
}
