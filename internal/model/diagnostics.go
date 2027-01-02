package model

import (
	"maps"
	"slices"
)

type FailureExample struct {
	Endpoint string `json:"endpoint"`
	Category string `json:"category"`
}

type SampleDiagnostics struct {
	Attempts int            `json:"attempts"`
	Failures map[string]int `json:"failures,omitempty"`
}

type SourceProbeCounts struct {
	Passed    int `json:"passed"`
	Failed    int `json:"failed"`
	Cancelled int `json:"cancelled"`
	SampleDiagnostics
}

type ProbeDiagnostics struct {
	SampleDiagnostics
	Examples []FailureExample             `json:"examples,omitempty"`
	Sources  map[string]SourceProbeCounts `json:"sources,omitempty"`
}

func (d *ProbeDiagnostics) Clone() *ProbeDiagnostics {
	if d == nil {
		return nil
	}
	out := *d
	out.Failures = maps.Clone(d.Failures)
	out.Examples = slices.Clone(d.Examples)
	out.Sources = maps.Clone(d.Sources)
	for id, counts := range out.Sources {
		counts.Failures = maps.Clone(counts.Failures)
		out.Sources[id] = counts
	}
	return &out
}

type StageCounts struct {
	SourcesSelected  int `json:"sourcesSelected"`
	SourcesSucceeded int `json:"sourcesSucceeded"`
	SourcesFailed    int `json:"sourcesFailed"`
	SourcesCached    int `json:"sourcesCached"`
	ParsedCandidates int `json:"parsedCandidates"`
	Candidates       int `json:"candidates"`
	ProbePassed      int `json:"probePassed"`
	ProbeFailed      int `json:"probeFailed"`
	ProbeCancelled   int `json:"probeCancelled"`
	Filtered         int `json:"filtered"`
	QualityFiltered  int `json:"qualityFiltered"`
	Retained         int `json:"retained"`
}

type PublicationDiagnostics struct {
	Candidates        int               `json:"candidates"`
	Filtered          int               `json:"filtered"`
	QualityFiltered   int               `json:"qualityFiltered"`
	DownloadMeasured  int               `json:"downloadMeasured"`
	CoveragePercent   float64           `json:"coveragePercent"`
	WSAttempted       int               `json:"wsAttempted"`
	WSHandshakes      int               `json:"wsHandshakes"`
	WSElapsedMs       float64           `json:"wsElapsedMs"`
	WSPassed          int               `json:"wsPassed"`
	WSCached          int               `json:"wsCached"`
	WSRoundReused     int               `json:"wsRoundReused,omitempty"`
	Nodes             int               `json:"nodes"`
	MinimumNodes      int               `json:"minimumNodes"`
	MaxResultAgeHours int               `json:"maxResultAgeHours"`
	Diagnostics       *ProbeDiagnostics `json:"diagnostics,omitempty"`
}

func (d *PublicationDiagnostics) Clone() *PublicationDiagnostics {
	if d == nil {
		return nil
	}
	out := *d
	out.Diagnostics = d.Diagnostics.Clone()
	return &out
}

func CloneSourceReports(reports []SourceReport) []SourceReport {
	out := slices.Clone(reports)
	for i := range out {
		r := &out[i]
		if r.FetchedAt != nil {
			value := *r.FetchedAt
			r.FetchedAt = &value
		}
		if r.ValidatedAt != nil {
			value := *r.ValidatedAt
			r.ValidatedAt = &value
		}
		if r.DeclaredAt != nil {
			value := *r.DeclaredAt
			r.DeclaredAt = &value
		}
		if r.CacheAgeSeconds != nil {
			value := *r.CacheAgeSeconds
			r.CacheAgeSeconds = &value
		}
	}
	return out
}
