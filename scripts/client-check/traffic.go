package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/liyw0205/edgepick/internal/store"
	"github.com/liyw0205/edgepick/internal/subscription"
	"go.yaml.in/yaml/v3"
)

type coreProcess struct {
	cmd  *exec.Cmd
	done chan error
	log  *coreLog
	once sync.Once
}
type coreLog struct {
	mu   sync.Mutex
	data []byte
}

func (b *coreLog) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(data)
	b.data = append(b.data, data...)
	if len(b.data) > 65536 {
		b.data = append([]byte{}, b.data[len(b.data)-65536:]...)
	}
	return n, nil
}
func (b *coreLog) String() string { b.mu.Lock(); defer b.mu.Unlock(); return string(b.data) }
func (p *coreProcess) stop()      { p.once.Do(func() { _ = p.cmd.Process.Kill(); <-p.done }) }

func startCore(ctx context.Context, binary, dir string, args ...string) (*coreProcess, error) {
	absolute, err := filepath.Abs(binary)
	if err != nil {
		return nil, err
	}
	log := &coreLog{}
	cmd := exec.CommandContext(ctx, absolute, args...)
	cmd.Dir = dir
	cmd.Stdout = log
	cmd.Stderr = log
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	p := &coreProcess{cmd: cmd, done: make(chan error, 1), log: log}
	go func() { p.done <- cmd.Wait() }()
	return p, nil
}

func localPort(host string) (int, error) {
	listener, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}
func waitPort(ctx context.Context, host string, port int, p *coreProcess) error {
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-p.done:
			p.done <- err
			return fmt.Errorf("core exited: %v\n%s", err, p.log.String())
		case <-deadline.C:
			return fmt.Errorf("core did not listen: %s", p.log.String())
		case <-ticker.C:
			conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 100*time.Millisecond)
			if err == nil {
				_ = conn.Close()
				return nil
			}
		}
	}
}

func fixtureCertificate(dir string) (string, string, string, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", "", err
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "edgepick.fixture"}, DNSNames: []string{"edgepick.fixture"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return "", "", "", err
	}
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	private := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	certPath, keyPath := filepath.Join(dir, "fixture.crt"), filepath.Join(dir, "fixture.key")
	if err = os.WriteFile(certPath, certificate, 0600); err != nil {
		return "", "", "", err
	}
	if err = os.WriteFile(keyPath, private, 0600); err != nil {
		return "", "", "", err
	}
	return certPath, keyPath, string(certificate), nil
}

func runTraffic(mihomo, singbox string) error {
	if singbox == "" {
		return errors.New("local traffic validation requires --singbox for the fixture server")
	}
	root, err := os.MkdirTemp("", "edgepick-client-traffic-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	certPath, keyPath, certPEM, err := fixtureCertificate(root)
	if err != nil {
		return err
	}
	marker := "edgepick-" + store.Secret()[:16]
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(204)
			return
		}
		if r.URL.Path != "/"+marker {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, marker)
	})
	target := httptest.NewServer(handler)
	defer target.Close()
	secureTarget := httptest.NewTLSServer(handler)
	defer secureTarget.Close()
	targetRoots := x509.NewCertPool()
	targetRoots.AddCert(secureTarget.Certificate())
	for _, client := range []struct{ format, binary string }{{"clash", mihomo}, {"singbox", singbox}} {
		if client.binary == "" {
			continue
		}
		for _, host := range []string{"127.0.0.1", "::1"} {
			for _, encrypted := range []bool{false, true} {
				if err = trafficCase(root, client.format, client.binary, singbox, host, encrypted, certPath, keyPath, certPEM, target.URL, secureTarget.URL, marker, targetRoots); err != nil {
					return fmt.Errorf("%s host=%s TLS=%t: %w", client.format, host, encrypted, err)
				}
				fmt.Printf("%s VLESS+WS host=%s TLS=%t: HTTP/HTTPS traffic and stopped-tunnel rejection passed\n", client.format, host, encrypted)
			}
		}
	}
	return nil
}

