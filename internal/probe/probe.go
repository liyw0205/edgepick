package probe

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
)

type Prober struct {
	DialContext func(context.Context, string, string) (net.Conn, error)
	RootCAs     *x509.CertPool
	TraceHost   string
}

func duration(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// NetworkFamilies checks for a local route without transmitting a probe packet.
func NetworkFamilies() (bool, bool) {
	check := func(network, address string) bool {
		conn, err := net.DialTimeout(network, address, 500*time.Millisecond)
		if err != nil {
			return false
		}
		_ = conn.Close()
		return true
	}
	return check("udp4", "1.1.1.1:53"), check("udp6", "[2606:4700:4700::1111]:53")
}
func (p Prober) client(c model.Candidate, options config.Optimization, sni string) (*http.Client, *http.Transport) {
	dial := p.DialContext
	if dial == nil {
		dial = (&net.Dialer{Timeout: time.Duration(options.ConnectTimeoutMs) * time.Millisecond}).DialContext
	}
	t := &http.Transport{Proxy: nil, DisableKeepAlives: true, ForceAttemptHTTP2: false, ResponseHeaderTimeout: time.Duration(options.ProbeTimeoutMs) * time.Millisecond, TLSHandshakeTimeout: time.Duration(options.ProbeTimeoutMs) * time.Millisecond, TLSClientConfig: &tls.Config{ServerName: sni, RootCAs: p.RootCAs, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, "tcp", c.Address())
		if err != nil {
			kind := "connect"
			var timeout net.Error
			if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
				kind = "connect_timeout"
			}
			return conn, &Failure{Kind: kind, Cause: err}
		}
		return conn, nil
	}}
	return &http.Client{Transport: t, Timeout: time.Duration(options.ProbeTimeoutMs) * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, t
}
func (p Prober) Sample(ctx context.Context, c model.Candidate, options config.Optimization) (model.Sample, string, netip.Addr, error) {
	host := p.TraceHost
	if host == "" {
		host = "speed.cloudflare.com"
	}
	client, transport := p.client(c, options, host)
	defer transport.CloseIdleConnections()
	var sample model.Sample
	var sampleMu sync.Mutex
	var tlsStarted, tlsSucceeded atomic.Bool
	var connectStart, tlsStart time.Time
	start := time.Now()
	trace := &httptrace.ClientTrace{ConnectStart: func(_, _ string) { sampleMu.Lock(); defer sampleMu.Unlock(); connectStart = time.Now() }, ConnectDone: func(_, _ string, err error) {
		sampleMu.Lock()
		defer sampleMu.Unlock()
		if err == nil {
			sample.TCPMs = duration(time.Since(connectStart))
		}
	}, TLSHandshakeStart: func() { sampleMu.Lock(); defer sampleMu.Unlock(); tlsStarted.Store(true); tlsStart = time.Now() }, TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
		sampleMu.Lock()
		defer sampleMu.Unlock()
		tlsSucceeded.Store(err == nil)
		sample.TLSMs = duration(time.Since(tlsStart))
	}, GotFirstResponseByte: func() { sampleMu.Lock(); defer sampleMu.Unlock(); sample.TTFBMs = duration(time.Since(start)) }}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), "GET", c.Scheme+"://"+host+"/cdn-cgi/trace", nil)
	if err != nil {
		return sample, "", netip.Addr{}, err
	}
	req.Header.Set("User-Agent", "EdgePick/1")
	resp, err := client.Do(req)
	if err != nil {
		category := Category(err)
		if tlsStarted.Load() && !tlsSucceeded.Load() {
			if category == "request_timeout" {
				category = "tls_timeout"
			} else if category != "cancelled" {
				category = "tls"
			}
		}
		sampleMu.Lock()
		defer sampleMu.Unlock()
		return sample, "", netip.Addr{}, &Failure{Kind: category, Cause: err}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	sampleMu.Lock()
	defer sampleMu.Unlock()
	sample.TotalMs = duration(time.Since(start))
	if resp.StatusCode != 200 {
		return sample, "", netip.Addr{}, &Failure{Kind: "http_status"}
	}
	if err != nil || len(body) > 4096 {
		category := Category(err)
		if category == "unknown" {
			category = "trace_response"
		}
		return sample, "", netip.Addr{}, &Failure{Kind: category, Cause: err}
	}
	fields := map[string]string{}
	for _, line := range strings.Split(string(body), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok {
			fields[key] = value
		}
	}
	exit, err := netip.ParseAddr(fields["ip"])
	if err != nil || !regexp.MustCompile(`^[A-Z0-9]{3}$`).MatchString(fields["colo"]) {
		return sample, "", netip.Addr{}, &Failure{Kind: "trace_parse"}
	}
	return sample, fields["colo"], exit.Unmap(), nil
}
func (p Prober) Probe(ctx context.Context, c model.Candidate, options config.Optimization) (model.Result, error) {
	result := model.Result{Candidate: c, Samples: []model.Sample{}, Diagnostics: &model.SampleDiagnostics{Failures: map[string]int{}}}
	for i := 0; i < options.Samples; i++ {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		sample, colo, exit, err := p.Sample(ctx, c, options)
		result.Diagnostics.Attempts++
		if ctx.Err() != nil {
			result.Diagnostics.Failures[Category(ctx.Err())]++
			return result, ctx.Err()
		}
		if err != nil {
			result.Diagnostics.Failures[Category(err)]++
			continue
		}
		result.Samples = append(result.Samples, sample)
		result.Colo = colo
		result.ObservedExitIP = exit
	}
	result.SuccessCount = len(result.Samples)
	result.LossPercent = float64(options.Samples-result.SuccessCount) * 100 / float64(options.Samples)
	if result.SuccessCount == 0 || result.LossPercent > options.MaxLossPercent {
		return result, errors.New("sample success threshold not met")
	}
	for _, sample := range result.Samples {
		result.TCPMeanMs += sample.TCPMs
		result.TLSMeanMs += sample.TLSMs
		result.TTFBMeanMs += sample.TTFBMs
		result.TotalMeanMs += sample.TotalMs
	}
	n := float64(result.SuccessCount)
	result.TCPMeanMs /= n
	result.TLSMeanMs /= n
	result.TTFBMeanMs /= n
	result.TotalMeanMs /= n
	result.TraceVerified = true
	return result, nil
}
func (p Prober) VerifyWS(ctx context.Context, c model.Candidate, options config.Optimization, edge config.Edgetunnel) error {
	if edge.Host == "" {
		return errors.New("HOST is required for WS verification")
	}
	sni := edge.ServerName
	if sni == "" {
		sni = edge.Host
	}
	client, transport := p.client(c, options, sni)
	defer transport.CloseIdleConnections()
	u, err := url.Parse(c.Scheme + "://" + edge.Host + edge.WSPath)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return err
	}
	var key [16]byte
	if _, err = rand.Read(key[:]); err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString(key[:])
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", encoded)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	sum := sha1.Sum([]byte(encoded + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	if resp.StatusCode != 101 || !strings.EqualFold(resp.Header.Get("Upgrade"), "websocket") || resp.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(sum[:]) {
		return &Failure{Kind: "ws"}
	}
	return nil
}
