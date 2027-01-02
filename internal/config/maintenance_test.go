package config

import "testing"

func TestHealthOptionsDefaultsAndBounds(t *testing.T) {
	got := (HealthOptions{}).Effective()
	if got.IntervalMinutes != 30 || got.MaxEndpoints != 10 || got.TimeoutSeconds != 30 || got.ConsecutiveFailures != 3 || got.MinimumAvailablePercent != 50 {
		t.Fatalf("unexpected health defaults: %+v", got)
	}
	if got.FallbackEnabled || got.ReoptimizeEnabled {
		t.Fatal("fallback and reoptimization must default off")
	}
	for _, tc := range []struct {
		name   string
		mutate func(*HealthOptions)
	}{
		{"interval", func(o *HealthOptions) { o.IntervalMinutes = 10081 }},
		{"failure threshold", func(o *HealthOptions) { o.ConsecutiveFailures = 101 }},
		{"availability", func(o *HealthOptions) { o.MinimumAvailablePercent = 101 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := HealthOptions{}
			tc.mutate(&o)
			if o.Validate() == nil {
				t.Fatal("expected out-of-range value to fail")
			}
		})
	}
	valid := HealthOptions{IntervalMinutes: 5, MaxEndpoints: 1, TimeoutSeconds: 1, ConsecutiveFailures: 1, MinimumAvailablePercent: 1, FallbackEnabled: true, ReoptimizeEnabled: true}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
}
