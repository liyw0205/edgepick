# EdgePick 使用说明

Cloudflare 官方与中转 IP 优选、订阅生成和跨平台管理工具。

当前为 **v0.1.0-rc.11 候选版本**。发行包和校验文件由版本标签工作流打包发布，见 [发行版下载](https://github.com/liyw0205/edgepick/releases)。安装候选版需明确指定版本。

- Go 单文件程序，内嵌适配手机和电脑的网页管理界面，同时提供彩色终端菜单。
- 默认端口 **19199**，可配置；运行数据保存在工作目录的 `.cfip/`。
- 官方优选与中转优选，默认 IPv4、HTTPS 443/8443，可选择 IPv6 与其他 HTTP/HTTPS 端口。
- 并发验证 Cloudflare trace 和地区，默认按平均 TCP 延迟优选；默认保存前 100，每地区最多 10。
- VLESS + WebSocket 订阅，支持 V2Ray、Mihomo/Clash Meta、sing-box；`/sub` 自动选择格式。
- 首次设置管理令牌（Token），订阅使用独立密钥；支持客户端导入和复制链接。
- Linux、Android/Termux、Windows 和 macOS 独立发行包；菜单、命令行和网页共用校验/回滚更新器。

## 安装

从希望保存运行数据 `.cfip/` 的目录运行安装脚本。Linux 以 root 执行时默认安装到 `/usr/local/bin`；普通用户默认安装到 `~/.local/bin`。Termux 默认安装到 `$PREFIX/bin`。Windows PowerShell 管理员默认安装到 `%ProgramFiles%\EdgePick\bin` 并加入系统 PATH；普通用户默认安装到 `%LOCALAPPDATA%\Programs\EdgePick\bin` 并加入当前用户 PATH。Windows PATH 更新后请新开终端。Linux 普通用户若 `~/.local/bin` 尚未在 PATH 中，安装器会提示该目录；当前运行数据仍默认写入启动目录的 `.cfip/`。可用 `--install-dir` 或 `-InstallDir` 自定义安装位置。

类 Unix 系统安装脚本支持 sh/bash/dash/ash，需要 curl 或 wget、unzip 和 SHA-256 校验工具：

```sh
curl -fsSL https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/install.sh -o edgepick-install.sh
sh edgepick-install.sh --version v0.1.0-rc.11 --start
edgepick --version
```

在 Windows PowerShell 中安装：

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/install.ps1 -OutFile edgepick-install.ps1
./edgepick-install.ps1 -Version v0.1.0-rc.11 -Start
edgepick.exe --version
```

也可下载对应的 ZIP 压缩包，解压后运行 `bin/edgepick` 或 `bin/edgepick.exe`。Android arm64 使用 `android-arm64-termux` 包，不能用 Linux arm64 包；Termux 安装器写入 `$PREFIX/bin`，不要将二进制放在通常禁止执行的共享存储。

打开 `http://设备IP:19199`，输入并确认管理令牌（至少 8 个字符，最多 128 字节），然后填写自己的 edgetunnel 域名（HOST）、UUID 和 WebSocket 路径。首次启动或本机执行 `edgepick auth reset` 后，第一个成功提交管理令牌的人会获得管理权限，请在可信网络中完成设置后再开放端口。端口占用会明确失败，不随机改端口。

修改端口可运行 `./bin/edgepick config set server.port 19200`，服务未启动或原端口被占用时也可修改；已运行的服务需要 `./bin/edgepick restart` 才应用监听地址变更。终端菜单也提供配置入口。

配置位于 `.cfip/config.json`；UUID 是只写管理字段，管理令牌不用于订阅链接。官方与中转结果独立保存，兼容导出为 `.cfip/ip_test.txt`。手机客户端应使用可访问的局域网或公开地址，不能使用其他设备的 `127.0.0.1`。

## 使用与更新

```sh
./bin/edgepick optimize --profile official --publish
./bin/edgepick optimize --profile relay
./bin/edgepick subscriptions generate official
./bin/edgepick subscriptions urls official
./bin/edgepick update check
./bin/edgepick update sources
./bin/edgepick update test --source gh-proxy
./bin/edgepick update install --version v0.1.0-rc.11 --source gh-proxy
./bin/edgepick stop
```

无参数在终端进入菜单。网页可管理来源、端口、定时计划、订阅、管理令牌和更新。`update` 默认跟随当前版本：候选版检查包含候选版的发行列表，稳定版仅检查稳定版；支持明确选择通道或版本，仅安装比当前版本新的版本。运行中的服务请使用更新器，重新运行安装器会要求先停止服务。默认不安装系统启动项，Linux/Termux/Windows/macOS 的持久运行需按实际环境配置，并保留相同的绝对数据目录。

优选页的“每地区保留数”默认 10，设为 0 不限制，设为 5 则每地区最多保留排序指标最低的 5 个端点。默认排序指标是平均 TCP 连接延迟，也可选择首字节耗时或请求总耗时。先排序、去重并应用地区上限，再取总保留数（默认 100），不会从同一地区补足名额；合格地区不足时结果可能少于 100。地区按 IP 结果中显示的中文 trace 地区分组，同城数据中心共用名额，“未知地区”也共用一个名额组。这是延迟排序，不是带宽测速。官方、中转、手动与定时优选共用此设置；旧配置缺少该字段时默认 10，显式保存的 0 会保留。只影响后续优选，不改变已有结果或订阅。

每个样本直连候选 IP 请求 `speed.cloudflare.com/cdn-cgi/trace`，分别记录 TCP 建连、TLS 握手、首字节和响应总耗时，并验证出口 IP 与数据中心代码。TCP 延迟只表示到候选 IP 的连接耗时，不等同于代理客户端请求目标网站的端到端延迟。优选不再访问 gstatic 204，也不执行 VLESS 隧道握手，因此单独优选无需配置 HOST 与 UUID；生成或发布订阅仍需要配置它们。旧配置中已停用的 `proxyMeanMs` 排序项按 TCP 延迟处理，自定义首字节或总耗时排序保持不变。为兼容旧版更新器，读取旧排序项时不改写配置文件；在网页或终端保存配置后才写入当前设置。旧版 v1 配置中的默认总保留数 50 仍会迁移到 100，已有 v2 配置中的自定义保留数不变。

终端菜单“13 优选保留设置”可修改，或使用 `./bin/edgepick config set optimization.perRegionLimit 5`；恢复不限制使用 `./bin/edgepick config set optimization.perRegionLimit 0`。

“程序更新”提供版本列表、更新日志和“下载源”窗口。版本信息始终通过 GitHub 直连获取，加速源仅用于发行包及 SHA-256 校验文件的下载。下载前可临时选择内置源，不保存加速源配置；默认 GitHub 直连。批量测速只发出 HEAD 请求测响应延迟，不下载或解析文件，每个源最多 10000ms，最多三个并发。旧配置中的下载源不再生效。更新通道仍保存在 `.cfip/config.json`，终端可用 `config set update.channel prerelease` 修改。

网页版按当前页面的协议、IP 或域名及端口生成订阅链接，复制、二维码和客户端导入使用同一地址。普通 HTTP 页面或剪贴板权限被拒时会尝试兼容复制，仍不允许时打开并选中链接，不显示虚假的复制成功。终端默认使用本机服务地址，也可以用 `--base-url` 指定其他设备能访问的地址。

订阅地址、二维码和客户端导入在弹窗内显示；“订阅节点”窗口可筛选和查看当前发布的节点。默认节点名为 `{name}#{region}#{source}#{ip}#{latency}`，例如 `我的订阅#中国香港#official#192.0.2.1#12.34ms`。订阅配置可修改格式，支持 `{name}`、`{region}`、`{source}`、`{ip}`、`{latency}`、`{port}`、`{index}`；来源为 `official` 或 `relay`。升级自动迁移旧默认格式，自定义格式保持不变。新生成订阅的延迟使用平均 TCP 延迟，重名会自动加序号以保证客户端标签唯一；已发布的旧订阅快照保持不变，需重新生成才应用当前延迟。

IP 结果的中文地区来自 Cloudflare trace 数据中心代码映射，不代表候选 IP 的注册地址；无法识别时显示“未知地区”。升级或修改命名格式不会替换已发布订阅，需点击“从已保存 IP 生成”才应用新名称和节点元信息，原订阅密钥与链接不变。旧快照未记录的延迟、地区不会用当前测速结果冒充。

节点的 TLS 服务器名称（SNI）默认取 edgetunnel HOST。连接优选 IP 时，客户端用该域名进行 TLS 握手并验证证书。需要单独指定域名时，可展开设置页的“高级 TLS 设置”。

`/sub?token=订阅密钥` 根据客户端标识（User-Agent）自动选择格式，也可通过 `format=clash|singbox|v2ray|vless` 明确指定格式。普通旧版 Clash 不支持 VLESS，请使用 Mihomo/Clash Meta。所有格式在本机生成，不调用第三方订阅转换服务。

## 更新与卸载

更新脚本调用已安装程序的内置更新器，保留健康检查和失败回滚。数据目录必须与服务启动时一致，默认取当前目录的 `.cfip/`。Linux/Termux 支持 sh/bash/dash/ash：

```sh
curl -fsSL https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/update.sh -o edgepick-update.sh
sh edgepick-update.sh --data-dir "$PWD/.cfip" --source direct
```

可加 `--version TAG` 指定目标版本、`--source gh-proxy` 临时使用下载加速源；参数顺序不限。版本信息仍通过 GitHub 直连获取。更新成功后保留原二进制的访问权限，不将系统安装的 `755` 权限改为 `700`。

Windows PowerShell：

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/update.ps1 -OutFile edgepick-update.ps1
./edgepick-update.ps1 -DataDir "$PWD/.cfip" -Source direct
```

Windows 参数为 `-InstallDir`、`-DataDir`、`-Version`、`-Source`。也可直接执行 `edgepick.exe --data-dir PATH update install`。

卸载默认停止当前数据目录对应的服务，仅删除二进制，不删除配置、优选结果、日志或订阅数据：

```sh
curl -fsSL https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/uninstall.sh -o edgepick-uninstall.sh
sh edgepick-uninstall.sh --data-dir "$PWD/.cfip"
```

Windows PowerShell：

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/uninstall.ps1 -OutFile edgepick-uninstall.ps1
./edgepick-uninstall.ps1 -DataDir "$PWD/.cfip"
```

要同时删除数据，显式加 `--purge-data`（别名 `--purge`）或 `-PurgeData`。脚本会要求确认，非交互运行还需加 `--yes` / `-Yes`。清理目标必须包含普通文件 `config.json`，不能是文件系统根目录、用户主目录、符号链接或与程序的 `bin` 目录重叠的路径；解压目录下的 `.cfip/` 可以清理。发现服务停止失败或存在无法连接的实例记录时，卸载会中止，保留程序和数据。

更新/卸载脚本支持从解压目录、PATH 和系统默认安装目录查找程序；自定义位置可用 `--install-dir PREFIX` / `-InstallDir PREFIX` 指定，前缀不包含末尾的 `bin`。Windows 仅清理默认 EdgePick 专用目录的 PATH 项，不移除自定义共享目录；旧终端需重新打开。Linux/Termux 不修改 shell 启动文件。发行 ZIP 包含这些脚本，发行工作流也将它们作为独立附件发布，测试仍仅在本地执行。

## 从源码运行

需要 Go 1.26+、Node.js 22+ 和 npm。开发服务器：

```sh
npm ci --prefix web
npm --prefix web run build
go run ./cmd/edgepick serve
```

默认在 `0.0.0.0:19199` 提供管理页面，数据写入当前目录 `.cfip/`。运行 `edgepick start` 可查看本机管理地址。优选需要可访问的 IP 来源及 Cloudflare trace；订阅发布另外需要用户自己的 HOST、UUID，项目不提供可用节点或凭据。

可用终端命令：`serve`、`start`、`stop`、`restart`、`status`、`optimize`、`results`、`subscriptions`、`schedule`、`update`、`config` 和 `auth reset`。具体参数见 `edgepick help`。

GitHub Actions 仅负责构建、八个平台打包和发行：推送 `v*` 标签会发布发行版，也可手动触发打包。所有测试在本地按开发环境执行，普通提交和拉取请求（PR）不运行工作流。Go 测试、前端类型检查、Playwright 浏览器测试、客户端配置校验及安装/更新冒烟脚本均保留在仓库；前端测试可运行 `npm --prefix web run test:e2e`，需先在本地安装可用的 Playwright 浏览器。

固定版本配置校验覆盖 Mihomo 1.19.34 和 sing-box 1.14.7；Termux 已在 Android arm64 实际运行。Linux ARM、Windows arm64、root/Magisk/KernelSU 尚需对应设备验证，未验证的客户端不能宣称导入成功。发布前的 WebSocket 可达性检查只校验协议升级握手，不代表完整 VLESS 代理流量已验证。项目不提供 HOST、UUID 或可用节点。可执行文件当前未签名或公证。

## 参考

- [CFData-WEB](https://github.com/PoemMisty/CFData-WEB)：官方与非标 IP 优选流程。
- [Sub-Store](https://github.com/sub-store-org/Sub-Store)：客户端识别、格式转换与兼容性设计。
- [StyleKit Neumorphism](https://www.stylekit.top/zh/styles/neumorphism)：管理界面视觉方向。

参考不代表复用其代码；实际引入代码和资源时应记录来源与许可证。第三方组件、图标和许可证说明见 [第三方声明](THIRD_PARTY_NOTICES.md)。
