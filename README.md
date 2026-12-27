# EdgePick

Cloudflare 官方与中转 IP 优选、订阅生成和跨平台管理工具。

当前版本：**v0.1.0-rc.34 候选版**。支持 Linux、Android arm64 / Termux、Windows 和 macOS；另提供无需 Termux 的 Android 应用和 Windows GUI。

- Go 单文件程序，内嵌手机与电脑网页管理界面，提供中文终端菜单。
- 官方与中转优选、IPv4/IPv6、HTTP/HTTPS、分级下载测速、阶段续测和定时任务。
- Cloudflare trace 校验与平均 TCP 延迟排序，默认保留 100 个、每地区最多 10 个；发布前验证 WS，失败不占地区名额。
- 本机生成 VLESS、V2Ray、Mihomo/Clash Meta、sing-box 订阅；支持配置备份和可选 IPPure 出口风险检测。

## 安装

### Linux / macOS / Termux

需要 `curl`（或 `wget`）、`unzip` 和 SHA-256 工具。Termux 先运行 `pkg install curl unzip`，使用 Android arm64 包，不使用 Linux arm64 包；建议在 `cd "$HOME"` 后安装。

```sh
curl -fsSL https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/install.sh -o edgepick-install.sh
sh edgepick-install.sh --version v0.1.0-rc.34 --start
edgepick --version
```

Termux 默认安装到 `$PREFIX/bin`；Linux/macOS root 默认 `/usr/local/bin`，普通用户默认 `~/.local/bin`。普通用户如提示找不到 `edgepick`，运行 `export PATH="$HOME/.local/bin:$PATH"`。

### Windows PowerShell

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/install.ps1 -OutFile edgepick-install.ps1
./edgepick-install.ps1 -Version v0.1.0-rc.34 -Start
```

普通用户安装到 `%LOCALAPPDATA%\Programs\EdgePick\bin`，管理员安装到 `%ProgramFiles%\EdgePick\bin`。安装器会添加 PATH，完成后新开终端。

也可从 [发行版](https://github.com/liyw0205/edgepick/releases) 下载对应 ZIP，校验 `SHA256SUMS`，解压后运行 `./bin/edgepick start`（Windows 为 `./bin/edgepick.exe start`）。Termux 不要把程序放在通常禁止执行的共享存储。

## 使用

打开 **http://127.0.0.1:19199/**，其他设备使用 `http://设备IP:19199/`。首次设置并确认管理 Token（至少 8 个字符），在可信网络中完成后再开放端口。优选无需 HOST/UUID；生成订阅需填写自己的 edgetunnel HOST、UUID 和 WebSocket 路径，项目不提供节点或凭据。

```sh
edgepick                 # 中文终端菜单
edgepick status          # 查看服务
edgepick start           # 后台启动
edgepick stop            # 停止服务
```

默认端口 **19199**。Linux 安装器自动注册可用 systemd，网页可开关自启；其他平台使用后台运行，不自动安装系统启动项。

Linux root 数据目录为 `/var/lib/edgepick`，普通用户为 `$XDG_DATA_HOME/edgepick` 或 `~/.local/share/edgepick`。Termux、Windows、macOS 默认使用启动工作目录的 `.cfip/`，安装、启动、更新和卸载需使用同一工作目录；从别处运行程序时用 `edgepick --data-dir PATH ...` 指定原数据目录，维护脚本用 `--data-dir PATH`（PowerShell 脚本为 `-DataDir PATH`）。`EDGEPICK_DATA_DIR` 可为 POSIX 脚本及程序指定数据目录，显式参数优先。

订阅窗口提供以下 Android 客户端的导入按钮、对应格式的复制链接和官方项目入口：

| 客户端 | 订阅格式 |
| --- | --- |
| [v2rayNG](https://github.com/2dust/v2rayNG) | V2Ray Base64 |
| [FlClash](https://github.com/chen08209/FlClash) | Mihomo YAML |
| [Clash Meta for Android](https://github.com/MetaCubeX/ClashMetaForAndroid) | Mihomo YAML |
| [NekoBox for Android](https://github.com/Matsuridayo/NekoBoxForAndroid) | V2Ray Base64 |

打开客户端不代表导入完成，需在应用内确认并更新订阅。v2rayNG 在“订阅设置”检查记录，同一 URL 不重复新增；手动复制的订阅 URL 也应填入订阅设置，不是作为节点配置从剪贴板导入。NekoBox 使用上述上游的 GitHub 发行版；上游说明 Google Play 版本自 2024 年 5 月起由第三方控制、非开源，不属于本项目兼容范围。实际 APP 导入仍需对应设备验收。

## 更新

网页“程序更新”和终端菜单均可更新；脚本调用内置更新器，校验发行包，保留配置、Token、结果和订阅，启动失败时回滚。候选版默认检查后续候选版，稳定版默认检查稳定版。

Linux / macOS / Termux：

```sh
curl -fsSL https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/update.sh -o edgepick-update.sh
sh edgepick-update.sh --source direct
```

Windows PowerShell：

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/update.ps1 -OutFile edgepick-update.ps1
./edgepick-update.ps1 -Source direct
```

可用 `--source gh-proxy` / `-Source gh-proxy` 选择加速源，或 `--version TAG` / `-Version TAG` 指定较新版本；版本信息仍通过 GitHub 直连获取。不要对运行中的服务重新执行安装脚本。

rc.25 起更新请求使用 HTTP/1.1，避开对端 HTTP/2 `INTERNAL_ERROR`。旧版本遇到此错误，可在网页选择可用加速源后重试，或运行 `sh edgepick-update.sh --source gh-proxy --version v0.1.0-rc.34`（PowerShell 为 `./edgepick-update.ps1 -Source gh-proxy -Version v0.1.0-rc.34`）。源测试只检查响应头，不保证完整下载；失败时旧版本和数据保留，不会跳过校验或自动切换来源。

POSIX 更新和卸载脚本自动识别解压包、脚本旁或当前目录的 `bin/edgepick` / `edgepick`、PATH、`$PREFIX/bin`、`~/.local/bin`、旧版 `~/bin` 和 `/usr/local/bin`。显式 `--install-dir PREFIX` 或 `EDGEPICK_BIN` 优先，不递归扫描；多套安装请指定路径，`PREFIX` 不含末尾的 `bin`。Windows 可用 `-InstallDir PREFIX` 指定安装。

## 卸载

默认停止对应服务并删除程序，**保留配置、结果、日志和订阅数据**。Linux 同时移除本程序创建的 systemd 服务。

Linux / macOS / Termux：

```sh
curl -fsSL https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/uninstall.sh -o edgepick-uninstall.sh
sh edgepick-uninstall.sh
```

Windows PowerShell：

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/uninstall.ps1 -OutFile edgepick-uninstall.ps1
./edgepick-uninstall.ps1
```

仅在确认需要永久删除数据时加 `--purge-data` / `-PurgeData`；非交互还需 `--yes` / `-Yes`。自定义安装和数据目录时，更新与卸载均需保持原路径。

## 说明文档

- [详细配置、优选、订阅、备份及开发说明](https://github.com/liyw0205/edgepick/blob/main/docs/README.md)
- [第三方组件与许可证声明](https://github.com/liyw0205/edgepick/blob/main/docs/THIRD_PARTY_NOTICES.md)
- [发行版下载](https://github.com/liyw0205/edgepick/releases)
- [版本更新日志](https://github.com/liyw0205/edgepick/tree/main/changes)

项目采用 MIT 许可证；外部可选核心遵循其上游许可。
