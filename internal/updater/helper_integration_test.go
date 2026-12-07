package updater_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/restart"
	"github.com/liyw0205/edgepick/internal/server"
	"github.com/liyw0205/edgepick/internal/service"
	"github.com/liyw0205/edgepick/internal/store"
	"github.com/liyw0205/edgepick/internal/updater"
)

// The test executable doubles as two release versions and a failing migration.
func TestMain(m *testing.M) {
	args := os.Args[1:]
	if len(args) == 2 && args[0] == "__restart-helper" {
		if err := restart.RunHelper(os.Getenv("EDGEPICK_RESTART_DIR"), args[1]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(args) == 2 && args[0] == "__update-helper" {
		if err := updater.RunHelper(os.Getenv("EDGEPICK_UPDATE_DIR"), args[1]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(args) == 2 && args[0] == "version" && args[1] == "--json" {
		v, _ := fixtureVersion()
		_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"version": v, "target": updater.NativeTarget()})
		os.Exit(0)
	}
	if len(args) == 3 && args[0] == "--data-dir" && args[2] == "serve" {
		if err := fixtureServe(args[1]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fixtureVersion() (string, bool) {
	exe, _ := os.Executable()
	f, err := os.Open(exe)
	if err != nil {
		return "", false
	}
	defer f.Close()
	info, _ := f.Stat()
	buf := make([]byte, 64)
	_, _ = f.ReadAt(buf, info.Size()-64)
	for _, line := range strings.Split(string(buf), "\n") {
		if strings.HasPrefix(line, "edgepick-fixture:") {
			p := strings.Split(line, ":")
			return p[1], len(p) > 2 && p[2] == "fail"
		}
	}
	return "", false
}

func fixtureServe(dir string) error {
	v, fail := fixtureVersion()
	if fail {
		// Simulate a migration which wrote incompatible state before startup failed.
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"schemaVersion":999}`), 0600); err != nil {
			return err
		}
		return fmt.Errorf("fixture migration failed")
	}
	a, err := app.Open(dir, v)
	if err != nil {
		return err
	}
	defer a.Close()
	if blocked, err := os.ReadFile(filepath.Join(dir, "fixture-restart-fail-port")); err == nil && (strings.TrimSpace(string(blocked)) == "all" || strings.TrimSpace(string(blocked)) == strconv.Itoa(a.Config().Server.Port)) {
		return fmt.Errorf("fixture listener startup failed")
	}
	listener, err := net.Listen("tcp", a.Config().Server.Address())
	if err != nil {
		return err
	}
	inst := service.Instance{Address: listener.Addr().String(), ID: a.InstanceID, PID: os.Getpid()}
	if err = a.Store.WriteJSON("instance.json", inst); err != nil {
		listener.Close()
		return err
	}
	defer service.RemoveInstance(a.Store.Dir)
	h := &http.Server{Handler: server.New(a, fstest.MapFS{"index.html": {Data: []byte("EdgePick")}}), ReadHeaderTimeout: time.Second}
	done := make(chan error, 1)
	go func() { done <- h.Serve(listener) }()
	select {
	case <-a.Shutdown:
	case err = <-done:
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return h.Shutdown(ctx)
}

func copyTestExecutable(t *testing.T, dst, version string, fail bool) {
	t.Helper()
	exe, _ := os.Executable()
	in, err := os.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	marker := "\nedgepick-fixture:" + version
	if fail {
		marker += ":fail"
	}
	marker += "\n"
	_, err = io.WriteString(out, marker)
	if err != nil {
		t.Fatal(err)
	}
	if err = out.Close(); err != nil {
		t.Fatal(err)
	}
}

func hash(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}
func mustIP() netip.Addr { return netip.MustParseAddr("192.0.2.1") }

func TestHelperReplacementAndMigrationRollback(t *testing.T) {
	for _, tc := range []struct {
		schema  int
		fail    bool
		oldFail bool
	}{{1, false, false}, {1, true, false}, {2, false, false}, {2, true, false}, {2, true, true}} {
		t.Run(fmt.Sprintf("schema=%d/fail=%v/oldFail=%v", tc.schema, tc.fail, tc.oldFail), func(t *testing.T) {
			fail := tc.fail
			root := t.TempDir()
			dir := filepath.Join(root, ".cfip")
			s, err := store.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			port := listener.Addr().(*net.TCPAddr).Port
			_ = listener.Close()
			c := config.Default()
			c.SchemaVersion = tc.schema
			if tc.schema == 1 {
				c.Optimization.TopN = 50
				c.Optimization.SortMetric = "tcpMeanMs"
			} else {
				c.Optimization.TopN = 25
				c.Optimization.PerRegionLimit = 0
				c.Optimization.SortMetric = "proxyMeanMs"
			}
			c.Server.Bind = "127.0.0.1"
			c.Server.Port = port
			c.Edgetunnel.Host = "worker.example.net"
			c.Edgetunnel.UUID = "12345678-1234-4234-8234-123456789abc"
			legacyData, _ := json.Marshal(c)
			var legacyConfig map[string]any
			_ = json.Unmarshal(legacyData, &legacyConfig)
			if tc.schema == 1 {
				delete(legacyConfig["optimization"].(map[string]any), "perRegionLimit")
			}
			if err = s.WriteJSON("config.json", legacyConfig); err != nil {
				t.Fatal(err)
			}
			_ = s.Close()
			a, err := app.Open(dir, "v0.1.0")
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err = a.Auth.Setup("fixture-token-at-least-16", "fixture-token-at-least-16", "local"); err != nil {
				t.Fatal(err)
			}
			snapshot := model.Snapshot{RunID: "fixture", ProfileID: "official", Results: []model.Result{{Candidate: model.Candidate{IP: mustIP(), Port: 443, Scheme: "https"}, TraceVerified: true, TCPMeanMs: 10}}}
			snapshot.SortMetric = "tcpMeanMs"
			_ = a.Store.WriteJSON("results/official/fixture/snapshot.json", snapshot)
			_ = a.Store.WriteJSON("state/official-current.json", map[string]string{"runId": "fixture"})
			a.Subscriptions.Verify = func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error { return nil }
			if _, err = a.Subscriptions.Generate(context.Background(), c, "official"); err != nil {
				t.Fatal(err)
			}
			links, err := a.Subscriptions.Links("official", "http://127.0.0.1:"+strconv.Itoa(port))
			if err != nil {
				t.Fatal(err)
			}
			_ = a.Close()
			id := strings.Repeat("a", 24)
			updateDir := filepath.Join(dir, "updates", id)
			if err = os.MkdirAll(updateDir, 0700); err != nil {
				t.Fatal(err)
			}
			suffix := ""
			if strings.HasPrefix(updater.NativeTarget(), "windows-") {
				suffix = ".exe"
			}
			old := filepath.Join(root, "edgepick"+suffix)
			staged := filepath.Join(updateDir, "new-edgepick"+suffix)
			copyTestExecutable(t, old, "v0.1.0", tc.oldFail)
			copyTestExecutable(t, staged, "v0.2.0", fail)
			oldMode := os.FileMode(0700)
			if tc.schema == 2 {
				oldMode = 0755
			}
			if suffix == "" {
				if err = os.Chmod(old, oldMode); err != nil {
					t.Fatal(err)
				}
			}
			if err = updater.VerifyLocalBinary(context.Background(), staged, "v0.2.0", updater.NativeTarget()); err != nil {
				t.Fatal(err)
			}
			identity := map[string]string{}
			for _, name := range []string{"config.json", "control.key", "state/subscriptions.json", "state/schedules.json"} {
				if _, err = os.Stat(filepath.Join(dir, name)); os.IsNotExist(err) {
					identity[name] = ""
				} else {
					identity[name] = hash(t, filepath.Join(dir, name))
				}
			}
			s, err = store.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			p := updater.Plan{ID: id, DataDir: dir, Executable: old, Staged: staged, OldHash: hash(t, old), NewHash: hash(t, staged), OldVersion: "v0.1.0", Version: "v0.2.0", Target: updater.NativeTarget(), Identity: identity}
			if err = s.WriteJSON("updates/"+id+"/plan.json", p); err != nil {
				t.Fatal(err)
			}
			if err = s.WriteJSON("updates/state.json", updater.State{ID: id, Phase: "restarting", Version: p.Version, ChangedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			_ = s.Close()
			t.Cleanup(func() { _ = service.Stop(dir) })
			authHash := hash(t, filepath.Join(dir, "auth.json"))
			err = updater.RunHelper(dir, id)
			if tc.oldFail {
				var failed updater.State
				journal := &store.Store{Dir: dir}
				if readErr := journal.ReadJSON("updates/state.json", &failed); readErr != nil {
					t.Fatal(readErr)
				}
				if err == nil || failed.Phase != "failed" || !failed.RecoveryPending || !failed.Busy() || !strings.Contains(failed.Error, "service restart failed") {
					t.Fatalf("failed recovery reported completion: %+v err=%v", failed, err)
				}
				if hash(t, old) != p.OldHash {
					t.Fatal("old executable was not restored")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if suffix == "" {
				info, err := os.Stat(old)
				if err != nil {
					t.Fatal(err)
				}
				if info.Mode().Perm() != oldMode {
					t.Fatalf("update changed executable permissions: got %o, want %o", info.Mode().Perm(), oldMode)
				}
			}
			client, err := service.Connect(dir)
			if err != nil {
				t.Fatal(err)
			}
			body, err := client.Request("GET", "/api/update/state", nil)
			if err != nil {
				t.Fatal(err)
			}
			var state updater.State
			_ = json.Unmarshal(body, &state)
			want := "succeeded"
			if fail {
				want = "rolled_back"
			}
			if state.Phase != want || state.RecoveryPending {
				t.Fatalf("state: %s", body)
			}
			if hash(t, filepath.Join(dir, "auth.json")) != authHash {
				t.Fatal("authentication changed during update or recovery")
			}
			response, err := http.Get(links["v2ray"])
			if err != nil {
				t.Fatal(err)
			}
			data, _ := io.ReadAll(response.Body)
			response.Body.Close()
			if response.StatusCode != 200 || len(bytes.TrimSpace(data)) == 0 {
				t.Fatalf("subscription lost: %d", response.StatusCode)
			}
			if fail {
				if hash(t, filepath.Join(dir, "config.json")) != identity["config.json"] {
					t.Fatal("configuration was not restored after failed startup")
				}
			} else if tc.schema == 1 {
				data, readErr := os.ReadFile(filepath.Join(dir, "config.json"))
				var migrated config.Config
				if readErr != nil || json.Unmarshal(data, &migrated) != nil || migrated.SchemaVersion != 2 || migrated.Optimization.TopN != 100 || migrated.Optimization.SortMetric != "proxyMeanMs" || migrated.Optimization.PerRegionLimit != 10 {
					t.Fatalf("legacy configuration was not migrated: %+v err=%v", migrated.Optimization, readErr)
				}
			} else if hash(t, filepath.Join(dir, "config.json")) != identity["config.json"] {
				t.Fatal("retired metric rewrote persisted schema-two configuration during update")
			}
			body, err = client.Request("GET", "/api/config", nil)
			if err != nil {
				t.Fatal(err)
			}
			var effective config.Config
			if err = json.Unmarshal(body, &effective); err != nil || effective.Optimization.SortMetric != "tcpMeanMs" {
				t.Fatalf("updated service still uses retired proxy metric: err=%v", err)
			}
			if hash(t, filepath.Join(dir, "state/subscriptions.json")) != identity["state/subscriptions.json"] {
				t.Fatal("subscription keys changed")
			}
			if err = service.Stop(dir); err != nil {
				t.Fatal(err)
			}
		})
	}
}
