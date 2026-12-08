package risk

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
)

func TestRealCoreProxyOnlyAndProviderFailures(t *testing.T) {
	binary := os.Getenv("EDGEPICK_TEST_SINGBOX")
	if binary == "" {
		t.Skip("set EDGEPICK_TEST_SINGBOX to run mature-core integration")
	}
	for _, scheme := range []string{"http", "https"} {
		t.Run(scheme, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			core := Core{Binary: binary}
			if err := core.Check(ctx); err != nil {
				t.Fatal(err)
			}
			var status atomic.Int32
			status.Store(200)
			var hits atomic.Int32
			target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "application/json")
				if status.Load() == 429 {
					w.Header().Set("Retry-After", "60")
				}
				w.WriteHeader(int(status.Load()))
				_, _ = w.Write([]byte(`{"ip":"203.0.113.77","fraudScore":0,"isResidential":false}`))
			}))
			defer target.Close()
			core.target = target.URL
			core.roots = x509.NewCertPool()
			core.roots.AddCert(target.Certificate())
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			port := l.Addr().(*net.TCPAddr).Port
			_ = l.Close()
			settings := config.Edgetunnel{Host: "worker.example.com", ServerName: "example.com", UUID: "00000000-0000-4000-8000-000000000001", WSPath: "/risk"}
			dir := t.TempDir()
			path := filepath.Join(dir, "server.json")
			doc := map[string]any{"log": map[string]any{"disabled": true}, "inbounds": []any{map[string]any{"type": "vless", "listen": "127.0.0.1", "listen_port": port, "users": []any{map[string]any{"uuid": settings.UUID}}, "transport": map[string]any{"type": "ws", "path": settings.WSPath}}}, "outbounds": []any{map[string]any{"type": "direct", "tag": "fixture-direct"}}, "route": map[string]any{"final": "fixture-direct"}}
			if scheme == "https" {
				cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: target.Certificate().Raw}))
				private, err := x509.MarshalPKCS8PrivateKey(target.TLS.Certificates[0].PrivateKey)
				if err != nil {
					t.Fatal(err)
				}
				key := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}))
				doc["inbounds"].([]any)[0].(map[string]any)["tls"] = map[string]any{"enabled": true, "certificate": cert, "key": key, "alpn": []string{"http/1.1"}}
				core.nodeCertificate = cert
			}
			data, _ := json.Marshal(doc)
			if err = os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			server := exec.CommandContext(ctx, binary, "run", "-c", path)
			prepareProcess(server)
			if err = server.Start(); err != nil {
				t.Fatal(err)
			}
			stopped := false
			defer func() {
				if !stopped {
					_ = server.Process.Kill()
					_ = server.Wait()
				}
			}()
			candidate := model.Candidate{IP: netip.MustParseAddr("127.0.0.1"), Port: port, Scheme: scheme}
			deadline := time.Now().Add(3 * time.Second)
			for {
				conn, err := net.DialTimeout("tcp", candidate.Address(), 50*time.Millisecond)
				if err == nil {
					_ = conn.Close()
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("fixture core did not listen")
				}
				time.Sleep(25 * time.Millisecond)
			}
			info, err := core.Measure(ctx, candidate, settings)
			if err != nil || info.IP.String() != "203.0.113.77" || info.Score == nil || *info.Score != 0 || hits.Load() != 1 {
				t.Fatalf("real proxy flow: %+v %v hits=%d", info, err, hits.Load())
			}
			status.Store(429)
			_, err = core.Measure(ctx, candidate, settings)
			var limited *RateLimit
			if !errors.As(err, &limited) || !limited.RetryAfter.After(time.Now()) {
				t.Fatalf("429: %v", err)
			}
			status.Store(302)
			if _, err = core.Measure(ctx, candidate, settings); err == nil || err.Error() != "provider_http_302" {
				t.Fatalf("redirect followed: %v", err)
			}
			status.Store(200)
			core.roots = nil
			if _, err = core.Measure(ctx, candidate, settings); err == nil {
				t.Fatal("untrusted target TLS accepted")
			}
			core.roots = x509.NewCertPool()
			core.roots.AddCert(target.Certificate())
			if scheme == "https" {
				certificate := core.nodeCertificate
				core.nodeCertificate = ""
				if _, err = core.Measure(ctx, candidate, settings); err == nil {
					t.Fatal("untrusted node TLS accepted")
				}
				core.nodeCertificate = certificate
			}
			_ = server.Process.Kill()
			_ = server.Wait()
			stopped = true
			before := hits.Load()
			if _, err = core.Measure(ctx, candidate, settings); err == nil || hits.Load() != before {
				t.Fatal("stopped tunnel fell back to directly reachable target")
			}
		})
	}
}
