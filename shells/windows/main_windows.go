package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/liyw0205/edgepick/shells"
	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

//go:embed icon.ico
var appIcon []byte

var (
	user32        = windows.NewLazySystemDLL("user32.dll")
	defWindowProc = user32.NewProc("DefWindowProcW")
	destroyWindow = user32.NewProc("DestroyWindow")
	postQuit      = user32.NewProc("PostQuitMessage")
	loadImage     = user32.NewProc("LoadImageW")
)

type windowClass struct {
	size, style                   uint32
	wndProc                       uintptr
	classExtra, windowExtra       int32
	instance, icon, cursor, brush uintptr
	menu, name                    *uint16
	smallIcon                     uintptr
}

type message struct {
	hwnd    uintptr
	id      uint32
	w, l    uintptr
	time    uint32
	x, y    int32
	private uint32
}

type application struct {
	*service
	hwnd    uintptr
	console *edge.Chromium
	closing bool
}

func wide(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(s)
	return p
}

func alert(err error) {
	windows.MessageBox(0, wide(err.Error()), wide("EdgePick"), windows.MB_ICONERROR)
}

func windowsConsole() string {
	page := strings.Replace(shells.Console, "</section>", `<hr><div class="row"><h2>优选任务</h2><span id="opt-state">暂无任务</span></div><p id="opt-progress">可从这里启动优选，并查看实时进度。</p><div class="row"><button id="opt-start" type="button">开始优选</button><button id="opt-cancel" type="button" disabled>取消优选</button></div><p id="opt-error" role="alert"></p></section>`, 1)
	return strings.Replace(page, "</body>", `<script>
'use strict';
(()=>{const el=id=>document.getElementById(id), bridge=window.EdgePick||(window.chrome&&window.chrome.webview);let current=null;
function send(type){if(bridge)bridge.postMessage(JSON.stringify({type}))}
const previous=window.edgeUpdate;window.edgeUpdate=s=>{previous&&previous(s);const j=s.optimization;current=j||null;
 el('opt-start').disabled=s.state!=='running'||!!(j&&j.state==='running');el('opt-cancel').disabled=!(j&&j.state==='running');
 el('opt-state').textContent=j?(j.state==='running'?'进行中 · '+(j.stage||'准备中'):j.state==='succeeded'?'已完成':j.state==='cancelled'?'已取消':j.state==='error'?'出错':'已结束'):'暂无任务';
 const p=j&&j.progress||{};el('opt-progress').textContent=j&&j.state==='running'?(j.stage||'优选')+'：'+(p.done||0)+'/'+(p.total||0)+'，成功 '+(p.passed||0)+'，失败 '+(p.failed||0):j&&j.state==='succeeded'?'优选完成，结果 '+(j.resultCount||0)+' 条':j&&j.state==='cancelled'?'任务已取消':j&&j.state==='error'?j.error||'请求失败':'可从这里启动优选，并查看实时进度。';
 el('opt-error').textContent=j&&j.state==='error'?j.error||'优选请求失败':'';
};el('opt-start').onclick=()=>send('optimization_start');el('opt-cancel').onclick=()=>send('optimization_cancel');})();
</script></body>`, 1)
}

func main() {
	runtime.LockOSThread()
	if err := run(); err != nil {
		alert(err)
	}
}

