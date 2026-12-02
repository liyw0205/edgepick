package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/server"
	"github.com/liyw0205/edgepick/internal/service"
	"github.com/liyw0205/edgepick/internal/updater"
	"github.com/liyw0205/edgepick/web"
	"golang.org/x/term"
)

var version = "v0.1.0-dev"
var commit = "unknown"
var buildTime = "unknown"
var target = ""

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "EdgePick:", err)
		os.Exit(1)
	}
}
func run(args []string) error {
	if len(args) == 2 && args[0] == "__update-helper" {
		dir := os.Getenv("EDGEPICK_UPDATE_DIR")
		if dir == "" {
			return errors.New("update helper requires a local update directory")
		}
		return updater.RunHelper(dir, args[1])
	}
	dir := os.Getenv("EDGEPICK_DATA_DIR")
	if dir == "" {
		dir = ".cfip"
	}
	noColor := os.Getenv("NO_COLOR") != ""
	var rest []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--data-dir":
			i++
			if i >= len(args) {
				return errors.New("--data-dir requires a path")
			}
			dir = args[i]
		case "--no-color":
			noColor = true
		default:
			rest = append(rest, args[i])
		}
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if len(rest) == 0 {
		if term.IsTerminal(int(os.Stdin.Fd())) {
			return menu(dir, noColor)
		}
		help()
		return nil
	}
	switch rest[0] {
	case "update":
		return updateCommand(dir, rest[1:])
	case "optimize", "results", "subscriptions", "schedule":
		return operation(dir, rest)
	case "help", "--help", "-h":
		help()
		return nil
	case "version", "--version":
		if target == "" {
			target = runtime.GOOS + "-" + runtime.GOARCH
			if runtime.GOOS == "android" {
				target += "-termux"
			}
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]string{"version": version, "commit": commit, "target": target, "buildTime": buildTime})
	case "serve":
		return serve(dir)
	case "start":
		_, err := service.Start(dir)
		if err == nil {
			fmt.Println("服务已启动。数据目录:", dir)
			printBootstrapLog(dir)
		}
		return err
	case "stop":
		err := service.Stop(dir)
		if err == nil {
			fmt.Println("服务已停止")
		}
		return err
	case "restart":
		if _, err := service.Connect(dir); err == nil {
			if err = service.Stop(dir); err != nil {
				return err
			}
		}
		_, err := service.Start(dir)
		return err
	case "status":
		c, err := service.Connect(dir)
		if err != nil {
			return err
		}
		b, err := c.Request("GET", "/api/status", nil)
		if err == nil {
			pretty(b)
		}
		return err
	case "config":
		if len(rest) > 1 && rest[1] == "example" {
			return json.NewEncoder(os.Stdout).Encode(config.Default())
		}
		c, err := service.Start(dir)
		if err != nil {
			return err
		}
		b, err := c.Request("GET", "/api/config", nil)
		if err != nil {
			return err
		}
		if len(rest) == 1 || rest[1] == "show" {
			pretty(b)
			return nil
		}
		if len(rest) < 3 || rest[1] != "set" {
			return errors.New("usage: config show | config set <key> <value|->")
		}
		var v any
		value := ""
		if len(rest) > 3 {
			value = rest[3]
		} else {
			return errors.New("missing configuration value")
		}
		if value == "-" {
			raw, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
			if err != nil {
				return err
			}
			value = strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
		}
		if json.Unmarshal([]byte(value), &v) != nil {
			v = value
		}
		var cfg map[string]any
		_ = json.Unmarshal(b, &cfg)
		patch := map[string]any{"revision": cfg["revision"]}
		child := patch
		keys := strings.Split(rest[2], ".")
		for _, k := range keys[:len(keys)-1] {
			next := map[string]any{}
			child[k] = next
			child = next
		}
		child[keys[len(keys)-1]] = v
		out, err := c.Request("PATCH", "/api/config", patch)
		if err == nil {
			pretty(out)
		}
		return err
	case "auth":
		if len(rest) != 2 || rest[1] != "reset" {
			return errors.New("usage: auth reset")
		}
		c, err := service.Start(dir)
		if err != nil {
			return err
		}
		b, err := c.Request("POST", "/api/control/reset", nil)
		if err == nil {
			pretty(b)
		}
		return err
	default:
		return fmt.Errorf("unknown command: %s", rest[0])
	}
}
func help() {
	fmt.Println("EdgePick " + version + "\n\nUsage: edgepick [--data-dir PATH] [--no-color] <command>\n\n  serve                 前台运行\n  start|stop|restart     后台服务管理\n  status                服务状态\n  optimize              优选；--profile official|relay --publish --json\n  results               导出；--profile official|relay --format txt|csv|json\n  subscriptions         generate|urls ID；--base-url http://IP:19199\n  schedule              list|add|enable|disable|remove\n  update                check|install|status；--version TAG\n  config show|example   查看脱敏配置 / 默认模板\n  config set KEY VALUE  修改配置；VALUE 为 - 时读取标准输入\n  auth reset            重置管理 Token\n  version               版本信息\n\n无参数且有终端时进入中文菜单。默认端口 19199，数据目录 $PWD/.cfip。")
}
func pretty(b []byte) {
	var v any
	if json.Unmarshal(b, &v) == nil {
		data, _ := json.MarshalIndent(v, "", "  ")
		fmt.Println(string(data))
	} else {
		fmt.Println(string(b))
	}
}
func serve(dir string) error {
	a, err := app.Open(dir, version, target)
	if err != nil {
		return err
	}
	closed := false
	defer func() {
		if !closed {
			_ = a.Close()
		}
	}()
	cfg := a.Config()
	listener, err := net.Listen("tcp", cfg.Server.Address())
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.Server.Address(), err)
	}
	host := cfg.Server.Bind
	if host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	if host == "::" {
		host = "::1"
	}
	inst := service.Instance{Address: net.JoinHostPort(host, strconv.Itoa(cfg.Server.Port)), ID: a.InstanceID, PID: os.Getpid()}
	if err = a.Store.WriteJSON("instance.json", inst); err != nil {
		listener.Close()
		return err
	}
	defer func() {
		if err := service.RemoveInstance(a.Store.Dir); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		if err := a.Close(); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		closed = true
	}()
	if a.Bootstrap != "" {
		fmt.Println("首次设置 Bootstrap Code:", a.Bootstrap)
	}
	fmt.Printf("EdgePick %s  http://%s/  数据目录: %s\n", version, inst.Address, dir)
	httpServer := &http.Server{Handler: server.New(a, web.Assets()), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	done := make(chan error, 1)
	go func() { done <- httpServer.Serve(listener) }()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-signals:
	case <-a.Shutdown:
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return httpServer.Shutdown(ctx)
}
func printBootstrapLog(dir string) {
	c, err := service.Connect(dir)
	if err != nil {
		return
	}
	data, err := c.Request("GET", "/api/control/bootstrap", nil)
	if err != nil {
		return
	}
	var state struct {
		Code string `json:"bootstrapCode"`
	}
	if json.Unmarshal(data, &state) == nil && state.Code != "" {
		fmt.Println("首次设置 Bootstrap Code:", state.Code)
	}
	fmt.Printf("管理地址: http://%s/\n", c.Instance.Address)
}
func menu(dir string, noColor bool) error {
	reader := bufio.NewReader(os.Stdin)
	for {
		title := "EdgePick " + version
		if !noColor {
			title = "\033[36m" + title + "\033[0m"
		}
		fmt.Println("\n" + title + "\n1 启动服务   2 服务状态   3 停止服务\n4 查看配置   5 修改 HOST / UUID / WS / 端口\n6 重置管理 Token\n7 优选 IP    8 查看结果   9 生成订阅\n10 订阅链接  11 计划任务  12 更新程序\n0 退出菜单")
		fmt.Print("> ")
		line, err := reader.ReadString('\n')
		if err != nil {
			return nil
		}
		choice := strings.TrimSpace(line)
		var actionErr error
		switch choice {
		case "0":
			return nil
		case "1":
			actionErr = run([]string{"--data-dir", dir, "start"})
		case "2":
			actionErr = run([]string{"--data-dir", dir, "status"})
		case "3":
			actionErr = service.Stop(dir)
		case "4":
			actionErr = run([]string{"--data-dir", dir, "config", "show"})
		case "5":
			fmt.Print("字段 (host/uuid/wsPath/port): ")
			key, _ := reader.ReadString('\n')
			key = strings.TrimSpace(key)
			fields := map[string]string{"host": "edgetunnel.host", "uuid": "edgetunnel.uuid", "wsPath": "edgetunnel.wsPath", "port": "server.port"}
			full, ok := fields[key]
			if !ok {
				actionErr = errors.New("字段无效")
				break
			}
			fmt.Print("新值: ")
			var value string
			if key == "uuid" {
				raw, e := term.ReadPassword(int(os.Stdin.Fd()))
				fmt.Println()
				if e != nil {
					actionErr = e
					break
				}
				value = string(raw)
			} else {
				value, _ = reader.ReadString('\n')
				value = strings.TrimSpace(value)
			}
			actionErr = run([]string{"--data-dir", dir, "config", "set", full, value})
		case "6":
			actionErr = run([]string{"--data-dir", dir, "auth", "reset"})
		case "7", "8", "9", "10":
			fmt.Print("模式 (official / relay，默认 official): ")
			p, _ := reader.ReadString('\n')
			p = strings.TrimSpace(p)
			if p == "" {
				p = "official"
			}
			args := []string{}
			switch choice {
			case "7":
				fmt.Print("同时发布订阅? [y/N]: ")
				v, _ := reader.ReadString('\n')
				args = []string{"optimize", "--profile", p}
				if strings.EqualFold(strings.TrimSpace(v), "y") {
					args = append(args, "--publish")
				}
			case "8":
				args = []string{"results", "--profile", p}
			case "9":
				args = []string{"subscriptions", "generate", p}
			case "10":
				fmt.Print("访问地址 (http://设备IP:19199): ")
				v, _ := reader.ReadString('\n')
				args = []string{"subscriptions", "urls", p, "--base-url", strings.TrimSpace(v)}
			}
			actionErr = operation(dir, args)
		case "11":
			fmt.Print("操作 (list/add/enable/disable/remove): ")
			v, _ := reader.ReadString('\n')
			v = strings.TrimSpace(v)
			args := []string{"schedule", v}
			if v == "add" {
				fmt.Print("模式 (official/relay): ")
				p, _ := reader.ReadString('\n')
				fmt.Print("间隔分钟: ")
				n, _ := reader.ReadString('\n')
				args = append(args, "--profile", strings.TrimSpace(p), "--interval", strings.TrimSpace(n))
			} else if v != "list" {
				fmt.Print("计划 ID: ")
				id, _ := reader.ReadString('\n')
				args = append(args, strings.TrimSpace(id))
			}
			actionErr = operation(dir, args)
		case "12":
			actionErr = updateCommand(dir, []string{"check"})
			if actionErr == nil {
				fmt.Print("安装最新稳定版并重启? [y/N]: ")
				line, _ := reader.ReadString('\n')
				if strings.EqualFold(strings.TrimSpace(line), "y") {
					actionErr = updateCommand(dir, []string{"install"})
				}
			}
		default:
			fmt.Println("请选择菜单编号")
		}
		if actionErr != nil {
			fmt.Fprintln(os.Stderr, actionErr)
		}
	}
}
