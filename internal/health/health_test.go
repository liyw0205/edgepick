package health

import (
	"testing"
	"time"
)

func TestAvailabilityAlertsPersistAndRecover(t *testing.T) {
	now := time.Now().UTC()
	priorSuccess := now.Add(-time.Hour)
	state := Summary{Total: 4, Passed: 1, Failed: 3, LastSuccessAt: &priorSuccess}
	applyOutcome(&state, now, 50, 2)
	if state.State != "degraded" || state.AvailabilityPercent != 25 || state.OverallOffline || state.ConsecutiveFailures != 1 || state.Alert != "" {
		t.Fatalf("first low-availability outcome: %+v", state)
	}
	state.Passed, state.Failed = 0, 4
	applyOutcome(&state, now.Add(time.Minute), 50, 2)
	if state.State != "degraded" || !state.OverallOffline || state.ConsecutiveFailures != 2 || state.Alert == "" {
		t.Fatalf("alert/overall-offline guard not recorded: %+v", state)
	}
	lastSuccess := *state.LastSuccessAt
	state.Passed, state.Failed = 4, 0
	applyOutcome(&state, now.Add(2*time.Minute), 50, 2)
	if state.State != "succeeded" || state.OverallOffline || state.ConsecutiveFailures != 0 || state.Alert != "" || !state.LastSuccessAt.After(lastSuccess) {
		t.Fatalf("recovery did not clear alert: %+v", state)
	}
}
