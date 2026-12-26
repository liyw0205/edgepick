package main

import (
	"bufio"
	"fmt"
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
		fmt.Printf("READY http://127.0.0.1:%s/\n", os.Args[4])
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
