package download

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/optimizer"
	"github.com/liyw0205/edgepick/internal/probe"
)

const mib int64 = 1 << 20

type Tester struct {
	DialContext func(context.Context, string, string) (net.Conn, error)
	RootCAs     *x509.CertPool
}

type budget struct {
	mu              sync.Mutex
	remaining, used int64
	pending         int64
	changed         chan struct{}
}

func (b *budget) reserve(ctx context.Context, n int64) int64 {
	for {
		b.mu.Lock()
		if b.remaining > 0 || b.pending == 0 {
			n = min(n, b.remaining)
			b.remaining -= n
			b.pending += n
			b.mu.Unlock()
			return n
		}
		changed := b.changed
		b.mu.Unlock()
		select {
		case <-ctx.Done():
			return 0
		case <-changed:
		}
	}
}
func (b *budget) finish(reserved, used int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.remaining += reserved - used
	b.used += used
	b.pending -= reserved
	close(b.changed)
	b.changed = make(chan struct{})
}

// Run measures distinct candidates across regions, keeping untested backups.
func (t Tester) Run(ctx context.Context, results []model.Result, settings config.DownloadOptions, progress func(*model.DownloadReport)) ([]model.Result, *model.DownloadReport, error) {
	return t.RunRanked(ctx, results, settings, "tcpMeanMs", progress)
}

func (t Tester) RunRanked(ctx context.Context, results []model.Result, settings config.DownloadOptions, metric string, progress func(*model.DownloadReport)) ([]model.Result, *model.DownloadReport, error) {
	if !settings.Enabled {
		return results, nil, nil
	}
	if err := settings.Validate(); err != nil {
		return nil, nil, err
	}
	o := settings.Effective()
	candidates := optimizer.DownloadCandidates(results, metric, o.MaxCandidates)
	builtin := settings.UsesBuiltin()
	start := time.Now()
	stageCtx, cancel := context.WithTimeout(ctx, time.Duration(o.TotalTimeoutSeconds)*time.Second)
	defer cancel()
	limits := &budget{remaining: int64(o.TotalMiB) * mib, changed: make(chan struct{})}
	report := &model.DownloadReport{Stage: "preflight", Builtin: builtin, Eligible: len(results), Selected: len(candidates), NotTested: len(results), Items: []model.DownloadItem{}, Preflight: model.DownloadMeasurement{State: "running"}}
	if builtin {
		report.FileSizeMB = o.BuiltinSizeMB
	}
	emit := func() {
		limits.mu.Lock()
		report.Bytes = limits.used
		limits.mu.Unlock()
		report.ElapsedMs = float64(time.Since(start)) / float64(time.Millisecond)
		if progress != nil {
			progress(report.Clone())
		}
	}
	if len(results) == 0 {
		report.Stage = "done"
		emit()
		return nil, report, nil
	}
	emit()
	report.Preflight = t.measure(stageCtx, nil, o, limits, 1024, builtin)
	if report.Preflight.State != "passed" {
		// The source's DNS route can fail while a fixed candidate address works.
		if ctx.Err() != nil {
			report.StopReason = "cancelled"
			report.Stage = "done"
			emit()
			return nil, report, ctx.Err()
		}
		if report.Preflight.Category == "rate_limited" || stageCtx.Err() != nil {
			report.StopReason = "rate_limited"
			if stageCtx.Err() != nil {
				report.StopReason = "time_budget"
			}
			report.Stage = "done"
			emit()
			return rankedResults(results, report.Items, metric), report, nil
		}
	}
	report.Stage = "candidates"
	emit()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	type measured struct {
		endpoint    string
		measurement model.DownloadMeasurement
	}
	queue := make(chan int)
	done := make(chan measured, o.Workers)
	var wg sync.WaitGroup
	for range o.Workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range queue {
				r := candidates[index]
				m := t.measure(stageCtx, &r.Candidate, o, limits, int64(o.MaxMiB)*mib, builtin)
				done <- measured{r.Key(), m}
			}
		}()
	}
	next, active, consecutiveRateLimits := 0, 0, 0
	stop := ""
	record := func(endpoint string, m model.DownloadMeasurement) {
		for i, key := range report.Active {
			if key == endpoint {
				report.Active = append(report.Active[:i], report.Active[i+1:]...)
				break
			}
		}
		if m.State == "cancelled" && ctx.Err() == nil {
			m.State = "budget_exhausted"
			m.Category = ""
			m.StopReason = stop
			if m.StopReason == "" {
				m.StopReason = "time_budget"
			}
		}
		report.Items = append(report.Items, model.DownloadItem{Endpoint: endpoint, DownloadMeasurement: m})
		switch m.State {
		case "passed":
			report.Passed++
			report.NotTested--
		case "failed":
			report.Failed++
			report.NotTested--
		case "cancelled":
			report.Cancelled++
			report.NotTested--
		}
	}
	for next < report.Selected || active > 0 {
		var enqueue chan int
		if next < report.Selected && active < o.Workers && stop == "" && stageCtx.Err() == nil {
			enqueue = queue
		}
		if enqueue == nil && active == 0 {
			break
		}
		select {
		case enqueue <- next:
			report.Active = append(report.Active, candidates[next].Key())
			next++
			active++
			emit()
		case <-ticker.C:
			emit()
		case item := <-done:
			active--
			record(item.endpoint, item.measurement)
			if item.measurement.Category == "rate_limited" {
				consecutiveRateLimits++
			} else {
				consecutiveRateLimits = 0
			}
			if consecutiveRateLimits >= 3 && stop == "" {
				stop = "rate_limited"
				cancel()
			}
			if item.measurement.StopReason == "byte_budget" && stop == "" {
				stop = "byte_budget"
				cancel()
			}
			emit()
		case <-stageCtx.Done():
			if stop == "" {
				stop = "time_budget"
				if ctx.Err() != nil {
					stop = "cancelled"
				}
			}
			// Drain active workers without selecting the already closed context again.
			for active > 0 {
				item := <-done
				active--
				record(item.endpoint, item.measurement)
			}
		}
		if stop != "" && active == 0 {
			break
		}
	}
	close(queue)
	wg.Wait()
	if stop == "" && stageCtx.Err() != nil {
		stop = "time_budget"
		if ctx.Err() != nil {
			stop = "cancelled"
		}
	}
	if stop == "" && report.Passed == 0 && report.NotTested == 0 {
		stop = "no_endpoint_passed"
	}
	if stop == "" && report.Selected < len(results) {
		stop = "candidate_limit"
	}
	report.StopReason = stop
	report.Stage = "done"
	sort.Slice(report.Items, func(i, j int) bool { return report.Items[i].Endpoint < report.Items[j].Endpoint })
	emit()
	if ctx.Err() != nil {
		return nil, report, ctx.Err()
	}
	return rankedResults(results, report.Items, metric), report, nil
}

