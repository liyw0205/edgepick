package server

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/jobs"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/optimizer"
	"github.com/liyw0205/edgepick/internal/region"
	"github.com/liyw0205/edgepick/internal/source"
)

func filterResults(results []model.Result, q url.Values) []model.Result {
	filtered := []model.Result{}
	family, scheme, port := q.Get("family"), q.Get("scheme"), q.Get("port")
	for _, result := range results {
		if value := q.Get("region"); value != "" {
			name, ok := region.Resolve(value)
			if !ok || region.Name(result.Colo) != name {
				continue
			}
		}
		if value := q.Get("maxLatencyMs"); value != "" {
			maximum, err := strconv.ParseFloat(value, 64)
			metric := q.Get("metric")
			if metric == "" {
				metric = "tcpMeanMs"
			}
			if err != nil || math.IsNaN(maximum) || math.IsInf(maximum, 0) || maximum < 0 || !optimizer.ValidMetric(metric) || (maximum > 0 && optimizer.Metric(result, metric) > maximum) {
				continue
			}
		}
		if family == "ipv4" && !result.IP.Is4() || family == "ipv6" && !result.IP.Is6() {
			continue
		}
		if scheme != "" && scheme != result.Scheme || port != "" && port != strconv.Itoa(result.Port) {
			continue
		}
		filtered = append(filtered, result)
	}
	return filtered
}

