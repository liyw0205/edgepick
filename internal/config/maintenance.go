package config

import "errors"

type RetentionOptions struct {
	Enabled          bool `json:"enabled"`
	KeepRuns         int  `json:"keepRuns"`
	KeepPublications int  `json:"keepPublications"`
	MinAgeDays       int  `json:"minAgeDays"`
	UpdateAgeDays    int  `json:"updateAgeDays"`
	SourceAgeDays    int  `json:"sourceAgeDays"`
}

func (o RetentionOptions) Effective() RetentionOptions {
	if o.KeepRuns == 0 {
		o.KeepRuns = 10
	}
	if o.KeepPublications == 0 {
		o.KeepPublications = 10
	}
	if o.MinAgeDays == 0 {
		o.MinAgeDays = 30
	}
	if o.UpdateAgeDays == 0 {
		o.UpdateAgeDays = 7
	}
	if o.SourceAgeDays == 0 {
		o.SourceAgeDays = 30
	}
	return o
}

func (o RetentionOptions) Validate() error {
	if o.KeepRuns < 0 || o.KeepRuns > 10000 || o.KeepPublications < 0 || o.KeepPublications > 10000 || o.MinAgeDays < 0 || o.MinAgeDays > 3650 || o.UpdateAgeDays < 0 || o.UpdateAgeDays > 3650 || o.SourceAgeDays < 0 || o.SourceAgeDays > 3650 {
		return errors.New("retention counts or ages out of range")
	}
	return nil
}

type HealthOptions struct {
	Enabled                 bool `json:"enabled"`
	IntervalMinutes         int  `json:"intervalMinutes"`
	MaxEndpoints            int  `json:"maxEndpoints"`
	TimeoutSeconds          int  `json:"timeoutSeconds"`
	ConsecutiveFailures     int  `json:"consecutiveFailures"`
	MinimumAvailablePercent int  `json:"minimumAvailablePercent"`
	FallbackEnabled         bool `json:"fallbackEnabled"`
	ReoptimizeEnabled       bool `json:"reoptimizeEnabled"`
}

func (o HealthOptions) Effective() HealthOptions {
	if o.IntervalMinutes == 0 {
		o.IntervalMinutes = 30
	}
	if o.MaxEndpoints == 0 {
		o.MaxEndpoints = 10
	}
	if o.TimeoutSeconds == 0 {
		o.TimeoutSeconds = 30
	}
	if o.ConsecutiveFailures == 0 {
		o.ConsecutiveFailures = 3
	}
	if o.MinimumAvailablePercent == 0 {
		o.MinimumAvailablePercent = 50
	}
	return o
}

func (o HealthOptions) Validate() error {
	o = o.Effective()
	if o.IntervalMinutes < 5 || o.IntervalMinutes > 10080 || o.MaxEndpoints < 1 || o.MaxEndpoints > 50 || o.TimeoutSeconds < 1 || o.TimeoutSeconds > 120 || o.ConsecutiveFailures < 1 || o.ConsecutiveFailures > 100 || o.MinimumAvailablePercent < 1 || o.MinimumAvailablePercent > 100 {
		return errors.New("health interval, endpoint count or timeout out of range")
	}
	return nil
}