// Only a completed failure (including below_minimum) removes an endpoint.
// Unscheduled and budget-interrupted probes remain unmeasured, not failed.
func rankedResults(results []model.Result, items []model.DownloadItem, metric string) []model.Result {
	measured := make(map[string]*model.DownloadMeasurement, len(items))
	for _, item := range items {
		if item.State == "passed" || item.State == "failed" {
			measured[item.Endpoint] = &item.DownloadMeasurement
		}
	}
	out := make([]model.Result, 0, len(results))
	for _, r := range results {
		r.Download = measured[r.Key()]
		if r.Download == nil || r.Download.State == "passed" {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return optimizer.Less(out[i], out[j], metric) })
	return out
}

func (t Tester) measure(ctx context.Context, candidate *model.Candidate, o config.DownloadOptions, limits *budget, capBytes int64, builtin bool) model.DownloadMeasurement {
	requestCtx, cancel := context.WithTimeout(ctx, time.Duration(o.TimeoutMs)*time.Millisecond)
	defer cancel()
	if builtin && candidate == nil {
		o.URL = "https://speed.cloudflare.com/__down?bytes=1024"
	}
	m := t.measureURL(requestCtx, ctx, candidate, o, limits, capBytes, !builtin)
	if builtin && candidate != nil {
		m.FileSizeMB = o.BuiltinSizeMB
		// Retry a rejected built-in file, not rate limits, TLS errors or slow endpoints.
		if o.BuiltinSizeMB != 1 && m.Category == "http_status" && (m.HTTPStatus == 403 || m.HTTPStatus == 404 || m.HTTPStatus >= 500) && requestCtx.Err() == nil {
			status := m.HTTPStatus
			o.URL = config.BuiltinDownloadURL(1)
			m = t.measureURL(requestCtx, ctx, candidate, o, limits, capBytes, false)
			m.FileSizeMB, m.FallbackHTTPStatus = 1, status
		}
	}
	return m
}

