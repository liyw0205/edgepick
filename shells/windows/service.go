package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type service struct {
	State           string   `json:"state"`
	Port            int      `json:"port"`
	Bind            string   `json:"bind"`
	AutoStart       bool     `json:"autostart"`
	URL             string   `json:"url"`
	Error           string   `json:"error"`
	Logs            []string `json:"logs"`
	dir, executable string
	child           *exec.Cmd
	input           io.WriteCloser
	updates         chan event
	restart         int
	deadline        time.Time
	configure       func(*exec.Cmd)
	Optimization    map[string]any `json:"optimization,omitempty"`
	optimizationID  string
	optimizationAt  time.Time
	discoveryAt     time.Time
}

type event struct {
	line   string
	exited bool
	err    error
}

func newService(dir, executable string) *service {
	s := &service{State: "stopped", Port: 19199, Bind: "127.0.0.1", Logs: []string{}, dir: dir, executable: executable, updates: make(chan event, 256)}
	data, _ := os.ReadFile(filepath.Join(dir, "port"))
	if n, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && validPort(n) {
		s.Port = n
	}
	if data, err := os.ReadFile(filepath.Join(dir, "autostart")); err == nil {
		s.AutoStart = strings.TrimSpace(string(data)) == "1"
	}
	if data, err := os.ReadFile(filepath.Join(dir, "bind")); err == nil {
		value := strings.TrimSpace(string(data))
		if value == "127.0.0.1" || value == "0.0.0.0" {
			s.Bind = value
		}
	}
	return s
}

func validPort(n int) bool { return n > 0 && n <= 65535 }

func (s *service) log(text string) {
	if len(text) > 8192 {
		text = text[:8192] + "…"
	}
	if len(s.Logs) == 200 {
		s.Logs = s.Logs[1:]
	}
	s.Logs = append(s.Logs, text)
}

func (s *service) snapshot() string {
	data, _ := json.Marshal(s)
	return "window.edgeUpdate && window.edgeUpdate(" + string(data) + ")"
}

func (s *service) start(port int, bind ...string) {
	if s.child != nil || !validPort(port) {
		return
	}
	s.State, s.Error, s.Port = "starting", "", port
	if len(bind) > 0 && (bind[0] == "127.0.0.1" || bind[0] == "0.0.0.0") {
		s.Bind = bind[0]
	}
	if err := os.WriteFile(filepath.Join(s.dir, "port"), []byte(strconv.Itoa(s.Port)), 0600); err != nil {
		s.log("保存端口失败：" + err.Error())
	}
	if err := os.WriteFile(filepath.Join(s.dir, "bind"), []byte(s.Bind), 0600); err != nil {
		s.log("保存监听范围失败：" + err.Error())
	}
	s.log(fmt.Sprintf("正在启动本地服务，端口 %d", port))
	cmd := exec.Command(s.executable, "--data-dir", s.dir, "shell", strconv.Itoa(port), s.Bind)
	cmd.Dir = s.dir
	if s.configure != nil {
		s.configure(cmd)
	}
	input, err := cmd.StdinPipe()
	if err != nil {
		s.finish(err)
		return
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		s.finish(err)
		return
	}
	cmd.Stderr = cmd.Stdout
	if err = cmd.Start(); err != nil {
		input.Close()
		output.Close()
		s.finish(err)
		return
	}
	s.child, s.input = cmd, input
	// Only the window thread mutates state. Report exit after all output,
	// including the last diagnostic from a failed bind, has arrived.
	go func() {
		scan := bufio.NewScanner(output)
		scan.Buffer(make([]byte, 4096), 1024*1024)
		for scan.Scan() {
			s.updates <- event{line: scan.Text()}
		}
		if err := scan.Err(); err != nil {
			s.updates <- event{line: "日志读取失败：" + err.Error()}
			io.Copy(io.Discard, output)
		}
		s.updates <- event{exited: true, err: cmd.Wait()}
	}()
}

func (s *service) stop(next int) {
	s.restart = next
	if s.child == nil || s.State == "stopping" {
		return
	}
	s.State, s.URL = "stopping", ""
	s.log("正在停止本地服务")
	s.deadline = time.Now().Add(12 * time.Second)
	io.WriteString(s.input, "stop\n")
	s.input.Close()
}