func trafficCase(root, format, binary, singbox, host string, encrypted bool, certPath, keyPath, certPEM, httpTarget, httpsTarget, marker string, targetRoots *x509.CertPool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	serverPort, err := localPort(host)
	if err != nil {
		return err
	}
	proxyPort, err := localPort("127.0.0.1")
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(root, "case-")
	if err != nil {
		return err
	}
	node := subscription.Node{Name: "EdgePick local fixture", Address: host, Port: serverPort, UUID: "12345678-1234-4234-8234-123456789abc", TLS: encrypted, ServerName: "edgepick.fixture", Host: "edgepick.fixture", Path: "/edgepick?value=%22hello%22"}
	serverPathValue := "/edgepick"
	if format == "singbox" {
		// This core treats the full option as a URL path, including the question mark.
		serverPathValue, err = url.PathUnescape(node.Path)
		if err != nil {
			return err
		}
	}
	inbound := map[string]any{"type": "vless", "tag": "fixture-in", "listen": host, "listen_port": serverPort, "users": []any{map[string]any{"uuid": node.UUID}}, "transport": map[string]any{"type": "ws", "path": serverPathValue, "early_data_header_name": "Sec-WebSocket-Protocol"}}
	if encrypted {
		inbound["tls"] = map[string]any{"enabled": true, "certificate_path": certPath, "key_path": keyPath, "alpn": []string{"http/1.1"}}
	}
	serverConfig := map[string]any{"log": map[string]any{"level": "warn"}, "inbounds": []any{inbound}, "outbounds": []any{map[string]any{"type": "direct", "tag": "direct"}}, "route": map[string]any{"final": "direct"}}
	data, _ := json.Marshal(serverConfig)
	serverPath := filepath.Join(dir, "server.json")
	if err = os.WriteFile(serverPath, data, 0600); err != nil {
		return err
	}
	server, err := startCore(ctx, singbox, dir, "run", "-c", serverPath)
	if err != nil {
		return err
	}
	defer server.stop()
	if err = waitPort(ctx, host, serverPort, server); err != nil {
		return err
	}
	data, _, err = subscription.Encode([]subscription.Node{node}, format)
	if err != nil {
		return err
	}
	var clientConfig map[string]any
	var args []string
	clientPath := filepath.Join(dir, "client.json")
	if format == "clash" {
		if err = yaml.Unmarshal(data, &clientConfig); err != nil {
			return err
		}
		clientConfig["mixed-port"] = proxyPort
		clientConfig["bind-address"] = "127.0.0.1"
		clientConfig["ipv6"] = true
		clientConfig["tls"] = map[string]any{"custom-certifactes": []string{certPEM}}
		for _, value := range clientConfig["proxy-groups"].([]any) {
			group := value.(map[string]any)
			if group["type"] == "url-test" {
				group["url"] = httpTarget + "/health"
			} else {
				group["proxies"] = []string{node.Name}
			}
		}
		data, err = yaml.Marshal(clientConfig)
		clientPath = filepath.Join(dir, "client.yaml")
		args = []string{"-d", dir, "-f", clientPath}
	} else {
		if err = json.Unmarshal(data, &clientConfig); err != nil {
			return err
		}
		clientConfig["inbounds"].([]any)[0].(map[string]any)["listen_port"] = proxyPort
		clientConfig["route"].(map[string]any)["auto_detect_interface"] = false
		for _, value := range clientConfig["outbounds"].([]any) {
			out := value.(map[string]any)
			switch out["type"] {
			case "selector":
				out["default"] = node.Name
			case "urltest":
				out["url"] = httpTarget + "/health"
			case "vless":
				if encrypted {
					out["tls"].(map[string]any)["certificate_path"] = certPath
				}
			}
		}
		data, err = json.Marshal(clientConfig)
		args = []string{"run", "-c", clientPath}
	}
	if err != nil {
		return err
	}
	if strings.Contains(string(data), "www.gstatic.com") {
		return errors.New("fixture still has an external health URL")
	}
	if err = os.WriteFile(clientPath, data, 0600); err != nil {
		return err
	}
	client, err := startCore(ctx, binary, dir, args...)
	if err != nil {
		return err
	}
	defer client.stop()
	if err = waitPort(ctx, "127.0.0.1", proxyPort, client); err != nil {
		return err
	}
	proxyURL, _ := url.Parse("http://127.0.0.1:" + strconv.Itoa(proxyPort))
	transport := &http.Transport{Proxy: http.ProxyURL(proxyURL), DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: targetRoots, MinVersion: tls.VersionTLS12}}
	defer transport.CloseIdleConnections()
	requester := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	request := func(target string) error {
		response, err := requester.Get(target + "/" + marker)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		body, err := io.ReadAll(io.LimitReader(response.Body, 4096))
		if err != nil {
			return err
		}
		if response.StatusCode != 200 || string(body) != marker {
			return fmt.Errorf("unexpected target response %d: %s", response.StatusCode, body)
		}
		return nil
	}
	for _, target := range []string{httpTarget, httpsTarget} {
		for attempt := 0; attempt < 10; attempt++ {
			err = request(target)
			if err == nil {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
		if err != nil {
			return fmt.Errorf("proxy request: %w\nclient: %s\nserver: %s", err, client.log.String(), server.log.String())
		}
	}
	server.stop()
	if request(httpTarget) == nil || request(httpsTarget) == nil {
		return errors.New("traffic succeeded after tunnel server stopped")
	}
	return nil
}
