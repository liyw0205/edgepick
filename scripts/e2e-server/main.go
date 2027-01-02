package main

import (
	"context"
	"crypto/sha1"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"time"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/probe"
	"github.com/liyw0205/edgepick/internal/server"
	"github.com/liyw0205/edgepick/internal/updater"
	"github.com/liyw0205/edgepick/web"
)

type fixtureTransport struct{ calls *atomic.Int32 }

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.calls.Add(1)
	var body string
	switch r.URL.String() {
	case "https://www.cloudflare.com/ips-v4":
		body = "192.0.2.1/32\n192.0.2.2/32\n"
	case "https://www.cloudflare.com/ips-v6":
		body = "2001:db8::1/128\n"
	case "https://zip.cm.edu.kg/all.json":
		body = `{"data":[{"ip":"198.51.100.1","port":[443,8443]},{"ip":"198.51.100.2","port":[443,8443]}]}`
	default:
		return nil, fmt.Errorf("unexpected fixture source: %s", r.URL)
	}
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	flags := flag.NewFlagSet("e2e-server", flag.ContinueOnError)
	dataDir := flags.String("data-dir", "", "persistent fixture data directory")
	if err := flags.Parse(os.Args[1:]); err != nil {
		return err
	}
	dir := *dataDir
	if dir == "" {
		var err error
		dir, err = os.MkdirTemp("", "edgepick-e2e-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
	}
	var sourceCalls, probeCalls, downloadCalls atomic.Int32
	endpoint := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__down" {
			downloadCalls.Add(1)
			if r.Header.Get("Range") != "" {
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			}
			if r.URL.Query().Get("mode") == "fail" {
				w.WriteHeader(503)
				return
			}
			if r.URL.Query().Get("mode") == "slow" {
				<-r.Context().Done()
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(make([]byte, 32<<10))
			return
		}
		if r.URL.Path == "/cdn-cgi/trace" {
			fmt.Fprint(w, "ip=203.0.113.1\ncolo=HKG\n")
			return
		}
		if r.Header.Get("Upgrade") == "websocket" {
			sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
			w.Header().Set("Connection", "Upgrade")
			w.Header().Set("Upgrade", "websocket")
			w.Header().Set("Sec-WebSocket-Accept", base64.StdEncoding.EncodeToString(sum[:]))
			w.WriteHeader(101)
			return
		}
		http.NotFound(w, r)
	}))
	defer endpoint.Close()
	a, err := app.Open(dir, "v0.1.0")
	if err != nil {
		return err
	}
	defer a.Close()
	// Keep real-flow optimization tests deterministic and offline by routing
	// download probes through the local TLS fixture below.
	c := a.Config()
	c.Optimization.Download.URL = "https://example.com/__down?mode=ok"
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	var configPatch map[string]any
	if err = json.Unmarshal(data, &configPatch); err != nil {
		return err
	}
	if _, _, err = a.PatchConfig(configPatch); err != nil {
		return err
	}
	a.Jobs.Fetcher.Client = &http.Client{Transport: fixtureTransport{calls: &sourceCalls}, Timeout: time.Second}
	a.Jobs.Families = func() (bool, bool) { return true, true }
	pool := x509.NewCertPool()
	pool.AddCert(endpoint.Certificate())
	p := probe.Prober{RootCAs: pool, TraceHost: "example.com", DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", endpoint.Listener.Addr().String())
	}}
	a.Jobs.Probe = func(ctx context.Context, candidate model.Candidate, options config.Optimization) (model.Result, error) {
		probeCalls.Add(1)
		return p.Probe(ctx, candidate, options)
	}
	a.Jobs.Downloader.RootCAs = pool
	a.Jobs.Downloader.DialContext = p.DialContext
	a.Subscriptions.Verify = p.VerifyWS
	releases := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		release := updater.Release{Tag: "v0.2.0", Notes: "Fixture release"}
		if strings.HasSuffix(r.URL.Path, "/releases") {
			_ = json.NewEncoder(w).Encode([]updater.Release{release})
		} else {
			_ = json.NewEncoder(w).Encode(release)
		}
	}))
	defer releases.Close()
	a.Updater.Source = updater.Source{APIBase: releases.URL, AllowURL: func(raw string) bool { return strings.HasPrefix(raw, releases.URL+"/") }}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	appHandler := server.New(a, web.Assets())
	h := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__fixture/counters" {
			_ = json.NewEncoder(w).Encode(map[string]int32{"sources": sourceCalls.Load(), "probes": probeCalls.Load(), "downloads": downloadCalls.Load()})
			return
		}
		appHandler.ServeHTTP(w, r)
	}), ReadHeaderTimeout: 5 * time.Second}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"url": "http://" + listener.Addr().String()})
	done := make(chan error, 1)
	go func() { done <- h.Serve(listener) }()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	defer signal.Stop(sig)
	select {
	case <-sig:
	case <-a.Shutdown:
	case err = <-done:
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return h.Shutdown(ctx)
}
