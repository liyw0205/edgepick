# EdgePick

Cloudflare 官方与中转 IP 优选、订阅生成和跨平台管理工具。

当前为 **v0.1.0-rc.10 候选版本**。发行包和校验文件由版本标签工作流打包发布，见 [发行版下载](https://github.com/liyw0205/edgepick/releases)。安装候选版需明确指定版本。

- Go 单文件程序，内嵌适配手机和电脑的网页管理界面，同时提供彩色终端菜单。
- 默认端口 **19199**，可配置；运行数据保存在工作目录的 `.cfip/`。
- 官方优选与中转优选，默认 IPv4、HTTPS 443/8443，可选择 IPv6 与其他 HTTP/HTTPS 端口。
- 并发验证 Cloudflare trace 和地区，再经 VLESS + WebSocket 请求 gstatic `generate_204` 测代理延迟；默认保存前 100，每地区最多 10。
- VLESS + WebSocket 订阅，支持 V2Ray、Mihomo/Clash Meta、sing-box；`/sub` 自动选择格式。
- 首次设置管理令牌（Token），订阅使用独立密钥；支持客户端导入和复制链接。
- Linux、Android/Termux、Windows 和 macOS 独立发行包；菜单、命令行和网页共用校验/回滚更新器。

## 安装

在希望保存 `.cfip/` 的可写、可执行工作目录运行。类 Unix 系统安装脚本支持 sh/bash/dash/ash，需要 curl 或 wget、unzip 和 SHA-256 校验工具：

```sh
curl -fsSL https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/install.sh -o edgepick-install.sh
sh edgepick-install.sh --version v0.1.0-rc.10 --start
./bin/edgepick
```

在 Windows PowerShell 中安装：

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/install.ps1 -OutFile edgepick-install.ps1
./edgepick-install.ps1 -Version v0.1.0-rc.10 -Start
./bin/edgepick.exe
```

也可下载对应的 ZIP 压缩包，解压后运行 `bin/edgepick` 或 `bin/edgepick.exe`。Android arm64 使用 `android-arm64-termux` 包，不能用 Linux arm64 包；在 Termux 私有目录或有 root 权限的可执行目录运行，不能放在通常禁止执行的共享存储。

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
./bin/edgepick update install --version v0.1.0-rc.10 --source gh-proxy
./bin/edgepick stop
```

无参数在终端进入菜单。网页可管理来源、端口、定时计划、订阅、管理令牌和更新。`update` 默认跟随当前版本：候选版检查包含候选版的发行列表，稳定版仅检查稳定版；支持明确选择通道或版本，仅安装比当前版本新的版本。运行中的服务请使用更新器，重新运行安装器会要求先停止服务。默认不安装系统启动项，Linux/Termux/Windows/macOS 的持久运行需按实际环境配置，并保留相同的绝对数据目录。

优选页的“每地区保留数”默认 10，设为 0 不限制，设为 5 则每地区最多保留排序指标最低的 5 个端点。默认排序指标是代理延迟：通过候选 IP 建立 VLESS + WebSocket 隧道，再请求 `https://www.gstatic.com/generate_204`；TCP、TLS 和 Cloudflare trace 延迟也单独记录。先排序、去重并应用地区上限，再取总保留数（默认 100），不会从同一地区补足名额；合格地区不足时结果可能少于 100。地区按 IP 结果中显示的中文 trace 地区分组，同城数据中心共用名额，“未知地区”也共用一个名额组。这是 RTT 排序，不是带宽测速。官方、中转、手动与定时优选共用此设置；旧配置缺少该字段时默认 10，显式保存的 0 会保留。只影响后续优选，不改变已有结果或订阅。

每个样本先直连候选 IP 请求 `speed.cloudflare.com/cdn-cgi/trace`，测 TCP、TLS、首字节和响应总耗时并验证出口 IP / colo；之后再从同一候选 IP 建立 HOST 的 WebSocket，执行 UUID VLESS 握手，并经隧道访问 gstatic。gstatic 延迟从建立 WebSocket 开始计时，到收到 HTTP 204 响应头为止，包含候选连接、边缘 TLS（HTTPS 端口）、VLESS、目标 TLS 和 HTTP 请求，不只是 TCP 建连时间。执行优选需要先配置 HOST 与 UUID。旧配置升级时会将 v1 中的默认总保留数 50 迁移到 100，并将默认 TCP 排序迁移为 gstatic 代理延迟；自定义排序指标保留。

终端菜单“13 优选保留设置”可修改，或使用 `./bin/edgepick config set optimization.perRegionLimit 5`；恢复不限制使用 `./bin/edgepick config set optimization.perRegionLimit 0`。

“程序更新”提供版本列表、更新日志和“下载源”窗口。版本信息始终通过 GitHub 直连获取，加速源仅用于发行包及 SHA-256 校验文件的下载。下载前可临时选择内置源，不保存加速源配置；默认 GitHub 直连。批量测速只发出 HEAD 请求测响应延迟，不下载或解析文件，每个源最多 10000ms，最多三个并发。旧配置中的下载源不再生效。更新通道仍保存在 `.cfip/config.json`，终端可用 `config set update.channel prerelease` 修改。

网页版按当前页面的协议、IP 或域名及端口生成订阅链接，复制、二维码和客户端导入使用同一地址。普通 HTTP 页面或剪贴板权限被拒时会尝试兼容复制，仍不允许时打开并选中链接，不显示虚假的复制成功。终端默认使用本机服务地址，也可以用 `--base-url` 指定其他设备能访问的地址。

订阅地址、二维码和客户端导入在弹窗内显示；“订阅节点”窗口可筛选和查看当前发布的节点。默认节点名为 `{name}#{region}#{source}#{ip}#{latency}`，例如 `我的订阅#中国香港#official#192.0.2.1#12.34ms`。订阅配置可修改格式，支持 `{name}`、`{region}`、`{source}`、`{ip}`、`{latency}`、`{port}`、`{index}`；来源为 `official` 或 `relay`。升级自动迁移旧默认格式，自定义格式保持不变。延迟使用 gstatic 204 代理延迟；旧快照没有该数据时回退到 TCP 延迟，重名会自动加序号以保证客户端标签唯一。

IP 结果的中文地区来自 Cloudflare trace 数据中心代码映射，不代表候选 IP 的注册地址；无法识别时显示“未知地区”。升级或修改命名格式不会替换已发布订阅，需点击“从已保存 IP 生成”才应用新名称和节点元信息，原订阅密钥与链接不变。旧快照未记录的延迟、地区不会用当前测速结果冒充。

节点的 TLS 服务器名称（SNI）默认取 edgetunnel HOST。连接优选 IP 时，客户端用该域名进行 TLS 握手并验证证书。需要单独指定域名时，可展开设置页的“高级 TLS 设置”。

`/sub?token=订阅密钥` 根据客户端标识（User-Agent）自动选择格式，也可通过 `format=clash|singbox|v2ray|vless` 明确指定格式。普通旧版 Clash 不支持 VLESS，请使用 Mihomo/Clash Meta。所有格式在本机生成，不调用第三方订阅转换服务。

## 从源码运行

需要 Go 1.26+、Node.js 22+ 和 npm。开发服务器：

```sh
npm ci --prefix web
npm --prefix web run build
go run ./cmd/edgepick serve
```

默认在 `0.0.0.0:19199` 提供管理页面，数据写入当前目录 `.cfip/`。运行 `edgepick start` 可查看本机管理地址。优选的 gstatic 代理延迟测试和订阅发布都需要有效的网络来源及用户自己的 HOST、UUID；项目不提供可用节点或凭据。

可用终端命令：`serve`、`start`、`stop`、`restart`、`status`、`optimize`、`results`、`subscriptions`、`schedule`、`update`、`config` 和 `auth reset`。具体参数见 `edgepick help`。

GitHub Actions 仅负责构建、八个平台打包和发行：推送 `v*` 标签会发布发行版，也可手动触发打包。所有测试在本地按开发环境执行，普通提交和拉取请求（PR）不运行工作流。Go 测试、前端类型检查、Playwright 浏览器测试、客户端配置校验及安装/更新冒烟脚本均保留在仓库；前端测试可运行 `npm --prefix web run test:e2e`，需先在本地安装可用的 Playwright 浏览器。

固定版本配置校验覆盖 Mihomo 1.19.34 和 sing-box 1.14.7；Termux 已在 Android arm64 实际运行。Linux ARM、Windows arm64、root/Magisk/KernelSU 尚需对应设备验证，未验证的客户端不能宣称导入成功。优选的 gstatic 测速会经过 UUID VLESS 握手；发布前的 WebSocket 可达性检查仍只校验协议升级握手。项目不提供 HOST、UUID 或可用节点。可执行文件当前未签名或公证。

## 参考

- [CFData-WEB](https://github.com/PoemMisty/CFData-WEB)：官方与非标 IP 优选流程。
- [Sub-Store](https://github.com/sub-store-org/Sub-Store)：客户端识别、格式转换与兼容性设计。
- [StyleKit Neumorphism](https://www.stylekit.top/zh/styles/neumorphism)：管理界面视觉方向。

参考不代表复用其代码；实际引入代码和资源时应记录来源与许可证。第三方组件、图标和许可证说明见 [第三方声明](THIRD_PARTY_NOTICES.md)。
