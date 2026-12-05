package service

import (
	"errors"
	"testing"
)

func TestStopManagedServiceWithoutReadyAPI(t *testing.T) {
	for _, scenario := range []string{"managed", "unmanaged", "systemd-error"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			called := false
			failure := errors.New("fixture systemd stop failure")
			err := stop(dir, func(got string) (bool, error) {
				called = true
				if got != dir {
					t.Fatalf("wrong stop target: %s", got)
				}
				if scenario == "systemd-error" {
					return true, failure
				}
				return scenario == "managed", nil
			})
			if !called || (err == nil) != (scenario == "managed") {
				t.Fatalf("stop requires an API that may never become ready: called=%t err=%v", called, err)
			}
			if scenario == "systemd-error" && !errors.Is(err, failure) {
				t.Fatalf("systemd stop failure hidden: %v", err)
			}
		})
	}
}
