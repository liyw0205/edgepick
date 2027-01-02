package model

import (
	"net"
	"net/netip"
	"strconv"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
)

type Candidate struct {
	IP        netip.Addr `json:"ip"`
	Port      int        `json:"port"`
	Scheme    string     `json:"scheme"`
	SourceIDs []string   `json:"sourceIds"`
	Remark    string     `json:"remark,omitempty"`
	Country   string     `json:"sourceCountry,omitempty"`
}

func (c Candidate) Address() string { return net.JoinHostPort(c.IP.String(), strconv.Itoa(c.Port)) }
func (c Candidate) Key() string     { return c.Scheme + "://" + c.Address() }

type Sample struct {
	TCPMs   float64 `json:"tcpMs"`
	TLSMs   float64 `json:"tlsMs"`
	TTFBMs  float64 `json:"ttfbMs"`
	TotalMs float64 `json:"totalMs"`
	ProxyMs float64 `json:"proxyMs,omitempty"`
}
type Result struct {
	Candidate
	MeasuredAt       time.Time            `json:"measuredAt,omitempty"`
	Diagnostics      *SampleDiagnostics   `json:"diagnostics,omitempty"`
	Download         *DownloadMeasurement `json:"download,omitempty"`
	Samples          []Sample             `json:"samples"`
	SuccessCount     int                  `json:"successCount"`
	LossPercent      float64              `json:"lossPercent"`
	TCPMeanMs        float64              `json:"tcpMeanMs"`
	TLSMeanMs        float64              `json:"tlsMeanMs"`
	TTFBMeanMs       float64              `json:"ttfbMeanMs"`
	TotalMeanMs      float64              `json:"totalMeanMs"`
	ProxyMeanMs      float64              `json:"proxyMeanMs,omitempty"`
	TraceVerified    bool                 `json:"traceVerified"`
	WSVerified       bool                 `json:"wsVerified"`
	ProtocolVerified bool                 `json:"protocolVerified"`
	Colo             string               `json:"colo"`
	Region           string               `json:"region"`
	Source           string               `json:"source"`
	ObservedExitIP   netip.Addr           `json:"observedExitIp"`
}

type SourceReport struct {
	Family            string     `json:"family"`
	SourceID          string     `json:"sourceId"`
	SourceName        string     `json:"sourceName"`
	Status            string     `json:"status"`
	CheckedAt         time.Time  `json:"checkedAt"`
	FetchedAt         *time.Time `json:"fetchedAt,omitempty"`
	ValidatedAt       *time.Time `json:"validatedAt,omitempty"`
	DeclaredAt        *time.Time `json:"declaredAt,omitempty"`
	CacheUsed         bool       `json:"cacheUsed"`
	CacheAgeSeconds   *int64     `json:"cacheAgeSeconds,omitempty"`
	CandidateCount    int        `json:"candidateCount"`
	InvalidEntryCount int        `json:"invalidEntryCount"`
	FailureCategory   string     `json:"failureCategory,omitempty"`
	Message           string     `json:"message,omitempty"`
}

func (r Result) LatencyMeanMs() float64 {
	return r.TCPMeanMs
}

type Snapshot struct {
	RunID            string            `json:"runId"`
	OriginRunID      string            `json:"originRunId,omitempty"`
	ResumedFromJobID string            `json:"resumedFromJobId,omitempty"`
	ProbeFinishedAt  time.Time         `json:"probeFinishedAt,omitempty"`
	ProfileID        string            `json:"profileId"`
	ConfigRevision   int64             `json:"configRevision"`
	StartedAt        time.Time         `json:"startedAt"`
	FinishedAt       time.Time         `json:"finishedAt"`
	Seed             int64             `json:"seed"`
	Total            int               `json:"total"`
	Results          []Result          `json:"results"`
	Warnings         []string          `json:"warnings"`
	SortMetric       string            `json:"sortMetric,omitempty"`
	Parameters       *RunParameters    `json:"parameters,omitempty"`
	SourceReports    []SourceReport    `json:"sourceReports,omitempty"`
	Counts           *StageCounts      `json:"counts,omitempty"`
	Diagnostics      *ProbeDiagnostics `json:"diagnostics,omitempty"`
	Download         *DownloadReport   `json:"download,omitempty"`
}

// Only test parameters belong in snapshots; credentials and source URLs do not.
type RunParameters struct {
	Optimization config.Optimization `json:"optimization"`
	Profile      config.Profile      `json:"profile"`
}
