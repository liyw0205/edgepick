package risk

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
	"github.com/liyw0205/edgepick/internal/subscription"
)

type Core struct {
	Binary          string
	target          string
	roots           *x509.CertPool
	nodeCertificate string
}

func (c Core) Check(ctx context.Context) error {
	if runtime.GOOS != "linux" && runtime.GOOS != "android" {
		return errors.New("exit risk currently requires Linux or Android")
	}
	path := c.Binary
	if path == "" {
		path = os.Getenv("EDGEPICK_SINGBOX")
	}
	if path == "" {
		var err error
		path, err = exec.LookPath("sing-box")
		if err != nil {
			return errors.New("sing-box 1.14.7 required; set EDGEPICK_SINGBOX")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, path, "version").Output()
	if err != nil || !strings.HasPrefix(string(data), "sing-box version 1.14.7\n") {
		return errors.New("sing-box 1.14.7 required")
	}
	return nil
}

func (c Core) binary() string {
	if c.Binary != "" {
		return c.Binary
	}
	if value := os.Getenv("EDGEPICK_SINGBOX"); value != "" {
		return value
	}
	path, _ := exec.LookPath("sing-box")
	return path
}

func (c Core) Measure(ctx context.Context, candidate model.Candidate, settings config.Edgetunnel) (Info, error) {
	dir, err := os.MkdirTemp("", "edgepick-risk-")
	if err != nil {
		return Info{}, errors.New("core_config_failed")
	}
	defer os.RemoveAll(dir)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return Info{}, errors.New("core_listener_failed")
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	sni := settings.ServerName
	if sni == "" {
		sni = settings.Host
	}
	data, _, err := subscription.Encode([]subscription.Node{{Name: "risk-node", Address: candidate.IP.String(), Port: candidate.Port, UUID: settings.UUID, TLS: candidate.Scheme == "https", ServerName: sni, Host: settings.Host, Path: settings.WSPath}}, "singbox")
	if err != nil {
		return Info{}, errors.New("core_config_failed")
	}
	var doc map[string]any
	if json.Unmarshal(data, &doc) != nil {
		return Info{}, errors.New("core_config_failed")
	}
	outbound := doc["outbounds"].([]any)[2].(map[string]any)
	if c.nodeCertificate != "" && candidate.Scheme == "https" {
		outbound["tls"].(map[string]any)["certificate"] = c.nodeCertificate
	}
	// A single fixed outbound: no selector, URL test, or direct fallback.
	doc["outbounds"] = []any{outbound}
	doc["route"] = map[string]any{"final": "risk-node"}
	password := store.Secret()
	doc["inbounds"] = []any{map[string]any{"type": "http", "tag": "risk-in", "listen": "127.0.0.1", "listen_port": port, "users": []any{map[string]any{"username": "edgepick", "password": password}}}}
	doc["log"] = map[string]any{"disabled": true}
	data, _ = json.Marshal(doc)
	path := filepath.Join(dir, "client.json")
	if err = os.WriteFile(path, data, 0600); err != nil {
		return Info{}, errors.New("core_config_failed")
	}
	cmd := exec.CommandContext(ctx, c.binary(), "run", "-c", path)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	prepareProcess(cmd)
	if err = cmd.Start(); err != nil {
		return Info{}, errors.New("core_start_failed")
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() { _ = cmd.Process.Kill(); <-done }()
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return Info{}, ctx.Err()
		case exitErr := <-done:
			done <- exitErr
			return Info{}, errors.New("core_exited")
		case <-ticker.C:
			conn, dialErr := net.DialTimeout("tcp", address, 100*time.Millisecond)
			if dialErr == nil {
				_ = conn.Close()
				goto ready
			}
		}
	}
ready:
	// The core has loaded the credentials; do not leave them on disk.
	if os.Remove(path) != nil {
		return Info{}, errors.New("core_config_cleanup_failed")
	}
	proxy, _ := url.Parse("http://" + address)
	proxy.User = url.UserPassword("edgepick", password)
	transport := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true, DisableCompression: true, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: c.roots}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	target := providerURL
	if c.target != "" {
		target = c.target
	}
	request, err := http.NewRequestWithContext(ctx, "GET", target, nil)
	if err != nil {
		return Info{}, errors.New("provider_request_failed")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Accept-Encoding", "identity")
	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return Info{}, ctx.Err()
		}
		return Info{}, errors.New("proxy_request_failed")
	}
	defer response.Body.Close()
	if response.StatusCode == 429 {
		return Info{}, &RateLimit{RetryAfter: retryAfter(response.Header.Get("Retry-After"))}
	}
	if response.StatusCode != 200 {
		return Info{}, errors.New("provider_http_" + strconv.Itoa(response.StatusCode))
	}
	if !strings.HasPrefix(strings.ToLower(response.Header.Get("Content-Type")), "application/json") || response.Header.Get("Content-Encoding") != "" && response.Header.Get("Content-Encoding") != "identity" {
		return Info{}, errors.New("provider_invalid_response")
	}
	return parseInfo(response.Body)
}

type RateLimit struct{ RetryAfter time.Time }

func (*RateLimit) Error() string { return "provider_rate_limited" }
func retryAfter(value string) time.Time {
	if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
		return time.Now().Add(time.Duration(min(seconds, 86400)) * time.Second)
	}
	if date, err := http.ParseTime(value); err == nil && date.After(time.Now()) {
		return minTime(date, time.Now().Add(24*time.Hour))
	}
	return time.Now().Add(time.Minute)
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
