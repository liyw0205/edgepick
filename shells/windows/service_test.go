package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Run the test binary itself as a tiny replacement core. This exercises
// argument ordering, stdout/stderr merging and stdin shutdown on any host.
func TestMain(m *testing.M) {
	if len(os.Args) == 6 && os.Args[1] == "--data-dir" && os.Args[3] == "shell" {
		fmt.Fprintln(os.Stderr, "core diagnostic")
		fmt.Fprintln(os.Stdout, "BIND "+os.Args[5])
		host := "127.0.0.1"
		if os.Args[5] == "0.0.0.0" {
			// The shell advertises loopback as the embedded management endpoint
			// even though the listener is global.
			host = "127.0.0.1"
		}
		fmt.Printf("READY http://%s:%s/\n", host, os.Args[4])
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if line != "stop\n" {
			os.Exit(2)
		}
		fmt.Println("clean shutdown")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func await(t *testing.T, s *service, state string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		s.tick()
		if s.State == state {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("waiting for %q: %s", state, s.snapshot())
}

func TestLifecycle(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := newService(t.TempDir(), exe)
	t.Cleanup(func() {
		if s.child != nil {
			s.child.Process.Kill()
		}
	})
	s.start(19300)
	s.start(19301) // duplicate start cannot replace the running child
	await(t, s, "running")
	if s.URL != "http://127.0.0.1:19300/" || !strings.Contains(s.snapshot(), "core diagnostic") {
		t.Fatal(s.snapshot())
	}
	s.stop(19302)
	if s.State != "stopping" || s.URL != "" {
		t.Fatal(s.snapshot())
	}
	await(t, s, "running")
	if s.URL != "http://127.0.0.1:19302/" || newService(s.dir, exe).Port != 19302 {
		t.Fatal(s.snapshot())
	}
	s.stop(0)
	await(t, s, "stopped")
	if s.child != nil || strings.Count(s.snapshot(), "clean shutdown") != 2 {
		t.Fatal(s.snapshot())
	}
}

func TestInvalidPortAndFailedLaunch(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "port"), []byte("65536"), 0600); err != nil {
		t.Fatal(err)
	}
	s := newService(dir, filepath.Join(dir, "missing.exe"))
	for _, port := range []int{-1, 0, 65536} {
		s.start(port)
	}
	if s.State != "stopped" || s.Port != 19199 {
		t.Fatal(s.snapshot())
	}
	s.start(65535)
	if s.State != "error" || s.Error == "" || s.child != nil || s.URL != "" {
		t.Fatal(s.snapshot())
	}
}

func TestRestoresPersistedBind(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bind"), []byte("0.0.0.0"), 0600); err != nil {
		t.Fatal(err)
	}
	s := newService(dir, "unused")
	if s.Bind != "0.0.0.0" {
		t.Fatalf("bind = %q, want persisted global bind", s.Bind)
	}
}

