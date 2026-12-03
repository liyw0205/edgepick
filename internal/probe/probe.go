package probe

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
)

const latencyURL = "https://www.gstatic.com/generate_204"
const latencyHost = "www.gstatic.com"

type Prober struct {
	DialContext func(context.Context, string, string) (net.Conn, error)
	RootCAs     *x509.CertPool
	TraceHost   string
	Edgetunnel  config.Edgetunnel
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
		return dial(ctx, "tcp", c.Address())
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
	var connectStart, tlsStart time.Time
	start := time.Now()
	trace := &httptrace.ClientTrace{ConnectStart: func(_, _ string) { connectStart = time.Now() }, ConnectDone: func(_, _ string, err error) {
		if err == nil {
			sample.TCPMs = duration(time.Since(connectStart))
		}
	}, TLSHandshakeStart: func() { tlsStart = time.Now() }, TLSHandshakeDone: func(tls.ConnectionState, error) { sample.TLSMs = duration(time.Since(tlsStart)) }, GotFirstResponseByte: func() { sample.TTFBMs = duration(time.Since(start)) }}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), "GET", c.Scheme+"://"+host+"/cdn-cgi/trace", nil)
	if err != nil {
		return sample, "", netip.Addr{}, err
	}
	req.Header.Set("User-Agent", "EdgePick/1")
	resp, err := client.Do(req)
	if err != nil {
		return sample, "", netip.Addr{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	sample.TotalMs = duration(time.Since(start))
	if err != nil || len(body) > 4096 || resp.StatusCode != 200 {
		return sample, "", netip.Addr{}, errors.New("trace HTTP response invalid")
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
		return sample, "", netip.Addr{}, errors.New("trace missing valid ip or colo")
	}
	return sample, fields["colo"], exit.Unmap(), nil
}
func (p Prober) Probe(ctx context.Context, c model.Candidate, options config.Optimization) (model.Result, error) {
	result := model.Result{Candidate: c, Samples: []model.Sample{}}
	for i := 0; i < options.Samples; i++ {
		sample, colo, exit, err := p.Sample(ctx, c, options)
		if err == nil && (p.Edgetunnel.Host != "" || p.Edgetunnel.UUID != "") {
			sample.ProxyMs, err = p.proxyLatency(ctx, c, options)
		}
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if err != nil {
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
		result.ProxyMeanMs += sample.ProxyMs
	}
	n := float64(result.SuccessCount)
	result.TCPMeanMs /= n
	result.TLSMeanMs /= n
	result.TTFBMeanMs /= n
	result.TotalMeanMs /= n
	result.ProxyMeanMs /= n
	result.TraceVerified = true
	return result, nil
}

func (p Prober) proxyLatency(parent context.Context, c model.Candidate, options config.Optimization) (float64, error) {
	if p.Edgetunnel.Host == "" || p.Edgetunnel.UUID == "" {
		return 0, errors.New("HOST and UUID are required for proxy latency testing")
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(options.ProbeTimeoutMs)*time.Millisecond)
	defer cancel()
	start := time.Now()
	dial := p.DialContext
	if dial == nil {
		dial = (&net.Dialer{Timeout: time.Duration(options.ConnectTimeoutMs) * time.Millisecond}).DialContext
	}
	scheme := "ws"
	if c.Scheme == "https" {
		scheme = "wss"
	}
	endpoint, err := url.Parse(scheme + "://" + p.Edgetunnel.Host + p.Edgetunnel.WSPath)
	if err != nil {
		return 0, err
	}
	sni := p.Edgetunnel.ServerName
	if sni == "" {
		sni = p.Edgetunnel.Host
	}
	dialer := websocket.Dialer{
		Proxy:            nil,
		HandshakeTimeout: time.Duration(options.ProbeTimeoutMs) * time.Millisecond,
		TLSClientConfig:  &tls.Config{ServerName: sni, RootCAs: p.RootCAs, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}},
		NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dial(ctx, "tcp", c.Address())
		},
	}
	ws, _, err := dialer.DialContext(ctx, endpoint.String(), nil)
	if err != nil {
		return 0, fmt.Errorf("WebSocket connect: %w", err)
	}
	defer ws.Close()
	stopClose := context.AfterFunc(ctx, func() { _ = ws.Close() })
	defer stopClose()
	stream := newWSStream(ws)
	defer stream.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = stream.SetDeadline(deadline)
	}
	request, err := vlessRequest(p.Edgetunnel.UUID, latencyHost, 443)
	if err != nil {
		return 0, err
	}
	if _, err = stream.Write(request); err != nil {
		return 0, fmt.Errorf("VLESS request: %w", err)
	}
	var response [2]byte
	if _, err = io.ReadFull(stream, response[:]); err != nil {
		return 0, fmt.Errorf("VLESS response: %w", err)
	}
	if response[0] != 0 {
		return 0, errors.New("unsupported VLESS response version")
	}
	if _, err = io.CopyN(io.Discard, stream, int64(response[1])); err != nil {
		return 0, fmt.Errorf("VLESS response addons: %w", err)
	}
	target := tls.Client(stream, &tls.Config{ServerName: latencyHost, RootCAs: p.RootCAs, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}})
	if err = target.HandshakeContext(ctx); err != nil {
		return 0, fmt.Errorf("latency target TLS: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latencyURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "EdgePick/1")
	req.Close = true
	if err = req.Write(target); err != nil {
		return 0, fmt.Errorf("latency target request: %w", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(io.LimitReader(target, 64<<10)), req)
	if err != nil {
		return 0, fmt.Errorf("latency target response: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return 0, fmt.Errorf("latency target returned HTTP %d", resp.StatusCode)
	}
	return duration(time.Since(start)), nil
}

type wsStream struct {
	conn   *websocket.Conn
	reader io.Reader
}

func newWSStream(conn *websocket.Conn) *wsStream { return &wsStream{conn: conn} }

func (s *wsStream) Read(p []byte) (int, error) {
	for {
		if s.reader == nil {
			kind, reader, err := s.conn.NextReader()
			if err != nil {
				return 0, err
			}
			if kind != websocket.BinaryMessage {
				return 0, errors.New("non-binary WebSocket message in VLESS stream")
			}
			s.reader = reader
		}
		n, err := s.reader.Read(p)
		if err == io.EOF {
			s.reader = nil
			if n > 0 {
				return n, nil
			}
			continue
		}
		return n, err
	}
}

func (s *wsStream) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	w, err := s.conn.NextWriter(websocket.BinaryMessage)
	if err != nil {
		return 0, err
	}
	n, writeErr := w.Write(p)
	closeErr := w.Close()
	if writeErr != nil {
		return n, writeErr
	}
	if n != len(p) {
		return n, io.ErrShortWrite
	}
	return n, closeErr
}

func (s *wsStream) Close() error         { return s.conn.Close() }
func (s *wsStream) LocalAddr() net.Addr  { return s.conn.UnderlyingConn().LocalAddr() }
func (s *wsStream) RemoteAddr() net.Addr { return s.conn.UnderlyingConn().RemoteAddr() }
func (s *wsStream) SetDeadline(t time.Time) error {
	if err := s.conn.SetReadDeadline(t); err != nil {
		return err
	}
	return s.conn.SetWriteDeadline(t)
}
func (s *wsStream) SetReadDeadline(t time.Time) error  { return s.conn.SetReadDeadline(t) }
func (s *wsStream) SetWriteDeadline(t time.Time) error { return s.conn.SetWriteDeadline(t) }

func vlessRequest(uuid, host string, port uint16) ([]byte, error) {
	compact := strings.ReplaceAll(uuid, "-", "")
	id, err := hex.DecodeString(compact)
	if err != nil || len(id) != 16 {
		return nil, errors.New("invalid VLESS UUID")
	}
	if len(host) == 0 || len(host) > 255 {
		return nil, errors.New("invalid VLESS destination host")
	}
	request := make([]byte, 0, 26+len(host))
	request = append(request, 0)
	request = append(request, id...)
	request = append(request, 0, 1, byte(port>>8), byte(port), 2, byte(len(host)))
	request = append(request, host...)
	return request, nil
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
		return fmt.Errorf("WS upgrade rejected (HTTP %d)", resp.StatusCode)
	}
	return nil
}
