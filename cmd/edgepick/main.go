package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	"github.com/liyw0205/edgepick/internal/autostart"
	"github.com/liyw0205/edgepick/internal/paths"
	"github.com/liyw0205/edgepick/internal/restart"
	"github.com/liyw0205/edgepick/internal/server"
	"github.com/liyw0205/edgepick/internal/service"
	"github.com/liyw0205/edgepick/internal/updater"
	"github.com/liyw0205/edgepick/web"
	"golang.org/x/term"
)

var version = "v0.1.1-dev"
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
	if len(args) == 2 && args[0] == "__restart-helper" {
		dir := os.Getenv("EDGEPICK_RESTART_DIR")
		if dir == "" {
			return errors.New("restart helper requires a local data directory")
		}
		return restart.RunHelper(dir, args[1])
	}
	if len(args) == 2 && args[0] == "__update-helper" {
		dir := os.Getenv("EDGEPICK_UPDATE_DIR")
		if dir == "" {
			return errors.New("update helper requires a local update directory")
		}
		return updater.RunHelper(dir, args[1])
	}
	dir := os.Getenv("EDGEPICK_DATA_DIR")
	explicitDir := dir != ""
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
			if dir == "" {
				return errors.New("--data-dir requires a nonempty path")
			}
			explicitDir = true
		case "--no-color":
			noColor = true
		default:
			rest = append(rest, args[i])
		}
	}
	var err error
	if !explicitDir {
		dir, err = paths.DefaultDataDir()
		if err != nil {
			return err
		}
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	checkLegacy := true
	if len(rest) > 0 {
		switch rest[0] {
		case "help", "--help", "-h", "version", "--version", "data":
			checkLegacy = false
		}
	}
	if !explicitDir && runtime.GOOS == "linux" && checkLegacy {
		if err := paths.CheckLegacy(dir); err != nil {
			return err
		}
	}
	if len(rest) == 0 {
		if term.IsTerminal(int(os.Stdin.Fd())) {
			return menu(dir, noColor)
		}
		help()
		return nil
	}
	switch rest[0] {
	case "data":
		return dataCommand(dir, rest[1:])
	case "maintenance":
		return maintenanceCommand(dir, rest[1:])
	case "exit-risk":
		return riskCommand(dir, rest[1:])
	case "service":
		return serviceCommand(dir, rest[1:])
	case "update":
		return updateCommand(dir, rest[1:])
	case "optimize", "retest", "resume-download", "results", "subscriptions", "schedule":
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
		return serve(dir, 0, "")
	case "shell":
		if len(rest) < 2 || len(rest) > 3 {
			return errors.New("usage: shell <port> [127.0.0.1|0.0.0.0]")
		}
		port, err := strconv.ParseUint(rest[1], 10, 16)
		if err != nil || port == 0 {
			return errors.New("invalid shell port (1-65535)")
		}
		bind := "127.0.0.1"
		if len(rest) == 3 {
			bind = rest[2]
		}
		if bind != "127.0.0.1" && bind != "0.0.0.0" {
			return errors.New("invalid shell bind")
		}
		return serve(dir, int(port), bind)
	case "start":
		c, err := service.Start(dir)
		if err == nil {
			fmt.Println("服务已启动。数据目录:", dir)
			fmt.Printf("管理地址: http://%s/\n", c.Instance.Address)
		}
		return err
	case "stop":
		err := service.Stop(dir)
		if err == nil {
			fmt.Println("服务已停止")
		}
		return err
	case "restart":
		if _, err := service.Connect(dir); err == nil || autostart.New().Matches(dir, "") {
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
		return configCommand(dir, rest[1:])
	case "backup":
		return backupCommand(dir, rest[1:])
	case "auth":
		if len(rest) != 2 || rest[1] != "reset" {
			return errors.New("usage: auth reset")
		}
		c, err := service.Start(dir)
		if err != nil {
			return err
		}
		_, err = c.Request("POST", "/api/control/reset", nil)
		if err == nil {
			fmt.Printf("管理 Token 已重置，请打开 http://%s/ 设置新 Token。\n", c.Instance.Address)
		}
		return err
	default:
		return fmt.Errorf("unknown command: %s", rest[0])
	}
}
func help() {
	fmt.Println("维护: edgepick maintenance preview|apply --yes|health --profile official|status|cancel")
	fmt.Println("历史复测: edgepick retest --profile relay --run ID --endpoints https://192.0.2.1:443,https://[2001:db8::1]:443\n结果筛选: results --run ID --family ipv4 --scheme https --port 443 --region HKG --metric tcpMeanMs --max-latency 100")
	fmt.Println("下载续测: edgepick resume-download --profile official --run TASK_ID")
	fmt.Println("出口风险: edgepick exit-risk start|resume|status|cancel --profile official --run RUN_ID")
	fmt.Println("配置备份: edgepick backup list|create|upload|download|restore|delete\n  create --output PATH  创建并下载 ZIP\n  upload PATH           上传 ZIP；--restore --yes 可同时恢复\n  download ID --output PATH\n  restore|delete ID --yes")
	fmt.Println("EdgePick " + version + "\n\nUsage: edgepick [--data-dir PATH] [--no-color] <command>\n\n  serve                 前台运行\n  start|stop|restart     后台服务管理\n  status                服务状态\n  data path|migrate     默认数据目录 / 迁移旧数据 --from PATH\n  service               Linux systemd available|status|install|enable|disable|remove\n  optimize              优选；--profile official|relay --publish --json\n  results               导出；--profile official|relay --format txt|csv|json\n  subscriptions         generate|urls ID；--base-url http://IP:19199\n  schedule              list|add|run|enable|disable|remove\n  update                check|install|status；--version TAG\n  config show|example   查看脱敏配置 / 默认模板\n  config set KEY VALUE  修改配置；VALUE 为 - 时读取标准输入\n  auth reset            重置管理 Token\n  version               版本信息\n\n无参数且有终端时进入中文菜单。默认端口 19199。Linux root 数据目录 /var/lib/edgepick，普通用户 $XDG_DATA_HOME/edgepick 或 ~/.local/share/edgepick；其他平台暂保留 $PWD/.cfip。")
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
func serve(dir string, shellPort int, shellBind string) error {
	var a *app.App
	var err error
	if shellPort != 0 {
		a, err = app.OpenShell(dir, version, shellPort, shellBind, target)
	} else {
		a, err = app.Open(dir, version, target)
	}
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
	if !a.ShellMode {
		fmt.Printf("EdgePick %s  http://%s/  数据目录: %s\n", version, inst.Address, dir)
	}
	httpServer := &http.Server{Handler: server.New(a, web.Assets()), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	done := make(chan error, 1)
	go func() { done <- httpServer.Serve(listener) }()
	if a.ShellMode {
		// 0.0.0.0 is the listener address, not a useful browser destination.
		// Report loopback for the embedded management page while retaining the
		// bind address in the shell status snapshot.
		fmt.Printf("READY http://%s:%d/\n", shellEndpointHost(cfg.Server.Bind), cfg.Server.Port)
		go func() {
			// Closing the parent's pipe also ends the child after a GUI crash.
			input := bufio.NewScanner(os.Stdin)
			for input.Scan() && input.Text() != "stop" {
			}
			a.RequestShutdown()
		}()
		go watchOperations(a)
	}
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

func shellEndpointHost(bind string) string {
	if bind == "0.0.0.0" || bind == "::" || bind == "" {
		return "127.0.0.1"
	}
	return bind
}

// watchOperations surfaces the newest record of the three operation log
// categories the web console shows (updates, optimizations, schedules) onto the
// shell's stdout so the native console renders them without extra clients.
// It only emits a line when that category's newest entry changes.
func watchOperations(a *app.App) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	last := map[string]string{}
	emit := func(key, line string) {
		if line != "" && last[key] != line {
			last[key] = line
			fmt.Println(line)
		}
	}
	for {
		select {
		case <-a.Shutdown:
			return
		case <-ticker.C:
		}
		if list := a.Jobs.List(); len(list) > 0 {
			j := list[0]
			emit("jobs", "[优选任务] "+profileLabel(j.ProfileID)+" · "+jobStateText(j.State)+" · 保留 "+strconv.Itoa(j.ResultCount)+" · "+stamp(j.StartedAt)+errorSuffix(j.Error))
		}
		u := a.Updater.State()
		if u.Phase == "" {
			if hs, err := a.Updater.History(); err == nil && len(hs) > 0 {
				u = hs[0]
			}
		}
		if u.Phase != "" {
			ver := u.Version
			if u.PreviousVersion != "" {
				ver = u.PreviousVersion + " → " + u.Version
			}
			when := u.ChangedAt
			if when.IsZero() {
				when = u.StartedAt
			}
			emit("update", "[程序更新] "+updatePhaseText(u.Phase)+" "+ver+" · "+stamp(when)+errorSuffix(u.Error))
		}
		var latest *schedulerEntry
		for _, s := range a.Scheduler.List() {
			if s.LastAt == nil {
				continue
			}
			if latest == nil || s.LastAt.After(*latest.at) {
				latest = &schedulerEntry{name: s.Name, at: s.LastAt, state: s.LastTrigger, manual: s.LastManual, err: s.LastError}
				if s.LastExecution != nil {
					latest.state = s.LastExecution.State
				}
			}
		}
		if latest != nil {
			tag := "自动"
			if latest.manual {
				tag = "手动"
			}
			emit("schedules", "[定时任务] "+latest.name+"("+tag+") · "+scheduleStateText(latest.state)+" · "+stamp(*latest.at)+errorSuffix(latest.err))
		}
	}
}

type schedulerEntry struct {
	name   string
	at     *time.Time
	state  string
	manual bool
	err    string
}

func profileLabel(id string) string {
	switch id {
	case "official":
		return "官方优选"
	case "relay":
		return "中转优选"
	}
	return id
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return "时间未知"
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func errorSuffix(err string) string {
	if err = strings.TrimSpace(err); err == "" {
		return ""
	}
	return " · " + err
}

func jobStateText(state string) string {
	if text, ok := map[string]string{"queued": "等待中", "running": "执行中", "succeeded": "已完成", "partial": "部分完成", "failed": "失败", "cancelled": "已取消", "interrupted": "已中断", "expired": "记录已过期"}[state]; ok {
		return text
	}
	return state
}

func updatePhaseText(phase string) string {
	if text, ok := map[string]string{"idle": "空闲", "checking": "检查更新中", "downloading": "下载中", "verifying": "校验中", "installing": "安装中", "restarting": "重启中", "succeeded": "更新完成", "updated": "更新完成", "failed": "更新失败", "rolled_back": "已回滚", "interrupted": "已中断"}[phase]; ok {
		return text
	}
	return phase
}

func scheduleStateText(state string) string {
	if text, ok := map[string]string{"success": "触发成功", "failed": "触发失败", "skipped": "已跳过", "running": "执行中", "succeeded": "执行成功", "partial": "部分完成", "cancelled": "已取消", "interrupted": "已中断"}[state]; ok {
		return text
	}
	if state == "" {
		return "已执行"
	}
	return state
}

func menu(dir string, noColor bool) error {
	reader := bufio.NewReader(os.Stdin)
	for {
		title := "EdgePick " + version
		if !noColor {
			title = "\033[36m" + title + "\033[0m"
		}
		fmt.Println("\n" + title + "\n1 启动服务   2 服务状态   3 停止服务\n4 查看配置   5 修改 HOST / UUID / WS / 端口\n6 重置管理 Token\n7 优选 IP    8 查看结果   9 生成订阅\n10 订阅链接  11 计划任务  12 更新程序\n13 优选保留设置  14 Linux 开机自启\n15 备份管理\n0 退出菜单")
		fmt.Println("16 地区与延迟筛选  17 历史端点复测  18 下载测试设置")
		fmt.Println("19 数据保留与健康检查")
		fmt.Println("20 从下载阶段继续")
		fmt.Print("> ")
		line, err := reader.ReadString('\n')
		if err != nil {
			return nil
		}
		choice := strings.TrimSpace(line)
		var actionErr error
		switch choice {
		case "20":
			actionErr = resumeDownloadMenu(dir, reader)
		case "19":
			actionErr = maintenanceMenu(dir, reader)
		case "0":
			return nil
		case "15":
			actionErr = backupMenu(dir, reader)
		case "16":
			actionErr = qualityMenu(dir, reader)
		case "17":
			actionErr = retestMenu(dir, reader)
		case "18":
			actionErr = downloadMenu(dir, reader)
		case "14":
			m := autostart.New()
			executable, e := os.Executable()
			if e != nil {
				actionErr = e
				break
			}
			state := m.Status(dir, executable)
			if !state.Supported {
				actionErr = errors.New(state.Reason)
				break
			}
			label := "开机自启"
			if state.Scope == "user" {
				label = "登录自启"
			}
			fmt.Printf("当前%s: %t。开启? [y/N]: ", label, state.Enabled)
			value, _ := reader.ReadString('\n')
			action := "disable"
			if strings.EqualFold(strings.TrimSpace(value), "y") {
				action = "enable"
			}
			actionErr = serviceCommand(dir, []string{action})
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
		case "13":
			fmt.Print("字段 (topN 总保留数 / perRegionLimit 每地区保留数 / sourceCacheMaxAgeHours 缓存年龄): ")
			key, _ := reader.ReadString('\n')
			key = strings.TrimSpace(key)
			if key != "topN" && key != "perRegionLimit" && key != "sourceCacheMaxAgeHours" {
				actionErr = errors.New("字段无效")
				break
			}
			fmt.Print("新值 (每地区默认 10，0 不限制): ")
			value, _ := reader.ReadString('\n')
			actionErr = configCommand(dir, []string{"set", "optimization." + key, strings.TrimSpace(value)})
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
				args = []string{"subscriptions", "urls", p}
			}
			actionErr = operation(dir, args)
		case "11":
			fmt.Print("操作 (list/add/run/enable/disable/remove): ")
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
				fmt.Print("安装当前通道最新版本并重启? [y/N]: ")
				line, _ := reader.ReadString('\n')
				if strings.EqualFold(strings.TrimSpace(line), "y") {
					fmt.Println("下载源:")
					if err := updateCommand(dir, []string{"sources"}); err != nil {
						return err
					}
					fmt.Print("下载源 ID (留空直连): ")
					source, _ := reader.ReadString('\n')
					source = strings.TrimSpace(source)
					if source == "" {
						source = "direct"
					}
					actionErr = updateCommand(dir, []string{"install", "--source", source})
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