func TestPersistsRequestedBind(t *testing.T) {
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := newService(dir, exe)
	s.start(19303, "0.0.0.0")
	t.Cleanup(func() {
		if s.child != nil {
			s.child.Process.Kill()
		}
	})
	await(t, s, "running")
	data, err := os.ReadFile(filepath.Join(dir, "bind"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != "0.0.0.0" {
		t.Fatalf("persisted bind = %q, want 0.0.0.0", data)
	}
}

func TestGlobalBindUsesLoopbackManagementURL(t *testing.T) {
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := newService(dir, exe)
	s.start(19304, "0.0.0.0")
	t.Cleanup(func() {
		if s.child != nil {
			s.child.Process.Kill()
		}
	})
	await(t, s, "running")
	if s.Bind != "0.0.0.0" || s.URL != "http://127.0.0.1:19304/" || !strings.Contains(s.snapshot(), "BIND 0.0.0.0") {
		t.Fatalf("bind=%q url=%q", s.Bind, s.URL)
	}
}

func TestRestartPersistsAndPassesNewBind(t *testing.T) {
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := newService(dir, exe)
	s.start(19305, "127.0.0.1")
	t.Cleanup(func() {
		if s.child != nil {
			s.child.Process.Kill()
		}
	})
	await(t, s, "running")
	s.Bind = "0.0.0.0"
	s.stop(19306)
	await(t, s, "running")
	data, err := os.ReadFile(filepath.Join(dir, "bind"))
	if err != nil {
		t.Fatal(err)
	}
	if s.URL != "http://127.0.0.1:19306/" || strings.TrimSpace(string(data)) != "0.0.0.0" || !strings.Contains(s.snapshot(), "BIND 0.0.0.0") {
		t.Fatalf("bind=%q url=%q snapshot=%s", s.Bind, s.URL, s.snapshot())
	}
}

func TestOnlyExpectedReadyLineAndBoundedLogs(t *testing.T) {
	s := newService(t.TempDir(), "unused")
	s.State = "starting"
	s.updates <- event{line: "READY http://127.0.0.1:19200/"}
	s.tick()
	if s.URL != "" || s.State != "starting" {
		t.Fatal(s.snapshot())
	}
	for i := range 201 {
		s.log(fmt.Sprint(i))
	}
	s.log("</script>")
	if len(s.Logs) != 200 || s.Logs[0] != "2" || strings.Contains(s.snapshot(), "</script>") {
		t.Fatal(s.snapshot())
	}
}

func TestOptimizationUsesLocalControlAPI(t *testing.T) {
	var polls, cancels int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-EdgePick-Control") != "fixture-control" {
			http.Error(w, "missing control", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/config":
			fmt.Fprint(w, `{"revision":17,"optimization":{"activeProfile":"relay"}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/jobs":
			var request struct {
				ProfileID      string `json:"profileId"`
				ConfigRevision int64  `json:"configRevision"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.ProfileID != "relay" || request.ConfigRevision != 17 {
				t.Errorf("unexpected start request: %+v err=%v", request, err)
			}
			fmt.Fprint(w, `{"id":"job-fixture","state":"running","stage":"probe"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/jobs/job-fixture":
			polls++
			fmt.Fprint(w, `{"id":"job-fixture","state":"running","stage":"probe","progress":{"done":2,"total":9,"passed":1,"failed":1}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/jobs/job-fixture/cancel":
			cancels++
			fmt.Fprint(w, `{"ok":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "control.key"), []byte("fixture-control"), 0600); err != nil {
		t.Fatal(err)
	}
	s := newService(dir, "unused")
	s.State, s.URL = "running", server.URL+"/"
	if err := s.startOptimization(); err != nil {
		t.Fatal(err)
	}
	if s.optimizationID != "job-fixture" {
		t.Fatalf("job was not tracked: %+v", s.Optimization)
	}
	s.optimizationAt = time.Now().Add(-time.Second)
	if !s.tick() || polls != 1 || s.Optimization["stage"] != "probe" {
		t.Fatalf("progress was not polled: %+v polls=%d", s.Optimization, polls)
	}
	if err := s.cancelOptimization(); err != nil || cancels != 1 {
		t.Fatalf("cancel request: cancels=%d err=%v", cancels, err)
	}
}

func TestDiscoversRunningOptimization(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-EdgePick-Control") != "fixture-control" {
			http.Error(w, "missing control", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/jobs" {
			fmt.Fprint(w, `{"items":[{"id":"external-job","state":"running","stage":"probe"}]}`)
			return
		}
		if r.URL.Path == "/api/jobs/external-job" {
			fmt.Fprint(w, `{"id":"external-job","state":"succeeded","resultCount":8}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "control.key"), []byte("fixture-control"), 0600); err != nil {
		t.Fatal(err)
	}
	s := newService(dir, "unused")
	s.State, s.URL = "running", server.URL+"/"
	if !s.tick() || s.optimizationID != "" || s.Optimization["id"] != "external-job" || s.Optimization["state"] != "succeeded" {
		t.Fatalf("running job not discovered and refreshed: %+v", s.Optimization)
	}
}
