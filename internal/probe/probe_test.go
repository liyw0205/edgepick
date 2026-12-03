package probe

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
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
	if err := p.VerifyWS(context.Background(), c, opts, edge); err == nil {
		t.Fatal("plain 200 accepted as WebSocket")
	}
}

func TestProxyLatencyUsesVLESSAndGstatic204(t *testing.T) {
	cert, err := testLatencyCertificate()
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert.Leaf)
	const uuid = "12345678-1234-4234-8234-123456789abc"
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cdn-cgi/trace" {
			if r.Host != "speed.cloudflare.com" {
				t.Errorf("unexpected trace host: %q", r.Host)
			}
			_, _ = io.WriteString(w, "ip=192.0.2.9\ncolo=HKG\n")
			return
		}
		if r.Host != "worker.example.net" || r.URL.Path != "/ws" || r.URL.RawQuery != "ed=2560" {
			t.Errorf("unexpected WebSocket endpoint: host=%q path=%q query=%q", r.Host, r.URL.Path, r.URL.RawQuery)
		}
		upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer ws.Close()
		stream := newWSStream(ws)
		defer stream.Close()
		request := make([]byte, 23+len(latencyHost))
		if _, err = io.ReadFull(stream, request); err != nil {
			t.Errorf("read VLESS request: %v", err)
			return
		}
		id, _ := hex.DecodeString(strings.ReplaceAll(uuid, "-", ""))
		if request[0] != 0 || string(request[1:17]) != string(id) || request[17] != 0 || request[18] != 1 || request[19] != 1 || request[20] != 187 || request[21] != 2 || int(request[22]) != len(latencyHost) || string(request[23:]) != latencyHost {
			t.Errorf("invalid VLESS request: %v", request)
			return
		}
		if _, err = stream.Write([]byte{0, 0}); err != nil {
			t.Errorf("write VLESS response: %v", err)
			return
		}
		target := tls.Server(stream, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
		if err = target.Handshake(); err != nil {
			t.Errorf("target TLS handshake: %v", err)
			return
		}
		defer target.Close()
		req, err := http.ReadRequest(bufio.NewReader(target))
		if err != nil {
			t.Errorf("read target request: %v", err)
			return
		}
		if req.Method != http.MethodGet || req.URL.Path != "/generate_204" || req.Host != latencyHost {
			t.Errorf("unexpected target request: %s %s host=%q", req.Method, req.URL, req.Host)
		}
		_, _ = io.WriteString(target, "HTTP/1.1 204 No Content\r\nContent-Length: 0\r\n\r\n")
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	defer server.Close()
	options := config.Default().Optimization
	options.ProbeTimeoutMs = 2000
	p := Prober{RootCAs: roots, Edgetunnel: config.Edgetunnel{Host: "worker.example.net", UUID: uuid, WSPath: "/ws?ed=2560"}, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != "192.0.2.1:443" {
			t.Errorf("unexpected candidate dial target: %s", address)
		}
		return (&net.Dialer{}).DialContext(ctx, network, strings.TrimPrefix(server.URL, "https://"))
	}}
	candidate := model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}
	options.Samples = 1
	result, err := p.Probe(context.Background(), candidate, options)
	if err != nil || result.ProxyMeanMs <= 0 || !result.TraceVerified || result.Colo != "HKG" {
		t.Fatalf("combined probe: result=%+v err=%v", result, err)
	}
}

func testLatencyCertificate() (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{latencyHost, "worker.example.net", "speed.cloudflare.com"}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return tls.Certificate{}, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: cert}, nil
}
