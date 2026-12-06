package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/backup"
	"github.com/liyw0205/edgepick/internal/scheduler"
)

func TestBackupRestoresSettingsWithoutChangingAuthOrResults(t *testing.T) {
	dir := t.TempDir()
	a, err := OpenIdle(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if a != nil {
			a.Close()
		}
	}()
	key, _, err := a.Auth.Setup("fixture8", "fixture8", "test")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = a.PatchConfig(map[string]any{"revision": float64(1), "edgetunnel": map[string]any{"host": "worker.example.com", "uuid": "12345678-1234-4234-8234-123456789abc"}})
	if err != nil {
		t.Fatal(err)
	}
	schedule, err := a.Scheduler.Save(scheduler.Schedule{ID: "daily", Name: "daily", Enabled: true, ProfileID: "official", Kind: "interval", IntervalMinutes: 60, Timezone: "Asia/Shanghai"}, true)
	if err != nil {
		t.Fatal(err)
	}
	a.Store.Write("snapshots/fixture.txt", []byte("keep saved results"))
	a.Store.Write("subscriptions/fixture.txt", []byte("keep published files"))
	unchanged := map[string][]byte{}
	for _, path := range []string{"auth.json", "control.key", "snapshots/fixture.txt", "subscriptions/fixture.txt"} {
		b, err := a.Store.Read(path, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		unchanged[path] = b
	}
	item, err := a.CreateBackup()
	if err != nil {
		t.Fatal(err)
	}
	_, doc, err := a.Backups.Read(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	oldSubKey := doc.Subscriptions[0].Key
	a.Subscriptions.Rotate(doc.Subscriptions[0].ID)
	a.Scheduler.Remove(schedule.ID)
	a.Scheduler.Save(scheduler.Schedule{ID: "other", Name: "other", ProfileID: "relay", Kind: "interval", IntervalMinutes: 5, Timezone: "UTC"}, true)
	_, _, err = a.PatchConfig(map[string]any{"revision": float64(a.Config().Revision), "edgetunnel": map[string]any{"host": "changed.example.com", "uuid": ""}, "optimization": map[string]any{"topN": 5}})
	if err != nil {
		t.Fatal(err)
	}
	rev := a.Config().Revision
	if _, err := a.RestoreBackup(item.ID, rev-1); !errors.Is(err, ErrConflict) {
		t.Fatal("stale restore accepted", err)
	}
	restart, err := a.RestoreBackup(item.ID, rev)
	if err != nil || restart {
		t.Fatal("restore", restart, err)
	}
	if a.Config().Revision != rev+1 || a.Config().Edgetunnel != doc.Config.Edgetunnel || a.Config().Optimization.TopN != 100 {
		t.Fatal("main config not restored")
	}
	if _, ok := a.Subscriptions.Authorize(oldSubKey); !ok {
		t.Fatal("subscription key not restored")
	}
	if _, ok := a.Auth.Check(key); !ok {
		t.Fatal("active login session invalidated")
	}
	if a.Scheduler.List()[0].ID != schedule.ID || !a.Scheduler.List()[0].NextAt.After(time.Now()) {
		t.Fatal("schedule not restored or cursor not reset")
	}
	if a.Scheduler.List()[0].Revision <= schedule.Revision {
		t.Fatal("restore reused a deleted schedule revision")
	}
	if _, err := a.Scheduler.Save(schedule, false); err == nil {
		t.Fatal("stale schedule saved after restore")
	}
	for path, want := range unchanged {
		got, _ := a.Store.Read(path, 1<<20)
		if !bytes.Equal(got, want) {
			t.Fatal("changed excluded file", path)
		}
	}
	if a.Maintenance() {
		t.Fatal("restore left maintenance active")
	}
	a.Close()
	a = nil
	a, err = OpenIdle(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	if a.Config().Edgetunnel != doc.Config.Edgetunnel || a.Scheduler.List()[0].ID != schedule.ID {
		t.Fatal("restore not persisted across restart")
	}
	if _, ok := a.Subscriptions.Authorize(oldSubKey); !ok {
		t.Fatal("restored key not persisted")
	}
}

func TestBackupRestoresDifferentListenerAndRejectsOccupiedPort(t *testing.T) {
	a, err := OpenIdle(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	item, err := a.CreateBackup()
	if err != nil {
		t.Fatal(err)
	}
	_, doc, _ := a.Backups.Read(item.ID)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	doc.Config.Server.Bind, doc.Config.Server.Port = "127.0.0.1", listener.Addr().(*net.TCPAddr).Port
	b, err := backup.Encode(doc)
	if err != nil {
		t.Fatal(err)
	}
	uploaded, err := a.Backups.Save(b)
	if err != nil {
		t.Fatal(err)
	}
	rev := a.Config().Revision
	if _, err := a.RestoreBackup(uploaded.ID, rev); err == nil || a.Config().Revision != rev {
		t.Fatal("occupied port restored")
	}
	listener.Close()
	restart, err := a.RestoreBackup(uploaded.ID, rev)
	if err != nil || !restart || a.ListeningServer.Port != 19199 {
		t.Fatal("listener change contract", restart, err)
	}
}

func TestStartupRecoversInterruptedRestoreAndMaintenanceBlocksWrites(t *testing.T) {
	dir := t.TempDir()
	a, err := OpenIdle(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	item, err := a.CreateBackup()
	if err != nil {
		t.Fatal(err)
	}
	a.restoring.Store(true)
	if _, err := a.CreateBackup(); !errors.Is(err, ErrBackupBusy) {
		t.Fatal("backup during maintenance")
	}
	if _, err := a.RestoreBackup(item.ID, 1); !errors.Is(err, ErrBackupBusy) {
		t.Fatal("restore during maintenance")
	}
	if _, _, err := a.PatchConfig(map[string]any{"revision": float64(1)}); err == nil {
		t.Fatal("patch during maintenance")
	}
	if _, err := a.Jobs.Start(a.Config(), "official"); err == nil {
		t.Fatal("job during maintenance")
	}
	if err := a.Updater.Begin(); err == nil {
		t.Fatal("update during maintenance")
	}
	a.restoring.Store(false)
	files := map[string]any{}
	for _, path := range []string{"config.json", "state/subscriptions.json", "state/schedules.json"} {
		data, err := a.Store.Read(path, backup.MaxSettingsBytes)
		files[path] = map[string]any{"exists": err == nil, "data": data}
	}
	want := a.Config()
	if err := a.Store.WriteJSON("state/restore-pending.json", map[string]any{"files": files}); err != nil {
		t.Fatal(err)
	}
	if err := a.Store.Write("config.json", []byte(`{"broken":true}`)); err != nil {
		t.Fatal(err)
	}
	a.Close()
	a, err = OpenIdle(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	got, _ := json.Marshal(a.Config())
	expected, _ := json.Marshal(want)
	if !bytes.Equal(got, expected) {
		t.Fatal("startup did not recover config")
	}
	if _, err := os.Stat(a.Store.Path("state/restore-pending.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("startup left restore journal")
	}
	if a.ControlKey == "" {
		t.Fatal("lost local control key")
	}
}
