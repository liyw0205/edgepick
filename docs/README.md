# EdgePick 使用说明

Cloudflare 官方与中转 IP 优选、订阅生成和跨平台管理工具。

当前为 **v0.1.0-rc.17 候选版本**。发行包和校验文件由版本标签工作流打包发布，见 [发行版下载](https://github.com/liyw0205/edgepick/releases)。安装候选版需明确指定版本。

- Go 单文件程序，内嵌适配手机和电脑的网页管理界面，同时提供彩色终端菜单。
- 默认端口 **19199**，可配置；Linux 数据按系统/用户环境保存，不跟随工作目录或二进制位置。其他平台暂保留工作目录的 `.cfip/`。
- 官方优选与中转优选，默认 IPv4、HTTPS 443/8443，可选择 IPv6 与其他 HTTP/HTTPS 端口。
- 并发验证 Cloudflare trace 和地区，默认按平均 TCP 延迟优选；默认保存前 100，每地区最多 10。
- VLESS + WebSocket 订阅，支持 V2Ray、Mihomo/Clash Meta、sing-box；`/sub` 自动选择格式。
- 首次设置管理令牌（Token），订阅使用独立密钥；支持客户端导入和复制链接。
- 网页与终端配置备份管理，支持创建、下载、上传、恢复和删除，最多保存 5 个。
- Linux、Android/Termux、Windows 和 macOS 独立发行包；菜单、命令行和网页共用校验/回滚更新器。

## 安装

Linux 以 root 执行时默认安装到 `/usr/local/bin`，数据保存到 `/var/lib/edgepick`；普通用户安装到 `~/.local/bin`，数据保存到 `$XDG_DATA_HOME/edgepick`，未设置绝对 `XDG_DATA_HOME` 时使用 `~/.local/share/edgepick`。Linux 普通用户若 `~/.local/bin` 尚未在 PATH 中，安装器会提示该目录。Termux 默认安装到 `$PREFIX/bin`。Windows PowerShell 管理员默认安装到 `%ProgramFiles%\EdgePick\bin` 并加入系统 PATH；普通用户默认安装到 `%LOCALAPPDATA%\Programs\EdgePick\bin` 并加入当前用户 PATH。Windows PATH 更新后请新开终端。Termux 和 Windows 的数据路径与自启行为本轮暂不调整。

安装器、终端启动、更新和卸载共用同一默认数据路径。`--data-dir PATH` 优先于环境变量 `EDGEPICK_DATA_DIR`，后者优先于环境默认；修改安装目录不会改变数据目录。`edgepick data path` 可查看当前解析出的数据目录。

类 Unix 系统安装脚本支持 sh/bash/dash/ash，需要 curl 或 wget、unzip 和 SHA-256 校验工具：

```sh
curl -fsSL https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/install.sh -o edgepick-install.sh
sh edgepick-install.sh --version v0.1.0-rc.17 --start
edgepick --version
```

在 Windows PowerShell 中安装：

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/install.ps1 -OutFile edgepick-install.ps1
./edgepick-install.ps1 -Version v0.1.0-rc.17 -Start
edgepick.exe --version
```

也可下载对应的 ZIP 压缩包，解压后运行 `bin/edgepick` 或 `bin/edgepick.exe`。Android arm64 使用 `android-arm64-termux` 包，不能用 Linux arm64 包；Termux 安装器写入 `$PREFIX/bin`，不要将二进制放在通常禁止执行的共享存储。

打开 `http://设备IP:19199`，输入并确认管理令牌（至少 8 个字符，最多 128 字节），然后填写自己的 edgetunnel 域名（HOST）、UUID 和 WebSocket 路径。首次启动或本机执行 `edgepick auth reset` 后，第一个成功提交管理令牌的人会获得管理权限，请在可信网络中完成设置后再开放端口。端口占用会明确失败，不随机改端口。

修改端口可运行 `./bin/edgepick config set server.port 19200`，服务未启动或原端口被占用时也可修改；已运行的服务需要 `./bin/edgepick restart` 才应用监听地址变更。终端菜单也提供配置入口。

配置位于数据目录的 `config.json`；UUID 是只写管理字段，管理令牌不用于订阅链接。官方与中转结果独立保存，兼容导出为数据目录下的 `ip_test.txt`。手机客户端应使用可访问的局域网或公开地址，不能使用其他设备的 `127.0.0.1`。

`ip_test.txt` 保存当前优选模式最近一次成功优选的完整保留结果，仅由优选任务更新。订阅的地址族、协议与节点数量独立配置，内置订阅默认最多 50 个节点；生成订阅不会缩减或覆盖优选导出。已有被旧版本缩减的文件将在下一次成功优选时更新。

“IP 结果”可按模式、地址族和结果版本筛选，协议与端口筛选位于筛选按钮的窗口中，允许任意有效端口。TXT、CSV、JSON 导出遵循相同筛选，下载全部匹配结果，不限于当前分页；筛选不会改写已保存的快照。JSON 保留原任务的时间、配置版本、候选总数与警告，`results` 为匹配的结果。

新快照记录当次排序指标、测试参数及筛选配置。结果页与 CSV 分别显示 TCP、首字节和总耗时；TXT 保持原 TCP 延迟格式和快照顺序。订阅默认继承快照排序，跨来源指标不同或旧快照未记录指标时，需要在订阅配置中明确选择排序规则；选择 TCP 可兼容旧快照。已发布版本记录来源任务、实际排序指标及订阅配置版本，修改当前优选参数不会改变历史结果的解释。节点名还支持 `{tcp}`、`{ttfb}`、`{total}`，`{latency}` 保持 TCP 含义。

勾选发布订阅后，各匹配订阅独立生成。IP 已保存但订阅未全部发布时显示“部分完成”，逐项列出成败；失败订阅保留原发布内容。`optimize --publish` 此时返回非零退出码并说明 IP 已保存。取消或服务中断会记录当时状态，不将未知发布结果视为成功。定时日志关联真实任务结果，区分执行中、部分完成、失败、取消、中断及忙碌跳过；超过任务历史上限的记录显示“记录已过期”。手动运行一次保留原定时时间，状态刷新不会覆盖编辑草稿。

### Linux 服务与旧数据迁移

Linux 安装器连接到可用 systemd 时自动注册并开启自启；`--start` 会立即启动托管服务，不加时等到下一次启动系统或用户会话。root 使用系统服务 `/etc/systemd/system/edgepick.service`；普通用户使用 `$XDG_CONFIG_HOME/systemd/user/edgepick.service`（默认 `~/.config/systemd/user/`）。普通用户服务默认随登录启动；需要无登录开机运行时由管理员配置 `loginctl enable-linger 用户名`，不会自动改变其他用户的会话策略。没有可用 systemd 时明确提示并保留普通后台方式；可用 `--no-systemd` 跳过自动注册。

网页“设置 → 系统服务”可开关自启，操作立即生效，不停止当前服务、不重置配置。root 开关为“开机自启”，用户服务为“登录自启”。终端菜单第 14 项和 `edgepick service enable|disable|status` 提供同一功能；`edgepick service install` 可为已有安装注册服务。`start/stop/restart` 对已注册的托管服务使用 systemd；日志可用 `journalctl -u edgepick` 或 `journalctl --user -u edgepick` 查看。自更新的助手通过独立 transient unit 运行，升级和失败回滚后仍由原 systemd 服务托管。

旧数据不会自动丢弃或静默覆盖。Linux 首次切换默认目录时，如检测到工作目录或旧程序旁的 `.cfip/config.json`，会要求先确认迁移。先用原数据目录停止旧服务，再复制迁移到新的默认目录：

```sh
edgepick --data-dir /旧路径/.cfip stop
edgepick data migrate --from /旧路径/.cfip
edgepick service install
edgepick start
```

迁移拒绝运行中的源目录、已存在的目标目录、路径重叠、符号链接和特殊文件；保留配置、Token、UUID、结果和已发布订阅，原目录保留为备份，不复制旧进程记录。也可继续显式使用 `--data-dir /旧路径/.cfip`。如果旧二进制还没有 `data migrate` 命令，可先以 `--no-systemd --data-dir /旧路径/.cfip` 安装新版，再执行以上步骤。已有非本程序创建的 `edgepick.service` 或使用另一套路径的服务不会被自动覆盖，应先手动检查其配置。

## 使用与更新

```sh
./bin/edgepick optimize --profile official --publish
./bin/edgepick optimize --profile relay
./bin/edgepick subscriptions generate official
./bin/edgepick subscriptions urls official
./bin/edgepick update check
./bin/edgepick update sources
./bin/edgepick update test --source gh-proxy
./bin/edgepick update install --version v0.1.0-rc.17 --source gh-proxy
./bin/edgepick stop
```

无参数在终端进入菜单。网页可管理来源、端口、定时计划、订阅、管理令牌和更新。`update` 默认跟随当前版本：候选版检查包含候选版的发行列表，稳定版仅检查稳定版；支持明确选择通道或版本，仅安装比当前版本新的版本。运行中的服务请使用更新器，重新运行安装器会要求先停止服务。Linux 自动注册可用的 systemd，其他平台暂不安装系统启动项；自定义数据目录必须始终保持一致。

优选页的“每地区保留数”默认 10，设为 0 不限制，设为 5 则每地区最多保留排序指标最低的 5 个端点。默认排序指标是平均 TCP 连接延迟，也可选择首字节耗时或请求总耗时。先排序、去重并应用地区上限，再取总保留数（默认 100），不会从同一地区补足名额；合格地区不足时结果可能少于 100。地区按 IP 结果中显示的中文 trace 地区分组，同城数据中心共用名额，“未知地区”也共用一个名额组。这是延迟排序，不是带宽测速。官方、中转、手动与定时优选共用此设置；旧配置缺少该字段时默认 10，显式保存的 0 会保留。只影响后续优选，不改变已有结果或订阅。

每个样本直连候选 IP 请求 `speed.cloudflare.com/cdn-cgi/trace`，分别记录 TCP 建连、TLS 握手、首字节和响应总耗时，并验证出口 IP 与数据中心代码。TCP 延迟只表示到候选 IP 的连接耗时，不等同于代理客户端请求目标网站的端到端延迟。优选不再访问 gstatic 204，也不执行 VLESS 隧道握手，因此单独优选无需配置 HOST 与 UUID；生成或发布订阅仍需要配置它们。旧配置中已停用的 `proxyMeanMs` 排序项按 TCP 延迟处理，自定义首字节或总耗时排序保持不变。为兼容旧版更新器，读取旧排序项时不改写配置文件；在网页或终端保存配置后才写入当前设置。旧版 v1 配置中的默认总保留数 50 仍会迁移到 100，已有 v2 配置中的自定义保留数不变。

终端菜单“13 优选保留设置”可修改，或使用 `./bin/edgepick config set optimization.perRegionLimit 5`；恢复不限制使用 `./bin/edgepick config set optimization.perRegionLimit 0`。

“程序更新”提供版本列表、中文发行说明和“下载源”窗口，并显示当前版本、目标版本、运行平台及对应安装包。版本信息始终通过 GitHub 直连获取，加速源仅用于发行包及 SHA-256 校验文件的下载。网页记忆当前浏览器选择的版本和下载源；首次默认 GitHub 直连。支持单项与批量测速，先直连获取所选版本元数据，再对当前平台发行包发出 HEAD 请求测响应延迟，不下载文件；每个源连同版本解析最多 10000ms，最多三个并发。网页安装明确使用选定来源，不自动切换。旧配置中的下载源不再生效，更新通道和检测间隔保存在当前数据目录的 `config.json`。

登录后自动检测新版本，页面可见期间默认每 24 小时检测一次，可在更新页改为 1、6、12、24、48 或 168 小时。发现新版时显示全局提醒和更新页入口，不自动安装或重启；隐藏页面、退出登录会停止前端检测，网络失败逐步退避。最近成功结果保存在当前浏览器，切页、刷新或暂时检测失败时仍显示上次结果和检测时间。缓存绑定访问地址、服务实例、运行版本、通道与版本选择，只供展示；安装前必须重新检查，检测失败、版本变化、结果过期或已有更新运行时禁止安装。

“日志”页独立显示程序更新、优选任务和定时任务最近执行结果。程序更新保留最近 50 条，可查看时间、前后版本、错误原文与结果 JSON，重启和下一次更新后仍保留。已结束任务的失败和回滚说明只在当次操作用吐司提醒，重新进入页面不重复弹出；历史目标和进度不常驻业务页面。恢复未完成、连接故障、配置错误仍会提示。日志刷新不会覆盖设置表单草稿。

网页版按当前页面的协议、IP 或域名及端口生成订阅链接，复制、二维码和客户端导入使用同一地址。普通 HTTP 页面或剪贴板权限被拒时会尝试兼容复制，仍不允许时打开并选中链接，不显示虚假的复制成功。终端默认使用本机服务地址，也可以用 `--base-url` 指定其他设备能访问的地址。

订阅地址、二维码和客户端导入在弹窗内显示；“订阅节点”窗口可筛选和查看当前发布的节点。默认节点名为 `{name}#{region}#{source}#{ip}#{latency}`，例如 `我的订阅#中国香港#official#192.0.2.1#12.34ms`。订阅配置可修改格式，支持 `{name}`、`{region}`、`{source}`、`{ip}`、`{latency}`、`{port}`、`{index}`；来源为 `official` 或 `relay`。升级自动迁移旧默认格式，自定义格式保持不变。新生成订阅的延迟使用平均 TCP 延迟，重名会自动加序号以保证客户端标签唯一；已发布的旧订阅快照保持不变，需重新生成才应用当前延迟。

IP 结果的中文地区来自 Cloudflare trace 数据中心代码映射，不代表候选 IP 的注册地址；无法识别时显示“未知地区”。升级或修改命名格式不会替换已发布订阅，需点击“从已保存 IP 生成”才应用新名称和节点元信息，原订阅密钥与链接不变。旧快照未记录的延迟、地区不会用当前测速结果冒充。

节点的 TLS 服务器名称（SNI）默认取 edgetunnel HOST。连接优选 IP 时，客户端用该域名进行 TLS 握手并验证证书。需要单独指定域名时，可展开设置页的“高级 TLS 设置”。

`/sub?token=订阅密钥` 根据客户端标识（User-Agent）自动选择格式，也可通过 `format=clash|singbox|v2ray|vless` 明确指定格式。普通旧版 Clash 不支持 VLESS，请使用 Mihomo/Clash Meta。所有格式在本机生成，不调用第三方订阅转换服务。

## 配置备份

从 rc.13 起提供配置备份。网页“备份管理”可创建并下载 ZIP、仅上传 ZIP、上传并恢复，或选择服务器列表中已有备份恢复。每个备份支持下载、恢复和删除，列表展示备份时间、大小、程序版本、订阅及计划数量。手机和电脑通过文件选择器上传本地压缩包；文件保存在当前数据目录的 `backups/`，Linux root 对应 `/var/lib/edgepick/backups/`。

最多保存 **5 个**备份。满额后拒绝创建和上传，请先删除旧备份；不会自动清理用户备份。备份包含主配置（HOST、UUID、来源与优选设置）、订阅设置及其密钥、定时计划，不包含管理 Token、会话、控制密钥、systemd 自启、优选结果、已发布节点和日志。压缩包包含敏感配置，不要公开分享或提交到 Git。

恢复需要确认，会替换上述配置和订阅密钥，保留当前登录、自启及已保存 IP；失败时回滚，进程中断后会在下次启动时处理恢复日志。优选、订阅生成或更新正在运行时拒绝恢复。定时计划会重算下一次执行时间，不补跑备份中的旧计划；修改的监听地址在手动重启后生效。恢复后请从已保存 IP 重新生成订阅，旧发布文件不会被删除，但不会当作备份生成的节点继续发布。

只接受 EdgePick 创建的 ZIP，单次上传上限 **8 MiB**，展开配置上限 **16 MiB**。程序不将上传文件解压到磁盘，会验证压缩数据、配置格式和内容，拒绝路径穿越、符号链接、额外文件和损坏压缩包。

终端菜单第 15 项和命令行共用相同管理接口：

```sh
edgepick backup list
edgepick backup create --output edgepick-backup.zip
edgepick backup upload edgepick-backup.zip
edgepick backup upload edgepick-backup.zip --restore --yes
edgepick backup download 备份ID --output another-backup.zip
edgepick backup restore 备份ID --yes
edgepick backup delete 备份ID --yes
```

## 历史数据清理

网页“存储管理”会扫描可清理的旧优选快照、旧订阅发布和历史更新临时文件，显示创建时间与文件大小。选择项目并确认后逐项删除；删除前服务会重新核对项目状态，已变成当前数据的项目会拒绝删除。扫描失败时不会显示部分结果供误删。

当前官方/中转快照、当前订阅发布、运行中的优选任务或更新以及 `backups/` 配置备份不会列入清理。更新目录之外的程序回滚副本也不由此功能处理。清理不可撤销；建议先通过“备份管理”下载重要配置备份。

命令行恢复和删除需要 `--yes`；下载写入新的 `0600` 文件，拒绝覆盖已有文件。自定义数据目录时照常添加 `--data-dir PATH`。`backup create` 不指定 `--output` 时只在服务器保存。

## 更新与卸载

更新脚本调用已安装程序的内置更新器，保留健康检查和失败回滚。新版通过已安装程序的 `data path` 获取环境默认目录，不要求从数据目录启动；自定义数据目录必须与服务一致。Linux/Termux 支持 sh/bash/dash/ash：

```sh
curl -fsSL https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/update.sh -o edgepick-update.sh
sh edgepick-update.sh --source direct
```

可加 `--version TAG` 指定目标版本、`--source gh-proxy` 临时使用下载加速源；参数顺序不限。版本信息仍通过 GitHub 直连获取。更新成功后保留原二进制的访问权限，不将系统安装的 `755` 权限改为 `700`。

前端“程序更新”显示发行包的实际已下载字节和总大小；无法获取总大小时显示不确定进度。下载达到 100% 后继续显示校验、替换和重启阶段，不代表更新成功。进入重启阶段后逐次请求后端，整体最多等待 10 秒；只有同一更新任务成功、实际运行版本匹配且服务就绪才刷新。失败或回滚用吐司显示实际原因，超时后可点击“重试连接”，离开更新页会取消轮询。更新器保留认证、配置和数据；回滚完成前核对旧程序、原配置及旧服务就绪状态，恢复未完成时阻止新的更新并保留恢复记录。

Windows PowerShell：

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/update.ps1 -OutFile edgepick-update.ps1
./edgepick-update.ps1 -DataDir "$PWD/.cfip" -Source direct
```

Windows 参数为 `-InstallDir`、`-DataDir`、`-Version`、`-Source`。也可直接执行 `edgepick.exe --data-dir PATH update install`。

卸载默认停止当前数据目录对应的服务，仅删除二进制，不删除配置、优选结果、日志或订阅数据：

```sh
curl -fsSL https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/uninstall.sh -o edgepick-uninstall.sh
sh edgepick-uninstall.sh
```

Windows PowerShell：

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/uninstall.ps1 -OutFile edgepick-uninstall.ps1
./edgepick-uninstall.ps1 -DataDir "$PWD/.cfip"
```

要同时删除数据，显式加 `--purge-data`（别名 `--purge`）或 `-PurgeData`。脚本会要求确认，非交互运行还需加 `--yes` / `-Yes`。清理目标必须包含普通文件 `config.json`，不能是文件系统根目录、用户主目录、符号链接或与程序的 `bin` 目录重叠的路径；解压目录下的 `.cfip/` 可以清理。Linux 卸载先停止、禁用并移除本程序创建的 systemd 单元，再删除二进制，默认保留数据。服务身份不匹配、停止失败或存在无法连接的实例记录时卸载会中止，不删除二进制。

更新/卸载脚本支持从解压目录、PATH 和系统默认安装目录查找程序；自定义位置可用 `--install-dir PREFIX` / `-InstallDir PREFIX` 指定，前缀不包含末尾的 `bin`。Windows 仅清理默认 EdgePick 专用目录的 PATH 项，不移除自定义共享目录；旧终端需重新打开。Linux/Termux 不修改 shell 启动文件。发行 ZIP 包含这些脚本，发行工作流也将它们作为独立附件发布，测试仍仅在本地执行。

## 从源码运行

需要 Go 1.26+、Node.js 22+ 和 npm。开发服务器：

```sh
npm ci --prefix web
npm --prefix web run build
go run ./cmd/edgepick serve
```

默认在 `0.0.0.0:19199` 提供管理页面，Linux 使用上述环境数据路径；本地开发需要隔离数据时显式加 `--data-dir "$PWD/.cfip"`。运行 `edgepick start` 可查看本机管理地址。优选需要可访问的 IP 来源及 Cloudflare trace；订阅发布另外需要用户自己的 HOST、UUID，项目不提供可用节点或凭据。

可用终端命令：`serve`、`start`、`stop`、`restart`、`status`、`data`、`service`、`optimize`、`results`、`subscriptions`、`schedule`、`update`、`config` 和 `auth reset`。具体参数见 `edgepick help`。

GitHub Actions 仅负责构建、八个平台打包和发行：推送 `v*` 标签会发布发行版，也可手动触发打包。所有测试在本地按开发环境执行，普通提交和拉取请求（PR）不运行工作流。Go 测试、前端类型检查、Playwright 浏览器测试、客户端配置校验及安装/更新冒烟脚本均保留在仓库；前端测试可运行 `npm --prefix web run test:e2e`，需先在本地安装可用的 Playwright 浏览器。

发布前在仓库根目录运行 `node scripts/check-version.mjs`，核对 VERSION、前端 package/lock 根版本、当前安装与更新示例及对应 changes 文件；历史发行说明不参与当前版本引用检查。检查器回归使用 `node --test scripts/check-version.test.mjs`，不在 Actions 添加测试任务。

固定版本配置校验覆盖 Mihomo 1.19.34 和 sing-box 1.14.7；Termux 已在 Android arm64 实际运行。Linux ARM、Windows arm64、root/Magisk/KernelSU 尚需对应设备验证，未验证的客户端不能宣称导入成功。发布前的 WebSocket 可达性检查只校验协议升级握手，不代表完整 VLESS 代理流量已验证。项目不提供 HOST、UUID 或可用节点。可执行文件当前未签名或公证。

## 参考

- [CFData-WEB](https://github.com/PoemMisty/CFData-WEB)：官方与非标 IP 优选流程。
- [Sub-Store](https://github.com/sub-store-org/Sub-Store)：客户端识别、格式转换与兼容性设计。
- [StyleKit Neumorphism](https://www.stylekit.top/zh/styles/neumorphism)：管理界面视觉方向。

参考不代表复用其代码；实际引入代码和资源时应记录来源与许可证。第三方组件、图标和许可证说明见 [第三方声明](THIRD_PARTY_NOTICES.md)。