func (s *service) finish(err error) {
	s.child, s.input, s.URL = nil, nil, ""
	if s.State == "stopping" {
		s.State = "stopped"
		s.log("本地服务已停止")
	} else {
		s.State, s.Error = "error", "本地服务启动失败或意外退出，请查看日志"
		if err != nil {
			s.Error += "：" + err.Error()
		}
		s.log(s.Error)
	}
	if next := s.restart; next != 0 {
		s.restart = 0
		s.start(next, s.Bind)
	}
}

func (s *service) tick() bool {
	changed := false
	if s.State == "running" && s.optimizationID == "" && (s.Optimization == nil || s.Optimization["state"] != "running") && time.Now().After(s.discoveryAt) {
		s.discoveryAt = time.Now().Add(2 * time.Second)
		var response struct {
			Items []map[string]any `json:"items"`
		}
		if err := s.requestAPI(http.MethodGet, "/api/jobs", nil, &response); err == nil {
			for _, job := range response.Items {
				if job["state"] == "running" {
					if id, ok := job["id"].(string); ok && id != "" {
						s.optimizationID, s.Optimization = id, job
						s.optimizationAt = time.Time{}
						changed = true
						break
					}
				}
			}
		}
	}
	if s.optimizationID != "" && time.Now().After(s.optimizationAt) {
		s.optimizationAt = time.Now().Add(time.Second)
		changed = true
		s.Optimization = nil
		if err := s.requestAPI(http.MethodGet, "/api/jobs/"+s.optimizationID, nil, &s.Optimization); err != nil {
			s.Optimization = map[string]any{"id": s.optimizationID, "state": "error", "error": err.Error()}
			s.optimizationID = ""
		} else if state, _ := s.Optimization["state"].(string); state != "running" {
			s.optimizationID = ""
		}
	}
	if s.State == "stopping" && time.Now().After(s.deadline) {
		s.child.Process.Kill()
		s.deadline = time.Now().Add(time.Second)
	}
	n := len(s.updates)
	for range n {
		e := <-s.updates
		if e.exited {
			s.finish(e.err)
			continue
		}
		host := s.Bind
		if host == "0.0.0.0" || host == "::" || host == "" {
			host = "127.0.0.1"
		}
		url := fmt.Sprintf("http://%s:%d/", host, s.Port)
		if s.State == "starting" && e.line == "READY "+url {
			s.State, s.URL = "running", url
			s.log("本地服务已启动：" + url)
		} else {
			s.log(e.line)
		}
	}
	return changed || n > 0
}

// requestAPI uses the existing loopback control API; it never exposes the
// control key to the embedded WebView.
func (s *service) requestAPI(method, path string, body any, out any) error {
	if s.State != "running" || s.URL == "" {
		return fmt.Errorf("本地服务尚未运行")
	}
	key, err := os.ReadFile(filepath.Join(s.dir, "control.key"))
	if err != nil || strings.TrimSpace(string(key)) == "" {
		return fmt.Errorf("读取本地控制密钥失败")
	}
	var data []byte
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequest(method, strings.TrimSuffix(s.URL, "/")+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("X-EdgePick-Control", strings.TrimSpace(string(key)))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var problem struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&problem)
		if problem.Error.Message != "" {
			return fmt.Errorf("%s", problem.Error.Message)
		}
		return fmt.Errorf("本地 API 返回 HTTP %d", resp.StatusCode)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func (s *service) startOptimization() error {
	if s.optimizationID != "" {
		return fmt.Errorf("已有优选任务正在运行")
	}
	var config map[string]any
	if err := s.requestAPI(http.MethodGet, "/api/config", nil, &config); err != nil {
		return err
	}
	optimization, _ := config["optimization"].(map[string]any)
	profile, _ := optimization["activeProfile"].(string)
	revision, _ := config["revision"].(float64)
	var job map[string]any
	if err := s.requestAPI(http.MethodPost, "/api/jobs", map[string]any{"profileId": profile, "configRevision": int64(revision)}, &job); err != nil {
		return err
	}
	id, _ := job["id"].(string)
	if id == "" {
		return fmt.Errorf("本地 API 未返回任务编号")
	}
	s.optimizationID, s.Optimization = id, job
	s.optimizationAt = time.Now()
	return nil
}

func (s *service) cancelOptimization() error {
	if s.optimizationID == "" {
		return fmt.Errorf("没有正在运行的优选任务")
	}
	return s.requestAPI(http.MethodPost, "/api/jobs/"+s.optimizationID+"/cancel", map[string]any{}, nil)
}
