package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/risk"
)

func TestExitRiskAPIAuthRevisionAndFixedSnapshot(t *testing.T) {
	a, err := app.OpenIdle(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	c, _, err := a.PatchConfig(map[string]any{"revision": float64(1), "edgetunnel": map[string]any{"host": "worker.example.com", "uuid": "00000000-0000-4000-8000-000000000001"}})
	if err != nil {
		t.Fatal(err)
	}
	row := model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}, TraceVerified: true}
	if err = a.Store.WriteJSON("results/official/original/snapshot.json", model.Snapshot{RunID: "original", ProfileID: "official", Results: []model.Result{row}}); err != nil {
		t.Fatal(err)
	}
	a.Risk.Check = func(context.Context) error { return nil }
	a.Risk.Measure = func(_ context.Context, candidate model.Candidate, _ config.Edgetunnel) (risk.Info, error) {
		if candidate.Key() != row.Key() {
			t.Error("endpoint escaped snapshot")
		}
		score := float64(0)
		return risk.Info{IP: netip.MustParseAddr("203.0.113.7"), Score: &score}, nil
	}
	s := New(a, fstest.MapFS{"index.html": {Data: []byte("test")}})
	request := func(method, body string, local bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/exit-risk", strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Content-Type", "application/json")
		if local {
			r.Header.Set("X-EdgePick-Control", a.ControlKey)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	if request("GET", "", false).Code != 401 {
		t.Fatal("unauthenticated risk records exposed")
	}
	body := map[string]any{"profileId": "official", "runId": "original", "endpoints": []string{row.Key()}, "configRevision": c.Revision - 1}
	data, _ := json.Marshal(body)
	if request("POST", string(data), true).Code != 409 {
		t.Fatal("stale revision accepted")
	}
	body["configRevision"] = c.Revision
	body["endpoints"] = []string{"https://192.0.2.2:443"}
	data, _ = json.Marshal(body)
	if request("POST", string(data), true).Code != 422 {
		t.Fatal("unknown endpoint accepted")
	}
	body["endpoints"] = []string{row.Key()}
	data, _ = json.Marshal(body)
	w := request("POST", string(data), true)
	if w.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		tasks := a.Risk.Tasks()
		if len(tasks) > 0 && tasks[0].State == "succeeded" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	w = request("GET", "", true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"fraudScore":0`) || strings.Contains(w.Body.String(), c.Edgetunnel.UUID) {
		t.Fatalf("risk response: %s", w.Body)
	}
	snapshot, err := a.Jobs.Results("official", "original")
	if err != nil || len(snapshot.Results) != 1 {
		t.Fatal("risk changed original snapshot")
	}
}
