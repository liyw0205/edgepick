package backup

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/scheduler"
	"github.com/liyw0205/edgepick/internal/store"
	"github.com/liyw0205/edgepick/internal/subscription"
)

func fixture() Document {
	items := []subscription.Subscription{}
	for _, id := range []string{"official", "relay"} {
		items = append(items, subscription.Subscription{ID: id, Name: id, NameTemplate: subscription.DefaultNameTemplate, ProfileIDs: []string{id}, Family: "dual", Scheme: "all", NodeLimit: 50, Revision: 1, Key: store.Secret()})
	}
	return Document{Format: "edgepick-config", FormatVersion: 1, CreatedAt: time.Now().UTC().Truncate(time.Second), Version: "test", Config: config.Default(), Subscriptions: items, Schedules: []scheduler.Schedule{}}
}

func zipBytes(t *testing.T, names []string, data []byte, mode os.FileMode) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, name := range names {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(mode)
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestArchiveRoundTripAndValidation(t *testing.T) {
	d := fixture()
	d.Config.Edgetunnel.Host = "worker.example.com"
	d.Config.Edgetunnel.UUID = "12345678-1234-4234-8234-123456789abc"
	b, err := Encode(d)
	if err != nil {
		t.Fatal(err)
	}
	next, err := Decode(b)
	if err != nil || !reflect.DeepEqual(next, d) {
		t.Fatalf("roundtrip: %v", err)
	}
	jsonData, _ := json.Marshal(d)
	for _, names := range [][]string{{"../settings.json"}, {"/settings.json"}, {`..\settings.json`}, {"settings.json", "settings.json"}, {"settings.json", "auth.json"}, {"folder/settings.json"}, {}} {
		if _, err := Decode(zipBytes(t, names, jsonData, 0600)); err == nil {
			t.Fatalf("accepted ZIP entries: %v", names)
		}
	}
	if _, err := Decode(zipBytes(t, []string{"settings.json"}, jsonData, os.ModeSymlink|0600)); err == nil {
		t.Fatal("accepted symlink")
	}
	if _, err := Decode(zipBytes(t, []string{"settings.json"}, bytes.Repeat([]byte("a"), MaxSettingsBytes+1), 0600)); err == nil {
		t.Fatal("accepted decompression bomb")
	}
	for _, b := range [][]byte{nil, []byte("not a zip"), b[:len(b)/2], make([]byte, MaxArchiveBytes+1), zipBytes(t, []string{"settings.json"}, append(jsonData, []byte(" {}")...), 0600), zipBytes(t, []string{"settings.json"}, []byte(`{"unknown":true}`), 0600)} {
		if _, err := Decode(b); err == nil {
			t.Fatal("accepted invalid archive")
		}
	}
	for _, mutate := range []func(*Document){
		func(d *Document) { d.FormatVersion = 999 },
		func(d *Document) { d.Config.Server.Port = 0 },
		func(d *Document) { d.Subscriptions[0].Key = "bad" },
		func(d *Document) { d.Subscriptions[1].ID = "official" },
		func(d *Document) { d.Subscriptions[0].CurrentRevision = "old-publication" },
		func(d *Document) {
			d.Schedules = []scheduler.Schedule{{ID: "x", Name: "x", ProfileID: "relay", Kind: "interval", IntervalMinutes: 0, Timezone: "UTC", Revision: 1}}
		},
	} {
		bad := fixture()
		mutate(&bad)
		data, _ := json.Marshal(bad)
		if _, err := Decode(zipBytes(t, []string{"settings.json"}, data, 0600)); err == nil {
			t.Fatal("accepted invalid settings")
		}
	}
}

func TestDecodeLegacyBackupFillsCurrentDefaults(t *testing.T) {
	d := fixture()
	d.Version = "v0.1.0-rc.13"
	data, _ := json.Marshal(d)
	legacy := bytes.Replace(data, []byte(`,"sourceCandidateLimit":5000`), nil, 1)
	if bytes.Equal(legacy, data) {
		t.Fatal("fixture no longer contains sourceCandidateLimit")
	}
	next, err := Decode(zipBytes(t, []string{"settings.json"}, legacy, 0600))
	if err != nil {
		t.Fatal(err)
	}
	if next.Config.Optimization.SourceCandidateLimit != config.Default().Optimization.SourceCandidateLimit {
		t.Fatalf("legacy source limit not migrated: %d", next.Config.Optimization.SourceCandidateLimit)
	}
}

func TestManagerCapacityDownloadDeleteAndPermissions(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := New(s)
	b, err := Encode(fixture())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	accepted := []Item{}
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			item, err := m.Save(b)
			if err != nil && !errors.Is(err, ErrFull) {
				t.Error(err)
			}
			if err == nil {
				mu.Lock()
				accepted = append(accepted, item)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	items, err := m.List()
	if err != nil || len(accepted) != Limit || len(items) != Limit {
		t.Fatalf("capacity: %d %v", len(items), err)
	}
	content, _, err := m.Read(items[0].ID)
	if err != nil || !bytes.Equal(b, content) {
		t.Fatal("download changed ZIP")
	}
	info, _ := os.Stat(s.Path("backups/" + items[0].ID + ".zip"))
	if info.Mode().Perm() != 0600 {
		t.Fatal("unsafe backup permissions")
	}
	if err := m.Delete("../config.json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("path traversal accepted")
	}
	if _, _, err := m.Read("../config.json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("path traversal read accepted")
	}
	if err := m.Delete(items[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Save(b); err != nil {
		t.Fatal("deleted slot not reusable", err)
	}
	if _, err := m.Save([]byte("bad")); err == nil {
		t.Fatal("invalid upload saved")
	}
}

func TestBackupDirectorySymlinkRejected(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := os.Symlink(t.TempDir(), s.Path("backups")); err != nil {
		t.Skip(err)
	}
	m := New(s)
	b, _ := Encode(fixture())
	if _, err := m.List(); err == nil {
		t.Fatal("listed symlinked backup directory")
	}
	if _, err := m.Save(b); err == nil {
		t.Fatal("saved through symlinked directory")
	}
}

func TestTransactionRollbackAndCrashRecovery(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	original := map[string][]byte{"config.json": []byte(`{"old":true}`), "state/subscriptions.json": []byte(`[]`)}
	for path, data := range original {
		if err := s.Write(path, data); err != nil {
			t.Fatal(err)
		}
	}
	values := map[string]any{"config.json": map[string]bool{"new": true}, "state/subscriptions.json": func() {}, "state/schedules.json": []int{}}
	if err := Commit(s, values); err == nil {
		t.Fatal("invalid transaction succeeded")
	}
	for path, want := range original {
		got, _ := s.Read(path, MaxSettingsBytes)
		if !bytes.Equal(got, want) {
			t.Fatal("rollback failed", path)
		}
	}
	if _, err := os.Stat(s.Path("state/schedules.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rollback created missing schedule file")
	}
	if Pending(s) {
		t.Fatal("rollback left pending journal")
	}
	before := journal{Files: map[string]originalFile{}}
	for _, path := range settingsPaths {
		b, ok := original[path]
		before.Files[path] = originalFile{Exists: ok, Data: b}
	}
	if err := s.WriteJSON(journalName, before); err != nil {
		t.Fatal(err)
	}
	for _, path := range settingsPaths {
		if err := s.Write(path, []byte(`{"partial":true}`)); err != nil {
			t.Fatal(err)
		}
	}
	if err := Recover(s); err != nil {
		t.Fatal(err)
	}
	for path, want := range original {
		got, _ := s.Read(path, MaxSettingsBytes)
		if !bytes.Equal(got, want) {
			t.Fatal("crash rollback failed", path)
		}
	}
	values["state/subscriptions.json"] = []int{}
	if err := Commit(s, values); err != nil {
		t.Fatal(err)
	}
	if Pending(s) {
		t.Fatal("successful commit left journal")
	}
	before.Files["../../escape"] = originalFile{Exists: true, Data: []byte("unsafe")}
	if err := s.WriteJSON(journalName, before); err != nil {
		t.Fatal(err)
	}
	if err := Recover(s); err == nil {
		t.Fatal("malformed journal accepted")
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "escape")); err == nil {
		t.Fatal("escaped journal path")
	}
}