func (s *Server) taskAPI(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	switch {
	case path == "/api/regions" && r.Method == "GET":
		respond(w, 200, map[string]any{"items": region.Names()})
		return true
	case path == "/api/overview" && r.Method == "GET":
		profile := s.App.Config().Optimization.ActiveProfile
		out := map[string]any{"profileId": profile, "resultCount": 0}
		if snapshot, err := s.App.Jobs.Results(profile, ""); err == nil {
			out["resultCount"] = len(snapshot.Results)
			out["finishedAt"] = snapshot.FinishedAt
			if len(snapshot.Results) > 0 {
				best := math.MaxFloat64
				for _, result := range snapshot.Results {
					if latency := result.LatencyMeanMs(); latency < best {
						best = latency
					}
				}
				out["bestTCPMeanMs"] = best
			}
		}
		for _, schedule := range s.App.Scheduler.List() {
			if schedule.Enabled {
				if previous, ok := out["nextAt"].(time.Time); !ok || schedule.NextAt.Before(previous) {
					out["nextAt"] = schedule.NextAt
				}
			}
		}
		respond(w, 200, out)
		return true
	case path == "/api/jobs" && r.Method == "GET":
		respond(w, 200, map[string]any{"items": s.App.Jobs.List()})
		return true
	case path == "/api/jobs" && r.Method == "POST":
		var body struct {
			ProfileID            string `json:"profileId"`
			ConfigRevision       int64  `json:"configRevision"`
			PublishSubscriptions bool   `json:"publishSubscriptions"`
			ResumeDownloadJobID  string `json:"resumeDownloadJobId,omitempty"`
			Retest               *struct {
				RunID     string   `json:"runId"`
				Endpoints []string `json:"endpoints"`
				Mode      string   `json:"retestMode,omitempty"`
			} `json:"retest,omitempty"`
		}
		if !decodeLimit(w, r, &body, 16<<20+1) {
			return true
		}
		c := s.App.Config()
		if body.ConfigRevision != c.Revision {
			fail(w, 409, "conflict", "configuration changed; reload before starting")
			return true
		}
		var j jobs.Job
		var err error
		if body.Retest != nil && body.ResumeDownloadJobID != "" {
			fail(w, 422, "job", "retest and download resume cannot be combined")
			return true
		}
		if body.ResumeDownloadJobID != "" {
			j, err = s.App.Jobs.StartDownloadResume(c, body.ProfileID, body.ResumeDownloadJobID, body.PublishSubscriptions)
		} else if body.Retest != nil {
			mode := body.Retest.Mode
			if mode == "" {
				mode = "replace"
			}
			j, err = s.App.Jobs.StartRetestMode(c, body.ProfileID, body.Retest.RunID, body.Retest.Endpoints, body.PublishSubscriptions, mode)
		} else {
			j, err = s.App.Jobs.Start(c, body.ProfileID, body.PublishSubscriptions)
		}
		if err != nil {
			status := 422
			if errors.Is(err, jobs.ErrBusy) {
				status = 409
			}
			fail(w, status, "job", err.Error())
			return true
		}
		respond(w, 202, j)
		return true
	case strings.HasPrefix(path, "/api/jobs/"):
		id := strings.TrimPrefix(path, "/api/jobs/")
		cancel := strings.HasSuffix(id, "/cancel")
		if cancel {
			id = strings.TrimSuffix(id, "/cancel")
		}
		if cancel && r.Method == "POST" {
			if err := s.App.Jobs.Cancel(id); err != nil {
				fail(w, 404, "not_found", "job not found")
			} else {
				respond(w, 200, map[string]bool{"ok": true})
			}
			return true
		}
		if !cancel && r.Method == "GET" {
			j, ok := s.App.Jobs.Get(id)
			if !ok {
				fail(w, 404, "not_found", "job not found")
			} else {
				respond(w, 200, j)
			}
			return true
		}
	case path == "/api/results" && r.Method == "GET":
		profile := r.URL.Query().Get("profile")
		if profile == "" {
			profile = s.App.Config().Optimization.ActiveProfile
		}
		snapshot, err := s.App.Jobs.Results(profile, r.URL.Query().Get("run"))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				respond(w, 200, map[string]any{"items": []any{}, "total": 0, "history": s.App.Jobs.History(profile)})
				return true
			}
			fail(w, 422, "results", err.Error())
			return true
		}
		q := r.URL.Query()
		results := filterResults(snapshot.Results, q)
		offset, _ := strconv.Atoi(q.Get("offset"))
		if offset < 0 {
			offset = 0
		}
		if offset > len(results) {
			offset = len(results)
		}
		limit, _ := strconv.Atoi(q.Get("limit"))
		if limit < 1 || limit > 200 {
			limit = 50
		}
		end := offset + limit
		if end > len(results) {
			end = len(results)
		}
		respond(w, 200, map[string]any{"items": results[offset:end], "total": len(results), "snapshot": map[string]any{"runId": snapshot.RunID, "originRunId": snapshot.OriginRunID, "resumedFromJobId": snapshot.ResumedFromJobID, "probeFinishedAt": snapshot.ProbeFinishedAt, "profileId": snapshot.ProfileID, "configRevision": snapshot.ConfigRevision, "startedAt": snapshot.StartedAt, "finishedAt": snapshot.FinishedAt, "warnings": snapshot.Warnings, "sortMetric": snapshot.SortMetric, "parameters": snapshot.Parameters, "sourceReports": snapshot.SourceReports, "counts": snapshot.Counts, "diagnostics": snapshot.Diagnostics, "download": snapshot.Download}, "history": s.App.Jobs.History(profile)})
		return true
	case path == "/api/results/export" && r.Method == "GET":
		profile := r.URL.Query().Get("profile")
		if profile == "" {
			profile = s.App.Config().Optimization.ActiveProfile
		}
		snapshot, err := s.App.Jobs.Results(profile, r.URL.Query().Get("run"))
		if err != nil {
			fail(w, 404, "results", "no saved results")
			return true
		}
		snapshot.Results = filterResults(snapshot.Results, r.URL.Query())
		switch r.URL.Query().Get("format") {
		case "json":
			w.Header().Set("Content-Disposition", `attachment; filename="results.json"`)
			respond(w, 200, snapshot)
		case "csv":
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="results.csv"`)
			writer := csv.NewWriter(w)
			_ = writer.Write([]string{"ip", "port", "scheme", "tcpMeanMs", "lossPercent", "colo", "region", "source", "traceVerified", "wsVerified", "ttfbMeanMs", "totalMeanMs", "sortMetric", "runId", "downloadState", "downloadMiBps", "downloadBytes", "downloadElapsedMs", "originRunId"})
			for _, result := range snapshot.Results {
				downState, downSpeed, downBytes, downTime := "not_tested", "", "", ""
				if d := result.Download; d != nil {
					downState = d.State
					downBytes = strconv.FormatInt(d.Bytes, 10)
					downTime = fmt.Sprintf("%.3f", d.ElapsedMs)
					if d.State == "passed" {
						downSpeed = fmt.Sprintf("%.3f", d.MiBps)
					}
				}
				_ = writer.Write([]string{result.IP.String(), strconv.Itoa(result.Port), result.Scheme, fmt.Sprintf("%.3f", result.TCPMeanMs), fmt.Sprintf("%.2f", result.LossPercent), result.Colo, result.Region, result.Source, strconv.FormatBool(result.TraceVerified), strconv.FormatBool(result.WSVerified), fmt.Sprintf("%.3f", result.TTFBMeanMs), fmt.Sprintf("%.3f", result.TotalMeanMs), snapshot.SortMetric, snapshot.RunID, downState, downSpeed, downBytes, downTime, snapshot.OriginRunID})
			}
			writer.Flush()
		case "", "txt":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="ip_test.txt"`)
			_, _ = w.Write(jobs.Export(snapshot.Results))
		default:
			fail(w, 422, "format", "unknown export format")
		}
		return true
	case path == "/api/sources" && r.Method == "GET":
		items := s.App.Config().Sources
		reports := map[string]*model.SourceReport{}
		for i := range items {
			if report, err := s.App.Jobs.Fetcher.Report(items[i]); err == nil {
				reports[items[i].ID] = report
			}
			items[i].Content = ""
		}
		respond(w, 200, map[string]any{"items": items, "reports": reports})
		return true
	case strings.HasPrefix(path, "/api/sources/") && strings.HasSuffix(path, "/refresh") && r.Method == "POST":
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/api/sources/"), "/refresh")
		id = strings.TrimSuffix(id, "/")
		c := s.App.Config()
		var found *config.Source
		for i := range c.Sources {
			if c.Sources[i].ID == id {
				found = &c.Sources[i]
				break
			}
		}
		if found == nil {
			fail(w, 404, "source", "source not found")
			return true
		}
		profile := c.Profiles["relay"]
		if found.Kind == "official" {
			profile = c.Profiles["official"]
			if found.ID == "official-v6" {
				profile.Family = "ipv6"
			} else {
				profile.Family = "ipv4"
			}
		}
		maxCacheAge := time.Duration(c.Optimization.SourceCacheMaxAgeHours) * time.Hour
		parsed, warning, loadErr := s.App.Jobs.Fetcher.LoadWithPolicy(r.Context(), *found, profile, c.Optimization.CandidateLimitPerFamily, time.Now().UnixNano(), maxCacheAge)
		result := map[string]any{"candidateCount": len(parsed.Candidates), "diagnosticCount": len(parsed.Diagnostics), "warning": warning, "generatedAt": parsed.GeneratedAt, "report": parsed.Report, "ok": loadErr == nil}
		if loadErr != nil {
			result["error"] = map[string]string{"code": "source", "message": loadErr.Error()}
			respond(w, 422, result)
			return true
		}
		respond(w, 200, result)
		return true
	case path == "/api/sources/preview" && r.Method == "POST":
		var body struct {
			Kind      string `json:"kind"`
			Content   string `json:"content"`
			ProfileID string `json:"profileId"`
		}
		if !decodeLimit(w, r, &body, 64<<20) {
			return true
		}
		if len(body.Content) > 16<<20 {
			fail(w, 413, "source_size", "source upload exceeds 16 MiB")
			return true
		}
		c := s.App.Config()
		p, ok := c.Profiles[body.ProfileID]
		if !ok {
			fail(w, 422, "profile", "unknown profile")
			return true
		}
		parsed, err := source.Parse([]byte(body.Content), config.Source{ID: "preview", Kind: body.Kind}, p, c.Optimization.CandidateLimitPerFamily, 1)
		if err != nil {
			fail(w, 422, "source", err.Error())
			return true
		}
		total := len(parsed.Candidates)
		if total > 100 {
			parsed.Candidates = parsed.Candidates[:100]
		}
		respond(w, 200, map[string]any{"total": total, "preview": parsed})
		return true
	case path == "/api/events" && r.Method == "GET":
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		flusher, ok := w.(http.Flusher)
		if !ok {
			fail(w, 500, "stream", "streaming unavailable")
			return true
		}
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		last := ""
		for {
			if !s.local(r) {
				if _, ok := s.App.Auth.Check(sessionKey(r)); !ok {
					return true
				}
			}
			data, _ := json.Marshal(map[string]any{"jobs": s.App.Jobs.List(), "activeJob": s.App.Jobs.Active()})
			if string(data) != last {
				if _, err := fmt.Fprintf(w, "id: %d\nevent: snapshot\ndata: %s\n\n", time.Now().UnixNano(), data); err != nil {
					return true
				}
				last = string(data)
			} else {
				if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
					return true
				}
			}
			flusher.Flush()
			select {
			case <-r.Context().Done():
				return true
			case <-s.App.Shutdown:
				return true
			case <-ticker.C:
			}
		}
	}
	return false
}
