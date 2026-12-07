package autostart

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const unitName = "edgepick.service"
const marker = "# EdgePick managed service\n# Identity: "

type State struct {
	Supported bool   `json:"supported"`
	Installed bool   `json:"installed"`
	Enabled   bool   `json:"enabled"`
	Active    bool   `json:"active"`
	Scope     string `json:"scope"`
	Reason    string `json:"reason,omitempty"`
}

type identity struct {
	Executable string `json:"executable"`
	DataDir    string `json:"dataDir"`
}

type Manager struct {
	path, scope, configHome string
	run                     func(string, ...string) ([]byte, error)
}

func New() *Manager {
	m := &Manager{run: runCommand}
	if runtime.GOOS != "linux" {
		return m
	}
	if os.Geteuid() == 0 {
		m.path, m.scope = "/etc/systemd/system/"+unitName, "system"
	} else if base, err := os.UserConfigDir(); err == nil {
		m.path, m.scope, m.configHome = filepath.Join(base, "systemd", "user", unitName), "user", base
	}
	return m
}

func runCommand(command string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, command, args...).CombinedOutput()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return output, err
}

func (m *Manager) control(args ...string) ([]byte, error) {
	if m.scope == "user" {
		args = append([]string{"--user"}, args...)
	}
	return m.run("systemctl", args...)
}

func (m *Manager) available() error {
	if m.scope == "" {
		return errors.New("此环境不支持 Linux systemd")
	}
	if _, err := m.control("show-environment"); err != nil {
		return errors.New("无法连接 systemd；普通用户需要可用的 systemd 用户会话")
	}
	return nil
}

func (m *Manager) owner() (identity, error) {
	if m.path == "" {
		return identity{}, os.ErrNotExist
	}
	info, err := os.Lstat(m.path)
	if err != nil {
		return identity{}, err
	}
	if !info.Mode().IsRegular() {
		return identity{}, errors.New("拒绝修改符号链接或特殊服务文件")
	}
	data, err := os.ReadFile(m.path)
	if err != nil {
		return identity{}, err
	}
	if !strings.HasPrefix(string(data), marker) {
		return identity{}, errors.New("已存在非 EdgePick 管理的 edgepick.service，请先手动确认迁移")
	}
	line, _, _ := strings.Cut(string(data[len(marker):]), "\n")
	var owner identity
	if json.Unmarshal([]byte(line), &owner) != nil || !filepath.IsAbs(owner.Executable) || !filepath.IsAbs(owner.DataDir) {
		return identity{}, errors.New("无效的 EdgePick 服务标识")
	}
	return owner, nil
}

func (m *Manager) Matches(dataDir, executable string) bool {
	owner, err := m.owner()
	return err == nil && owner.DataDir == filepath.Clean(dataDir) && (executable == "" || owner.Executable == filepath.Clean(executable))
}

func (m *Manager) Status(dataDir, executable string) State {
	state := State{Scope: m.scope}
	if err := m.available(); err != nil {
		state.Reason = err.Error()
		return state
	}
	state.Supported = true
	owner, err := m.owner()
	if errors.Is(err, os.ErrNotExist) {
		return state
	}
	if err != nil {
		state.Supported = false
		state.Reason = err.Error()
		return state
	}
	if owner.DataDir != filepath.Clean(dataDir) || owner.Executable != filepath.Clean(executable) {
		state.Supported = false
		state.Reason = "现有服务使用另一个程序或数据目录，拒绝覆盖"
		return state
	}
	state.Installed = true
	output, err := m.control("is-enabled", unitName)
	state.Enabled = err == nil && strings.TrimSpace(string(output)) == "enabled"
	state.Active = m.Active(dataDir)
	return state
}

func (m *Manager) Install(dataDir, executable string) error {
	if err := m.available(); err != nil {
		return err
	}
	if !filepath.IsAbs(dataDir) || !filepath.IsAbs(executable) || strings.ContainsAny(dataDir+executable, "\r\n\x00") {
		return errors.New("systemd requires absolute paths without controls")
	}
	owner, err := m.owner()
	if err == nil && (owner.DataDir != dataDir || owner.Executable != executable) {
		return errors.New("现有服务使用另一个程序或数据目录，拒绝覆盖")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.path), 0755); err != nil {
		return err
	}
	stage, err := os.CreateTemp(filepath.Dir(m.path), ".edgepick-unit-")
	if err != nil {
		return err
	}
	defer os.Remove(stage.Name())
	if err = stage.Chmod(0644); err == nil {
		_, err = stage.WriteString(renderUnit(executable, dataDir, m.scope, m.configHome))
	}
	if err == nil {
		err = stage.Sync()
	}
	closeErr := stage.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(stage.Name(), m.path); err != nil {
		return err
	}
	if _, err = m.control("daemon-reload"); err != nil {
		return fmt.Errorf("systemd daemon-reload failed: %w", err)
	}
	return nil
}

