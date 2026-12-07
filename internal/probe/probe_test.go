package probe

import (
	"context"
	"crypto/sha1"
	"crypto/x509"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
)

func TestDirectTLSAndCompleteSampleValidation(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.Host != "example.com" {
			t.Errorf("wrong Host: %s", r.Host)
		}
		if n == 3 {
			w.WriteHeader(503)
			return
		}
		_, _ = w.Write([]byte("ip=192.0.2.99\ncolo=HKG\n"))
	}))
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	prober := Prober{RootCAs: roots, TraceHost: "example.com", DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != "192.0.2.1:443" {
			t.Errorf("wrong dial target: %s", address)
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}}
	opts := config.Default().Optimization
	c := model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}
	if _, err := prober.Probe(context.Background(), c, opts); err == nil {
		t.Fatal("third sample failure accepted")
	}
	result, err := prober.Probe(context.Background(), c, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !result.TraceVerified || result.SuccessCount != 3 || result.TCPMeanMs <= 0 || result.Colo != "HKG" {
		t.Fatalf("invalid probe result: %+v", result)
	}
	prober.TraceHost = "invalid.example"
	if _, err := prober.Probe(context.Background(), c, opts); err == nil {
		t.Fatal("certificate hostname mismatch accepted")
	}
}
func TestTraceRedirectAndWebSocketValidation(t *testing.T) {
	var validWS atomic.Bool
	validWS.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cdn-cgi/trace" {
			http.Redirect(w, r, "https://example.com", 302)
			return
		}
		if !validWS.Load() {
			w.WriteHeader(200)
			return
		}
		if r.URL.RawQuery != "ed=2560" || r.Host != "worker.example.net" {
			t.Error("WS request lost path or Host")
		}
		sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		w.Header().Set("Upgrade", "websocket")
		w.Header().Set("Connection", "Upgrade")
		w.Header().Set("Sec-WebSocket-Accept", base64.StdEncoding.EncodeToString(sum[:]))
		w.WriteHeader(101)
	}))
	defer server.Close()
	p := Prober{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}}
	c := model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 80, Scheme: "http"}
	opts := config.Default().Optimization
	if _, err := p.Probe(context.Background(), c, opts); err == nil {
		t.Fatal("redirect accepted as trace")
	}
	edge := config.Edgetunnel{Host: "worker.example.net", WSPath: "/ws?ed=2560"}
	if err := p.VerifyWS(context.Background(), c, opts, edge); err != nil {
		t.Fatal(err)
	}
	validWS.Store(false)
	if err := p.VerifyWS(context.Background(), c, opts, edge); err == nil || Category(err) != "ws" {
		t.Fatal("plain 200 accepted as WebSocket")
	}
}