func run() error {
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		return err
	}
	defer windows.CoUninitialize()
	user32.NewProc("SetProcessDPIAware").Call()
	mutex, err := windows.CreateMutex(nil, false, wide(`Local\EdgePick.Desktop`))
	if mutex != 0 {
		defer windows.CloseHandle(mutex)
	}
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return errors.New("EdgePick 已在运行，请切换到已有窗口。")
	}
	if err != nil {
		return err
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	base = filepath.Join(base, "EdgePick")
	dir := filepath.Join(base, "data")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	iconPath := filepath.Join(dir, "edgepick-icon.ico")
	if err := os.WriteFile(iconPath, appIcon, 0600); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	a := &application{service: newService(dir, filepath.Join(filepath.Dir(exe), "edgepick-core.exe"))}
	a.configure = func(cmd *exec.Cmd) {
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	}

	instance, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := user32.NewProc("LoadCursorW").Call(0, 32512)
	icon, _, _ := loadImage.Call(0, uintptr(unsafe.Pointer(wide(iconPath))), 1, 32, 32, 0x10)
	smallIcon, _, _ := loadImage.Call(0, uintptr(unsafe.Pointer(wide(iconPath))), 1, 16, 16, 0x10)
	class := windowClass{wndProc: syscall.NewCallback(a.dispatch), name: wide("EdgePickDesktop"), instance: instance, cursor: cursor, brush: 6, icon: icon, smallIcon: smallIcon}
	class.size = uint32(unsafe.Sizeof(class))
	if ok, _, err := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&class))); ok == 0 {
		return err
	}
	hwnd, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class.name)), uintptr(unsafe.Pointer(wide("EdgePick"))),
		0x02cf0000, 0x80000000, 0x80000000, 1100, 800, 0, 0, instance, 0)
	if hwnd == 0 {
		return err
	}
	a.hwnd = hwnd
	// Separate WebViews: only the bundled about:blank document has a
	// native message bridge. Never inject management content into it.
	view := edge.NewChromium()
	view.DataPath = filepath.Join(base, "WebView2")
	view.SetErrorCallback(func(err error) {
		alert(fmt.Errorf("WebView2 错误，请确认已安装 Microsoft Edge WebView2 运行时：%w", err))
	})
	view.Embed(hwnd)
	settings, err := view.GetSettings()
	if err != nil {
		return err
	}
	settings.PutIsStatusBarEnabled(false)
	settings.PutAreDevToolsEnabled(false)
	settings.PutAreDefaultContextMenusEnabled(false)
	settings.PutIsZoomControlEnabled(false)
	// Only the bundled console document receives the native message bridge; the
	// management UI now opens in the system browser.
	if err := settings.PutIsWebMessageEnabled(true); err != nil {
		return err
	}
	view.AllowExternalDrag(false)
	view.Resize()
	a.console = view
	a.console.MessageCallback = a.command
	a.console.NavigateToString(windowsConsole())
	if a.AutoStart {
		a.start(a.Port, a.Bind)
	}
	if id, _, err := user32.NewProc("SetTimer").Call(hwnd, 1, 100, 0); id == 0 {
		return err
	}
	user32.NewProc("ShowWindow").Call(hwnd, 5)
	get := user32.NewProc("GetMessageW")
	translate := user32.NewProc("TranslateMessage")
	dispatch := user32.NewProc("DispatchMessageW")
	var msg message
	for {
		r, _, err := get.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) < 0 {
			return err
		}
		if r == 0 {
			return nil
		}
		translate.Call(uintptr(unsafe.Pointer(&msg)))
		dispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func (a *application) dispatch(hwnd, id, w, l uintptr) uintptr {
	switch id {
	case 5: // WM_SIZE
		if a.console != nil && w != 1 {
			a.console.Resize()
		}
	case 3: // WM_MOVE
		if a.console != nil {
			a.console.NotifyParentWindowPositionChanged()
		}
	case 0x113: // WM_TIMER
		if w == 1 {
			if a.tick() {
				a.update()
			}
			if a.closing && a.child == nil {
				destroyWindow.Call(hwnd)
			}
			return 0
		}
	case 0x10: // WM_CLOSE: keep draining output while the child shuts down.
		a.closing = true
		a.stop(0)
		if a.child == nil {
			destroyWindow.Call(hwnd)
		} else {
			a.update()
		}
		return 0
	case 2: // WM_DESTROY
		if a.console != nil {
			a.console.ShuttingDown()
		}
		postQuit.Call(0)
		return 0
	}
	result, _, _ := defWindowProc.Call(hwnd, id, w, l)
	return result
}

func (a *application) update() {
	a.console.Eval(a.snapshot())
}

func (a *application) command(text string, _ *edge.ICoreWebView2, args *edge.ICoreWebView2WebMessageReceivedEventArgs) {
	origin, err := args.GetSource()
	if err != nil || origin != "about:blank" || a.closing {
		return
	}
	var c struct {
		Type     string
		Port     int
		Bind     string
		Enabled  bool
		Visible  bool
		Reload   bool
		Y, Scale float64
	}
	if json.Unmarshal([]byte(text), &c) != nil {
		return
	}
	switch c.Type {
	case "ready":
		// No embedded management page to hide.
	case "start":
		a.start(c.Port, c.Bind)
	case "restart":
		if a.State == "running" && validPort(c.Port) {
			if c.Bind == "127.0.0.1" || c.Bind == "0.0.0.0" {
				a.Bind = c.Bind
			}
			a.stop(c.Port)
		}
	case "stop":
		a.stop(0)
	case "clear":
		a.Logs = []string{}
	case "autostart":
		a.AutoStart = c.Enabled
		value := "0"
		if a.AutoStart {
			value = "1"
		}
		if err := os.WriteFile(filepath.Join(a.dir, "autostart"), []byte(value), 0600); err != nil {
			a.log("保存自动启动设置失败：" + err.Error())
		}
	case "open":
		if a.URL != "" {
			if err := windows.ShellExecute(windows.Handle(a.hwnd), wide("open"), wide(a.URL), nil, nil, 1); err != nil {
				a.log("打开浏览器失败：" + err.Error())
			}
		}
	case "page":
		if c.Visible && a.URL != "" {
			if err := windows.ShellExecute(windows.Handle(a.hwnd), wide("open"), wide(a.URL), nil, nil, 1); err != nil {
				a.log("打开管理页面失败：" + err.Error())
			}
		}
	case "optimization_start":
		if err := a.startOptimization(); err != nil {
			a.Optimization = map[string]any{"state": "error", "error": err.Error()}
		}
	case "optimization_cancel":
		if err := a.cancelOptimization(); err != nil {
			a.Optimization = map[string]any{"state": "error", "error": err.Error()}
		}
	default:
		return
	}
	a.update()
}
