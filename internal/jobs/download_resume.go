package jobs

import (
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/optimizer"
)

const downloadCheckpointAge = 24 * time.Hour

var downloadCheckpointID = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}-[a-f0-9]{12}$`)

type downloadCheckpoint struct {
	Version  int                `json:"version"`
	ProbedAt time.Time          `json:"probedAt"`
	Snapshot model.Snapshot     `json:"snapshot"`
	Progress optimizer.Progress `json:"progress"`
}

func downloadCheckpointPath(id string) string {
	if !downloadCheckpointID.MatchString(id) {
		return ""
	}
	return filepath.Join("state", "download-checkpoints", id+".json")
}

// StartDownloadResume reuses verified latency results, never source sampling or probing.
func (m *Manager) StartDownloadResume(c config.Config, profile, jobID string, publish bool) (Job, error) {
	return m.start(c, profile, publish, "", "", nil, jobID, "", "")
}

func (m *Manager) loadDownloadCheckpoint(id, profile string) (*downloadCheckpoint, error) {
	if !downloadCheckpointID.MatchString(id) {
		return nil, errors.New("invalid download checkpoint id")
	}
	var checkpoint downloadCheckpoint
	if err := m.store.ReadJSON(downloadCheckpointPath(id), &checkpoint); err != nil {
		return nil, errors.New("download checkpoint unavailable")
	}
	s := checkpoint.Snapshot
	if checkpoint.Version != 1 || s.RunID != id || s.ProfileID != profile || s.Parameters == nil || s.Counts == nil || len(s.Results) == 0 || len(s.Results) > config.MaxDownloadCandidates {
		return nil, errors.New("invalid download checkpoint")
	}
	if checkpoint.ProbedAt.IsZero() || checkpoint.ProbedAt.After(time.Now().Add(time.Minute)) || time.Since(checkpoint.ProbedAt) > downloadCheckpointAge {
		return nil, errors.New("download checkpoint expired; run a new optimization")
	}
	o, p := s.Parameters.Optimization, s.Parameters.Profile
	if !optimizer.ValidMetric(o.SortMetric) || o.TopN < 1 || o.TopN > 1000 || o.PerRegionLimit < 0 || o.PerRegionLimit > 1000 || (p.Family != "ipv4" && p.Family != "ipv6" && p.Family != "dual") {
		return nil, errors.New("invalid checkpoint parameters")
	}
	seen := map[string]bool{}
	for _, r := range s.Results {
		ports := p.HTTPSPorts
		if r.Scheme == "http" {
			ports = p.HTTPPorts
		}
		if !r.IP.IsValid() || r.IP.Zone() != "" || (r.Scheme != "http" && r.Scheme != "https") || !slices.Contains(ports, r.Port) || !r.TraceVerified || seen[r.Key()] || (p.Family == "ipv4" && !r.IP.Is4()) || (p.Family == "ipv6" && !r.IP.Is6()) {
			return nil, errors.New("invalid verified checkpoint endpoint")
		}
		seen[r.Key()] = true
	}
	return &checkpoint, nil
}

func (m *Manager) saveDownloadCheckpoint(id string, snapshot model.Snapshot, probedAt time.Time) error {
	job, ok := m.Get(id)
	if !ok {
		return errors.New("task not found")
	}
	// Keep the same regional sampling policy for retries, not just the fastest region.
	options := snapshot.Parameters.Optimization
	snapshot.Results = optimizer.DownloadCandidates(snapshot.Results, options.SortMetric, config.MaxDownloadCandidates)
	for i := range snapshot.Results {
		snapshot.Results[i].Download = nil
	}
	parameters := *snapshot.Parameters
	parameters.Optimization.Download = config.DownloadOptions{}
	snapshot.Parameters = &parameters
	checkpoint := downloadCheckpoint{Version: 1, ProbedAt: probedAt, Snapshot: snapshot, Progress: job.Progress.Clone()}
	if err := m.store.WriteJSON(downloadCheckpointPath(id), checkpoint); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.jobs {
		if m.jobs[i].ID == id {
			until := probedAt.Add(downloadCheckpointAge)
			m.jobs[i].Stage = "download"
			m.jobs[i].DownloadResumeUntil = &until
			return m.persist()
		}
	}
	return errors.New("task not found")
}