func (m *Manager) SetEnabled(enabled bool, dataDir, executable string) (State, error) {
	if enabled {
		if err := m.Install(dataDir, executable); err != nil {
			return State{}, err
		}
	} else {
		if err := m.available(); err != nil {
			return State{}, err
		}
		if _, err := m.owner(); errors.Is(err, os.ErrNotExist) {
			return m.Status(dataDir, executable), nil
		}
		if !m.Matches(dataDir, executable) {
			return State{}, errors.New("拒绝修改其他安装的自启配置")
		}
	}
	action := "disable"
	if enabled {
		action = "enable"
	}
	if _, err := m.control(action, unitName); err != nil {
		return State{}, fmt.Errorf("systemd %s failed: %w", action, err)
	}
	state := m.Status(dataDir, executable)
	if !state.Supported || state.Enabled != enabled {
		return state, errors.New("systemd 自启状态未按预期更新")
	}
	return state, nil
}

func (m *Manager) Active(dataDir string) bool {
	if !m.Matches(dataDir, "") {
		return false
	}
	output, err := m.control("is-active", unitName)
	return err == nil && strings.TrimSpace(string(output)) == "active"
}

func (m *Manager) Start(dataDir, executable string) (bool, error) {
	if !m.Matches(dataDir, executable) {
		return false, nil
	}
	_, err := m.control("start", unitName)
	return true, err
}

func (m *Manager) Stop(dataDir string) (bool, error) {
	if !m.Matches(dataDir, "") {
		return false, nil
	}
	_, err := m.control("stop", unitName)
	return true, err
}

func (m *Manager) Remove(dataDir, executable string) error {
	if _, err := m.owner(); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if !m.Matches(dataDir, executable) {
		return errors.New("拒绝删除其他安装或非托管服务")
	}
	if _, err := m.control("stop", unitName); err != nil {
		return err
	}
	if _, err := m.control("disable", unitName); err != nil {
		return err
	}
	if err := os.Remove(m.path); err != nil {
		return err
	}
	_, err := m.control("daemon-reload")
	return err
}

// The helper must live outside the service cgroup, which systemd cleans up on exit.
func (m *Manager) LaunchHelper(executable, helper, dataDir, id string) (bool, error) {
	return m.launchHelper(executable, helper, dataDir, id, "update", "EDGEPICK_UPDATE_DIR", "__update-helper")
}

func (m *Manager) LaunchRestartHelper(executable, dataDir, id string) (bool, error) {
	return m.launchHelper(executable, executable, dataDir, id, "restart", "EDGEPICK_RESTART_DIR", "__restart-helper")
}

func (m *Manager) launchHelper(executable, helper, dataDir, id, kind, env, command string) (bool, error) {
	if !m.Matches(dataDir, executable) || !m.Active(dataDir) {
		return false, nil
	}
	args := []string{"--quiet", "--collect", "--unit=edgepick-" + kind + "-" + id, "--property=Type=exec", "--setenv=" + env + "=" + dataDir}
	if m.scope == "user" {
		args = append([]string{"--user"}, args...)
		args = append(args, "--setenv=XDG_CONFIG_HOME="+m.configHome)
	}
	args = append(args, "--", helper, command, id)
	_, err := m.run("systemd-run", args...)
	return true, err
}

func renderUnit(executable, dataDir, scope, configHome string) string {
	owner, _ := json.Marshal(identity{Executable: executable, DataDir: dataDir})
	target, environment := "multi-user.target", ""
	if scope == "user" {
		target = "default.target"
		environment = "Environment=" + unitQuote("XDG_CONFIG_HOME="+configHome, false) + "\n"
	}
	return marker + string(owner) + "\n[Unit]\nDescription=EdgePick Cloudflare IP manager\nAfter=network-online.target\nWants=network-online.target\n\n[Service]\nType=simple\n" + environment + "ExecStart=" + unitArg(executable) + " --data-dir " + unitArg(dataDir) + " serve\nRestart=on-failure\nRestartSec=5s\nUMask=0077\nNoNewPrivileges=true\n\n[Install]\nWantedBy=" + target + "\n"
}

func unitArg(value string) string {
	return unitQuote(value, true)
}

func unitQuote(value string, expandDollar bool) string {
	value = strings.ReplaceAll(value, "%", "%%")
	if expandDollar {
		value = strings.ReplaceAll(value, "$", "$$")
	}
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	return `"` + value + `"`
}