func (t Tester) measureURL(requestCtx, ctx context.Context, candidate *model.Candidate, o config.DownloadOptions, limits *budget, capBytes int64, useRange bool) (m model.DownloadMeasurement) {
	m.State = "not_tested"
	if ctx.Err() != nil {
		m.State = "cancelled"
		m.Category = "cancelled"
		return
	}
	started := time.Now()
	defer func() {
		elapsed := time.Since(started)
		m.ElapsedMs = float64(elapsed) / float64(time.Millisecond)
		if m.Bytes > 0 {
			m.MiBps = float64(m.Bytes) / float64(mib) / elapsed.Seconds()
		}
		if m.State == "passed" && candidate != nil && m.MiBps < o.MinMiBps {
			m.State = "failed"
			m.Category = "below_minimum"
		}
	}()
	u, _ := url.Parse(o.URL)
	if candidate != nil {
		u.Scheme = candidate.Scheme
	}
	dial := t.DialContext
	if dial == nil {
		dial = (&net.Dialer{Timeout: time.Duration(o.TimeoutMs) * time.Millisecond}).DialContext
	}
	transport := &http.Transport{DisableKeepAlives: true, DisableCompression: true, TLSClientConfig: &tls.Config{RootCAs: t.RootCAs, ServerName: u.Hostname(), MinVersion: tls.VersionTLS12}, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		if candidate != nil {
			address = candidate.Address()
		}
		return dial(ctx, "tcp", address)
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(requestCtx, "GET", u.String(), nil)
	if err != nil {
		m.State = "failed"
		m.Category = "request"
		return
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("User-Agent", "EdgePick/1")
	if candidate == nil && useRange {
		req.Header.Set("Range", "bytes=0-1023")
	}
	resp, err := client.Do(req)
	if err != nil {
		m.State = "failed"
		m.Category = probe.Category(err)
		if ctx.Err() != nil {
			m.State = "cancelled"
		}
		return
	}
	defer resp.Body.Close()
	m.HTTPStatus = resp.StatusCode
	if resp.StatusCode == 429 {
		m.State = "failed"
		m.Category = "rate_limited"
		return
	}
	if resp.StatusCode != 200 && !(candidate == nil && resp.StatusCode == 206) {
		m.State = "failed"
		m.Category = "http_status"
		return
	}
	if encoding := resp.Header.Get("Content-Encoding"); encoding != "" && encoding != "identity" {
		m.State = "failed"
		m.Category = "compressed_response"
		return
	}
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
		m.State, m.Category = "failed", "html_response"
		return
	}
	buffer := make([]byte, 32<<10)
	for m.Bytes < capBytes {
		reserve := limits.reserve(requestCtx, min(int64(len(buffer)), capBytes-m.Bytes))
		if reserve == 0 {
			if ctx.Err() != nil {
				m.State = "cancelled"
				m.Category = "cancelled"
				return
			}
			if requestCtx.Err() != nil {
				m.State = "failed"
				m.Category = "request_timeout"
				if m.Bytes > 0 {
					m.State = "passed"
					m.Category = ""
					m.StopReason = "time_limit"
				}
				return
			}
			m.StopReason = "byte_budget"
			if m.Bytes > 0 {
				m.State = "passed"
			}
			return
		}
		n, readErr := resp.Body.Read(buffer[:int(reserve)])
		limits.finish(reserve, int64(n))
		m.Bytes += int64(n)
		if ctx.Err() != nil {
			m.State = "cancelled"
			m.Category = "cancelled"
			return
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				m.State = "passed"
				m.StopReason = "complete"
				if m.Bytes == 0 {
					m.State = "failed"
					m.Category = "empty_response"
				}
				return
			}
			if requestCtx.Err() != nil && m.Bytes > 0 {
				m.State = "passed"
				m.StopReason = "time_limit"
				return
			}
			m.State = "failed"
			m.Category = "response_body"
			if requestCtx.Err() != nil {
				m.Category = "request_timeout"
			}
			return
		}
	}
	m.State = "passed"
	m.StopReason = "byte_limit"
	return
}
