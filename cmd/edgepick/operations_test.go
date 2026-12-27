package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/server"
	"github.com/liyw0205/edgepick/internal/service"
)

func TestOptimizeCLIProcess(t *testing.T) {
	dir := os.Getenv("EDGEPICK_OPTIMIZE_TEST_DIR")
	if dir == "" {
		return
	}
	if err := operation(dir, []string{"optimize", "--profile", "relay", "--publish", "--json"}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func TestOptimizePublishCLIExitCodeAndSavedResults(t *testing.T) {
	dir := t.TempDir()
	a, err := app.OpenIdle(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	c := a.Config()
	c.Optimization.Download.Enabled = false
	c.Optimization.VerifyWSBeforePublish = true
	c.Edgetunnel.Host, c.Edgetunnel.UUID = "worker.example.net", "12345678-1234-4234-8234-123456789abc"
	c.Sources = append(c.Sources, config.Source{ID: "fixture", Name: "Fixture", Kind: "text", Content: "192.0.2.1:443", Enabled: true})
	p := c.Profiles["relay"]
	p.SourceIDs = []string{"fixture"}
	c.Profiles["relay"] = p
	raw, _ := json.Marshal(c)
	var patch map[string]any
	if err := json.Unmarshal(raw, &patch); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.PatchConfig(patch); err != nil {
		t.Fatal(err)
	}
	a.Jobs.Families = func() (bool, bool) { return true, true }
	a.Jobs.Probe = func(_ context.Context, candidate model.Candidate, _ config.Optimization) (model.Result, error) {
		return model.Result{Candidate: candidate, TraceVerified: true, TCPMeanMs: 10}, nil
	}
	h := httptest.NewServer(server.New(a, fstest.MapFS{"index.html": {Data: []byte("fixture")}}))
	defer h.Close()
	if err := a.Store.WriteJSON("instance.json", service.Instance{Address: strings.TrimPrefix(h.URL, "http://"), ID: a.InstanceID, PID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	for _, fail := range []bool{true, false} {
		a.Subscriptions.Verify = func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error {
			if fail {
				return errors.New("fixture WS failure")
			}
			return nil
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestOptimizeCLIProcess$")
		cmd.Env = append(os.Environ(), "EDGEPICK_OPTIMIZE_TEST_DIR="+dir)
		output, err := cmd.CombinedOutput()
		if fail {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(output), `"state": "partial"`) || !strings.Contains(string(output), "IP results saved") {
				t.Fatalf("partial CLI exit: %v\n%s", err, output)
			}
		} else if err != nil || !strings.Contains(string(output), `"state": "succeeded"`) {
			t.Fatalf("successful CLI exit: %v\n%s", err, output)
		}
		if snapshot, err := a.Jobs.Results("relay", ""); err != nil || len(snapshot.Results) != 1 {
			t.Fatalf("CLI lost IP results: %+v %v", snapshot, err)
		}
	}
}
