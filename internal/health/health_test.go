package health

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/maintenance"
)

func TestRepairCallbacksRemainOffByDefault(t *testing.T) {
	state := Summary{State: "degraded"}
	calls := 0
	cb := func(context.Context, string, Summary) error { calls++; return nil }
	fs, rs := runRepairs(context.Background(), config.HealthOptions{}, nil, cb, cb, "p", &state)
	if calls != 0 || fs != "" || rs != "" {
		t.Fatalf("default-off repairs ran: calls=%d fallback=%q reoptimize=%q", calls, fs, rs)
	}
}

func TestFallbackRequiresCompletedDegradedCheck(t *testing.T) {
	for _, tc := range []struct {
		name      string
		state     Summary
		probeErr  error
		cancel    bool
		wantCalls int
	}{
		{name: "degraded", state: Summary{State: "degraded"}, wantCalls: 1},
		{name: "offline is skipped to protect against network outage", state: Summary{State: "degraded", OverallOffline: true}, wantCalls: 0},
		{name: "healthy", state: Summary{State: "succeeded"}},
		{name: "cancelled", state: Summary{State: "cancelled"}, probeErr: context.Canceled},
		{name: "network timeout", state: Summary{State: "timed_out"}, probeErr: context.DeadlineExceeded},
		{name: "context already cancelled", state: Summary{State: "degraded"}, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			cb := func(context.Context, string, Summary) error { calls++; return nil }
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancel {
				cancel()
			}
			opts := config.HealthOptions{FallbackEnabled: true}
			fs, _ := runRepairs(ctx, opts, tc.probeErr, cb, nil, "p", &tc.state)
			if calls != tc.wantCalls {
				t.Fatalf("calls=%d want %d", calls, tc.wantCalls)
			}
			if tc.wantCalls == 1 && fs != "callback_completed_recovery_unverified" {
				t.Fatalf("fallback status=%q", fs)
			}
			if tc.state.OverallOffline && fs == "" {
				t.Fatal("offline repair was not explicitly skipped")
			}
		})
	}
}

func TestReoptimizationCallbackIsOptInAndErrorIsVisible(t *testing.T) {
	state := Summary{State: "degraded"}
	calls := 0
	callback := func(ctx context.Context, profile string, got Summary) error {
		calls++
		if profile != "p" || got.State != "degraded" {
			t.Fatalf("unexpected callback args: %q %+v", profile, got)
		}
		return errors.New("no safe candidate source")
	}
	_, status := runRepairs(context.Background(), config.HealthOptions{ReoptimizeEnabled: true}, nil, nil, callback, "p", &state)
	if calls != 1 || status != "failed" || state.Error == "" || state.State != "degraded" {
		t.Fatalf("reoptimization failure not conservatively recorded: calls=%d status=%q state=%+v", calls, status, state)
	}
}

func TestReoptimizationBoundedAndErrorsDoNotClaimRecovery(t *testing.T) {
	state := Summary{State: "degraded"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fallbackCalls, reoptCalls := 0, 0
	fallback := func(context.Context, string, Summary) error { fallbackCalls++; cancel(); return nil }
	reopt := func(context.Context, string, Summary) error { reoptCalls++; return nil }
	fs, rs := runRepairs(ctx, config.HealthOptions{FallbackEnabled: true, ReoptimizeEnabled: true}, nil, fallback, reopt, "p", &state)
	if fallbackCalls != 1 || reoptCalls != 0 || fs != "callback_completed_recovery_unverified" || rs != "" {
		t.Fatalf("expired callback budget should stop follow-up: calls=%d/%d statuses=%q/%q", fallbackCalls, reoptCalls, fs, rs)
	}

	state = Summary{State: "degraded"}
	fail := func(context.Context, string, Summary) error { return errors.New("unsupported operation") }
	fs, _ = runRepairs(context.Background(), config.HealthOptions{FallbackEnabled: true}, nil, fail, nil, "p", &state)
	if fs != "failed" || state.Error == "" || state.State != "degraded" || state.LastSuccessAt != nil {
		t.Fatalf("failed callback claimed recovery or lost error: status=%q state=%+v", fs, state)
	}
}

func TestExclusiveRepairLeaseBlocksWorkAndMaintenance(t *testing.T) {
	var coordinator maintenance.Coordinator
	release, err := coordinator.Start("health-repair")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := coordinator.Work(); !errors.Is(err, maintenance.ErrBusy) {
		t.Fatalf("concurrent work was not blocked: %v", err)
	}
	if _, err := coordinator.Start("other-maintenance"); !errors.Is(err, maintenance.ErrBusy) {
		t.Fatalf("concurrent maintenance was not blocked: %v", err)
	}
	release()
	if _, err := coordinator.Work(); err != nil {
		t.Fatalf("work remained blocked after health: %v", err)
	}
}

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
