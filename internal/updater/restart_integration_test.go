package updater_test

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/restart"
	"github.com/liyw0205/edgepick/internal/service"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestRealListenerRestartAndRollbackPreserveAuthentication(t *testing.T) {
	for _, mode := range []string{"success", "rollback", "recovery-failure"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			ports := []int{}
			listeners := []net.Listener{}
			for range 2 {
				listener, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				ports = append(ports, listener.Addr().(*net.TCPAddr).Port)
				listeners = append(listeners, listener)
			}
			for _, listener := range listeners {
				_ = listener.Close()
			}
			c := config.Default()
			c.Server = config.Server{Bind: "127.0.0.1", Port: ports[0]}
			seed, err := app.OpenIdle(dir, "v0.1.0")
			if err != nil {
				t.Fatal(err)
			}
			key, session, err := seed.Auth.Setup("fixture8", "fixture8", "peer")
			if err != nil {
				t.Fatal(err)
			}
			if err = seed.Store.WriteJSON("config.json", c); err != nil {
				t.Fatal(err)
			}
			if err = seed.Close(); err != nil {
				t.Fatal(err)
			}
			exe := filepath.Join(t.TempDir(), "edgepick")
			copyTestExecutable(t, exe, "v0.1.0", false)
			client, err := service.StartExecutable(dir, exe)
			if err != nil {
				t.Fatal(err)
			}
			defer service.Stop(dir)
			oldID := client.Instance.ID
			_, err = client.Request("PATCH", "/api/config", map[string]any{"revision": 1, "server": map[string]any{"port": ports[1]}})
			if err != nil {
				t.Fatal(err)
			}
			if mode != "success" {
				blocked := fmt.Sprint(ports[1])
				if mode == "recovery-failure" {
					blocked = "all"
				}
				if err = os.WriteFile(filepath.Join(dir, "fixture-restart-fail-port"), []byte(blocked), 0600); err != nil {
					t.Fatal(err)
				}
			}
			response, err := client.Request("POST", "/api/service/restart", map[string]any{"configRevision": 2})
			if err != nil {
				t.Fatal(err)
			}
			var accepted struct {
				State restart.State `json:"state"`
			}
			if json.Unmarshal(response, &accepted) != nil || accepted.State.ID == "" || accepted.State.Phase != "prepared" {
				t.Fatalf("response: %s", response)
			}
			deadline := time.Now().Add(15 * time.Second)
			var final restart.State
			for time.Now().Before(deadline) {
				final = restart.State{}
				_ = (&store.Store{Dir: dir}).ReadJSON("restart/state.json", &final)
				if !final.Busy() || final.Phase == "failed" {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			want, port, revision := "succeeded", ports[1], int64(2)
			if mode == "recovery-failure" {
				if final.Phase != "failed" || !final.RecoveryPending || final.Error == "" {
					t.Fatal("recovery failure masked", final)
				}
				if _, err = service.Connect(dir); err == nil {
					t.Fatal("failed recovery reported a live service")
				}
				return
			}
			if mode == "rollback" {
				want, port, revision = "rolled_back", ports[0], 3
			}
			if final.Phase != want || final.RecoveryPending || final.InstanceID == oldID || final.InstanceID == "" {
				t.Fatalf("restart: %+v", final)
			}
			client, err = service.Connect(dir)
			if err != nil || client.Instance.ID != final.InstanceID {
				t.Fatal("connection", err)
			}
			var saved config.Config
			if err = (&store.Store{Dir: dir}).ReadJSON("config.json", &saved); err != nil || saved.Server.Port != port || saved.Revision != revision {
				t.Fatal("configuration", saved.Server, saved.Revision, err)
			}
			if err = service.Stop(dir); err != nil {
				t.Fatal(err)
			}
			reopened, err := app.OpenIdle(dir, "v0.1.0")
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			got, ok := reopened.Auth.Check(key)
			if !ok || got.CSRF != session.CSRF {
				t.Fatal("authentication changed during restart")
			}
		})
	}
}
