package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
)

func main() {
	archive := flag.String("archive", "", "release zip")
	flag.Parse()
	if err := run(*archive); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(archive string) (result error) {
	tmp, err := os.MkdirTemp("", "edgepick-native-smoke-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, entry := range z.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		if strings.Contains(entry.Name, "..") || strings.HasPrefix(entry.Name, "/") {
			return errors.New("unsafe smoke archive")
		}
		dest := filepath.Join(tmp, filepath.FromSlash(entry.Name))
		if err = os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return err
		}
		r, e := entry.Open()
		if e != nil {
			return e
		}
		data, e := io.ReadAll(r)
		r.Close()
		if e != nil {
			return e
		}
		if e = os.WriteFile(dest, data, 0700); e != nil {
			return e
		}
	}
	exe := filepath.Join(tmp, "bin", "edgepick")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	dataDir := filepath.Join(tmp, "workspace", ".cfip")
	defer func() {
		if result != nil {
			log, _ := os.ReadFile(filepath.Join(dataDir, "logs", "server.log"))
			for _, line := range strings.Split(string(log), "\n") {
				if !strings.Contains(line, "Bootstrap Code") {
					fmt.Fprintln(os.Stderr, line)
				}
			}
			if b, e := os.ReadFile(filepath.Join(dataDir, "instance.json")); e == nil {
				var inst struct {
					PID int `json:"pid"`
				}
				_ = json.Unmarshal(b, &inst)
				fmt.Fprintln(os.Stderr, "Instance record still exists; PID:", inst.PID)
			}
		}
	}()
	command := func(args ...string) ([]byte, error) {
		cmd := exec.Command(exe, append([]string{"--data-dir", dataDir}, args...)...)
		cmd.Dir = tmp
		output, e := cmd.CombinedOutput()
		if e != nil {
			return output, fmt.Errorf("%v: %w: %s", args, e, output)
		}
		return output, nil
	}
	if _, err = command("version", "--json"); err != nil {
		return err
	}
	// Test isolation uses a reserved port; product defaults remain fixed at 19199.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	c := config.Default()
	if c.Server.Port != 19199 {
		return errors.New("default port changed")
	}
	c.Server.Bind = "127.0.0.1"
	c.Server.Port = port
	initialConfig, _ := json.Marshal(c)
	if err = os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dataDir, "config.json"), initialConfig, 0600); err != nil {
		return err
	}
	if _, err = command("start"); err != nil {
		return err
	}
	defer command("stop")
	base := "http://127.0.0.1:" + fmt.Sprint(port)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Timeout: 10 * time.Second, Jar: jar}
	request := func(method, path string, body any, csrf string) ([]byte, int, error) {
		var reader io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			reader = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, base+path, reader)
		req.Header.Set("Content-Type", "application/json")
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		resp, e := client.Do(req)
		if e != nil {
			return nil, 0, e
		}
		defer resp.Body.Close()
		b, e := io.ReadAll(resp.Body)
		return b, resp.StatusCode, e
	}
	if _, status, e := request("GET", "/readyz", nil, ""); e != nil || status != 200 {
		return fmt.Errorf("not ready: %v %d", e, status)
	}
	key, _ := os.ReadFile(filepath.Join(dataDir, "control.key"))
	req, _ := http.NewRequest("GET", base+"/api/control/bootstrap", nil)
	req.Header.Set("X-EdgePick-Control", string(key))
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	var bootstrap struct {
		Code string `json:"bootstrapCode"`
	}
	err = json.NewDecoder(resp.Body).Decode(&bootstrap)
	resp.Body.Close()
	if err != nil || bootstrap.Code == "" {
		return errors.New("bootstrap unavailable")
	}
	body, status, err := request("POST", "/api/auth/setup", map[string]string{"bootstrapCode": bootstrap.Code, "token": "native-smoke-fixture-token", "tokenConfirm": "native-smoke-fixture-token"}, "")
	if err != nil || status != 200 {
		return fmt.Errorf("setup: %d %s %v", status, body, err)
	}
	var session struct {
		CSRF string `json:"csrf"`
	}
	_ = json.Unmarshal(body, &session)
	body, status, err = request("GET", "/api/config", nil, "")
	if err != nil || status != 200 {
		return errors.New("cannot read config")
	}
	var cfg map[string]any
	_ = json.Unmarshal(body, &cfg)
	patch := map[string]any{"revision": cfg["revision"], "edgetunnel": map[string]string{"host": "worker.example.net", "uuid": "12345678-1234-4234-8234-123456789abc"}, "optimization": map[string]bool{"verifyWsBeforePublish": false}}
	if body, status, err = request("PATCH", "/api/config", patch, session.CSRF); err != nil || status != 200 {
		return fmt.Errorf("patch: %d %s %v", status, body, err)
	}
	if _, err = command("stop"); err != nil {
		return err
	}
	// A saved snapshot fixture exercises actual structured exports without public scanning.
	results := filepath.Join(dataDir, "results", "official", "fixture")
	_ = os.MkdirAll(results, 0700)
	_ = os.MkdirAll(filepath.Join(dataDir, "state"), 0700)
	snapshot := map[string]any{"runId": "fixture", "profileId": "official", "results": []any{map[string]any{"ip": "192.0.2.1", "port": 443, "scheme": "https", "traceVerified": true, "tcpMeanMs": 10, "colo": "HKG"}}}
	b, _ := json.Marshal(snapshot)
	if err = os.WriteFile(filepath.Join(results, "snapshot.json"), b, 0600); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dataDir, "state", "official-current.json"), []byte(`{"runId":"fixture"}`), 0600); err != nil {
		return err
	}
	if _, err = command("start"); err != nil {
		return err
	}
	if _, err = command("subscriptions", "generate", "official"); err != nil {
		return err
	}
	body, err = command("subscriptions", "urls", "official", "--base-url", base)
	if err != nil {
		return err
	}
	var linkBody struct {
		Links map[string]string `json:"links"`
	}
	if err = json.Unmarshal(body, &linkBody); err != nil {
		return err
	}
	links := linkBody.Links
	for _, format := range []string{"sub", "v2ray", "clash", "singbox", "vless"} {
		r, e := client.Get(links[format])
		if e != nil {
			return e
		}
		data, e := io.ReadAll(r.Body)
		r.Body.Close()
		if e != nil || r.StatusCode != 200 || len(data) == 0 {
			return fmt.Errorf("%s subscription failed", format)
		}
		if format == "v2ray" {
			decoded, e := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
			if e != nil || !bytes.Contains(decoded, []byte("192.0.2.1:443")) {
				return errors.New("subscription payload invalid")
			}
		}
	}
	if _, err = command("restart"); err != nil {
		return err
	}
	if _, err = command("status"); err != nil {
		return err
	}
	if _, err = command("stop"); err != nil {
		return err
	}
	fmt.Println("Native smoke passed:", runtime.GOOS, runtime.GOARCH, "setup/config/subscriptions/restart/stop")
	return nil
}
