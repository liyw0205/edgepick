# EdgePick 使用说明

Cloudflare 官方与中转 IP 优选、订阅生成和跨平台管理工具。

当前为 **v0.1.1 正式版本源码**。安装、更新、卸载的常用命令直接见 [项目 README](../README.md)，本文提供详细配置和运行说明。发行包和校验文件由本地打包流程生成，见 [发行版下载](https://github.com/liyw0205/edgepick/releases)。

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
sh edgepick-install.sh --version v0.1.1 --start
edgepick --version
```

在 Windows PowerShell 中安装：

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/liyw0205/edgepick/main/scripts/install.ps1 -OutFile edgepick-install.ps1
./edgepick-install.ps1 -Version v0.1.1 -Start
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
./bin/edgepick update install --version v0.1.1 --source gh-proxy
./bin/edgepick stop
```

无参数在终端进入菜单。网页可管理来源、端口、定时计划、订阅、管理令牌和更新。`update` 默认跟随当前版本：候选版检查包含候选版的发行列表，稳定版仅检查稳定版；支持明确选择通道或版本，仅安装比当前版本新的版本。运行中的服务请使用更新器，重新运行安装器会要求先停止服务。Linux 自动注册可用的 systemd，其他平台暂不安装系统启动项；自定义数据目录必须始终保持一致。

### 网络配置下的候选历史

可在 `optimization.networkId` 中手动选择一个 `networks[].id`，为优化候选历史启用隔离；留空（默认）时不使用候选历史，旧配置行为不变。选择后历史按网络配置 ID 与优化 profile ID 分区，保留进程内最多 2048 个候选、最长 30 天；每轮约 20% 的候选可来自该分区。历史记录仅含候选地址、端口、协议和来源标识等候选元数据，不包含 UUID、密码或其他连接秘密。网络配置只是用户手动标签，不会检测、确认或绑定操作系统当前网络；更换网络配置后应重新运行优化，避免沿用旧网络下的历史候选。所有历史与新候选均重新执行本轮探测和质量筛选；启用下载测试时也重新执行下载检查，未通过当前检查的候选不会进入结果或订阅。

健康检查的订阅补位（`health.fallbackEnabled`）与重新优选（`health.reoptimizeEnabled`）默认关闭。启用后，仅在完成一次检查且可用率低于阈值、但仍有部分端点通过时执行：补位从已保存的候选池重新生成受影响的订阅，剔除本次检查失败的地址；重新优选启动一次新的优选任务。全部端点同时不可用时视为可能断网，不会自动补位或重新优选。两项操作完成只表示已触发，不代表线路已恢复，需重新检查确认。

设置页的“应用监听配置”会在保存监听 IP/端口后提供“重启并应用”。请求校验登录、CSRF 和已保存配置版本；确认响应发出后由独立助手启动同一数据目录的新实例。助手核对实际监听、实例、版本与就绪状态，启动失败恢复旧 IP/端口并增加配置版本，保留登录和其他设置。更新、恢复、清理或任务运行期间拒绝重启。systemd 托管时助手通过独立临时单元运行；其他平台沿用现有后台启动方式。

直接通过 IP 访问时提供新地址链接；配置了 `server.publicBaseUrl` 时使用该代理入口，其他域名或代理访问不会猜测新端口。跨地址需打开链接重连，原页面只在同源响应的任务 ID、新实例和实际监听一致时确认成功。75 秒内无法确认时可重新检查；恢复失败会保持维护状态并记录原因，应在本机检查 `restart/state.json` 和 `logs/server.log`。

优选页的“每地区保留数”默认 10，设为 0 不限制，设为 5 则每地区最多保留排名靠前的 5 个端点。默认排序指标是平均 TCP 连接延迟，也可选择首字节耗时或请求总耗时。先应用地区/延迟条件及可选下载测试，再排序、去重、应用地区上限，最后取总保留数（默认 100），不会从同一地区补足名额；合格地区不足时结果可能少于 100。地区按 IP 结果中显示的中文 trace 地区分组，同城数据中心共用名额，“未知地区”也共用一个名额组。下载通过者优先，同一档内按所选延迟指标排序，下载吞吐量单独展示。官方、中转、手动与定时优选共用保留设置；旧配置缺少每地区字段时默认 10，显式保存的 0 会保留。只影响后续优选，不改变已有结果或订阅。

“地区与延迟筛选”分别保存在 `profiles.official` 和 `profiles.relay`：`includeRegions`/`excludeRegions` 默认空数组，接受中文地区名或已知 colo，例如 `NRT` 和 `HND` 都表示日本东京；包含和排除不能冲突。未知机房统一选“未知地区”，拼错的代码会被拒绝。`maxLatencyMs` 默认 0 不限，非零时按当前所选 TCP/TTFB/总耗时指标过滤。结果页筛选与 TXT/CSV/JSON 导出使用同一套地区、指标、延迟、地址族、协议和端口条件。

结果页可勾选当前或历史快照中的端点后复测。每次最多 1000 个，只读取所选快照，不重新抓取来源、不重新随机抽样；地址族和端口必须符合当前已保存配置。新任务使用当前已保存的采样、质量和下载设置，保存 `originRunId`，原快照保持不变；取消或零合格结果不替换当前结果。复测成功产生的新快照只含此次选中的合格端点，不合并未选中的旧端点。CLI 示例：`./bin/edgepick retest --profile relay --run RUN_ID --endpoints 'https://192.0.2.1:443,https://[2001:db8::1]:443'`，可附加 `--publish`。终端菜单也提供筛选、复测和下载设置。

下载测试由 `optimization.download.enabled` 控制，默认关闭，不要求 HOST/UUID。启用时按所选延迟指标排序，各地区轮流选取，优先不同 IP/协议，再尝试备用端口；下载前不执行地区保留限额，也不会因最快地区或重复端口占满名额而丢掉其他地区。默认最多测 20 个候选、单并发、每端点 3000ms/16MiB、整个下载阶段 60 秒/256MiB；可在页面或 `config set optimization.download.FIELD VALUE` 修改。数字 0 在下载预算字段中表示采用上述默认值，不表示无限；最低吞吐 `minMiBps=0` 不设速度门槛。URL 留空使用内置 Cloudflare 文件，`builtinSizeMB` 提供 1、5、10、20、50、100 MB，默认 10 MB（`https://speed.cloudflare.com/__down?bytes=10000000`）。文件大小使用十进制 MB，正文预算使用 MiB；读取始终受端点和任务预算约束，选择大文件不会自动放宽预算。

内置源预检使用无 Range 的 1024 字节请求，不依赖原来可能被拒绝的 16 MiB 请求。候选下载遇到内置文件的 HTTP 403、404 或 5xx 时，在同一端点采样时限与共享流量预算内尝试一次 1 MB 文件；报告显示原状态码与回退大小，不将两次失败当作通过。自定义 URL 不自动回退，HTTP 429、TLS 错误和慢端点也不触发文件回退。网页响应、压缩响应和重定向均不视为测速文件。直连预检仅作诊断，普通失败仍会尝试按候选固定 IP 下载；上游 429、取消和阶段总预算耗尽仍会停止。

自定义 HTTP(S) 文件必须可由候选 CDN 端点提供。普通网站下载可达不代表能通过 Cloudflare 候选下载；例如 [samplelib 的分级测试文件](https://samplelib.com/zh/sample-files-by-size.html) 在本次受限检查中走源站，固定 Cloudflare 候选的 TLS 握手失败，因此不作为内置候选测速源。可以参考其大小档位，但不能将源站普通下载速度记为候选吞吐。

先按 URL 进行最多 1024 字节源预检，再固定候选 IP/端口连接；端点请求使用其 HTTP/HTTPS 协议，保留 URL 的 Host/SNI 和证书校验，不跟随重定向、不接受压缩正文。正文预算包含预检、成功和失败请求实际交给应用的字节；不包含 HTTP/TLS 头部及传输层缓冲，因此不是网卡流量的精确硬上限。吞吐量为实收 MiB 除以从请求开始到测量结束的秒数，包含连接和首字节等待；短文件可正常结束，完整记录字节及时间。连续三次端点限流会停止阶段。

`maxCandidates`（上限 2000）只限制下载抽样数，不限制最终保留数；`workers` 上限为 32。下载通过的端点优先，因抽样上限、流量预算、阶段时限或限流而未测完的端点作为后备，不计入下载通过数，也不填充虚假速度。明确下载失败或实测速率低于 `minMiBps` 的端点剔除。取消任务或剔除后没有可用端点时保留旧结果和旧订阅。

任务和快照保存预检、停止原因、每端点状态及 MiB/s；预检与端点明细还记录收到的 HTTP 状态码，未收到响应或旧记录不补填状态码。JSON 导出保留完整报告，CSV 导出保留端点吞吐指标，旧结果显示未测试。快照中的测速 URL 去掉查询参数。

下载阶段显示自己的完成数、当前端点、已读正文和耗时，不再复用已完成的延迟进度。`source unavailable; using validated cache` 表示候选来源使用有效缓存，是警告而非下载停止原因；应以下载报告中的实际状态与停止原因判断。

来源检查记录、下载测试记录和探测统计通过窗口查看，不在页面向下展开；日志详情中的统计也可打开独立窗口，关闭后返回原详情。

新优选在应用保留上限前，从下载通过和未测的合格端点中另外抽取最多 1000 个发布候选。订阅生成先检查候选的地址族、协议和 WS，再对有效节点按 IP 和协议组合去重，应用原任务的每地区限额与总保留数，最后应用订阅节点上限；WS 失败不占名额，其他端口和后续候选可补位。该候选池与当前快照一起保留/清理，不修改结果列表与导出，也不自动增加下载预算。旧快照没有候选池时仍使用原有结果，升级无法补回先前丢弃的候选。

下载前保存最多 2000 个经过延迟与质量验证的候选检查点，有效期为原探测完成后 24 小时。下载失败、取消或服务中断后，可在优选任务或日志详情点击“从下载阶段继续”，修改下载设置并重试；也可运行 `edgepick resume-download --profile official --run TASK_ID`，终端菜单第 20 项提供同一操作。续测不重新抓来源、抽样或探测，沿用原候选、地区筛选和排序参数，仅采用当前下载设置；新任务关联 `resumedFromJobId`，快照保留原 `probeFinishedAt`。每次重试独立计算预算与下载记录，所有所选候选重新下载，不复用旧吞吐，未测端点仍可作为后备。成功保存结果后移除本次检查点，未成功则保留旧结果。超过有效期需重新优选；检查点随最近 100 个任务保留，不包含下载 URL 或凭据，也不纳入配置备份。旧版本失败任务未保存检查点，升级不能补回。

每个样本直连候选 IP 请求 `speed.cloudflare.com/cdn-cgi/trace`，分别记录 TCP 建连、TLS 握手、首字节和响应总耗时，并验证出口 IP 与数据中心代码。TCP 延迟只表示到候选 IP 的连接耗时，不等同于代理客户端请求目标网站的端到端延迟。优选不再访问 gstatic 204，也不执行 VLESS 隧道握手，因此单独优选无需配置 HOST 与 UUID；生成或发布订阅仍需要配置它们。旧配置中已停用的 `proxyMeanMs` 排序项按 TCP 延迟处理，自定义首字节或总耗时排序保持不变。为兼容旧版更新器，读取旧排序项时不改写配置文件；在网页或终端保存配置后才写入当前设置。旧版 v1 配置中的默认总保留数 50 仍会迁移到 100，已有 v2 配置中的自定义保留数不变。

终端菜单“13 优选保留设置”可修改，或使用 `./bin/edgepick config set optimization.perRegionLimit 5`；恢复不限制使用 `./bin/edgepick config set optimization.perRegionLimit 0`。

来源管理、任务和结果详情提供来源检查记录：最近检查时间、内容抓取时间、内容验证时间、上游声明时间、缓存使用情况及候选/无效条目数量。HTTP 304 只更新验证时间，不把旧内容的抓取时间变成现在；上游声明时间也不等于本机探测时间。来源修改后不会继承旧 URL 的检查记录，URL 编辑未保存时隐藏旧报告并禁用刷新。

优选高级参数中的“来源缓存最大年龄”对应 `optimization.sourceCacheMaxAgeHours`，单位为小时，默认 0 表示不限制，范围 0 至 87600。可运行 `./bin/edgepick config set optimization.sourceCacheMaxAgeHours 24`。来源网络故障或响应损坏时，只有同 URL、可解析且符合年龄策略的缓存可回退；在线 304 仍可验证旧内容。合法内容经地址族/端口筛选后无匹配时不使用旧缓存掩盖结果；取消也不使用缓存继续执行。超过年龄或报告保存失败会明确报告失败，旧优选结果保持不变。

任务、结果快照及 JSON 导出记录阶段计数和探测分类，区分连接、TLS、HTTP、trace、超时与取消。端点最终通过时，其失败样本仍计入请求失败统计；请求样本数与端点数不是同一口径。失败端点示例最多 8 项，每来源统计最多 32 项；报告不包含请求 URL、UUID、订阅密钥、证书或响应正文。旧任务/快照没有这些字段时不补造历史记录。

订阅配置支持“最低有效节点数”(`minimumNodes`) 和“结果最大年龄”(`maxResultAgeHours`)，默认均为 0，分别表示不增加最低数量门槛和不限制年龄。最低节点数不能超过保留节点数；年龄按每个所选 profile 的快照完成时间检查，启用策略后缺少时间的旧快照也会被拒绝。WS 校验完成后再次核对年龄，且在筛选、WS 校验、按 IP 和协议组合去重和数量限制之后检查最低节点数。门槛不满足时保留已发布的文件和订阅链接。

“发布前校验 HOST WebSocket”默认关闭。开启后，优选结束自动发布时始终按排名分批重新握手，凑够节点后不再开启下一批。手动“从已保存 IP 生成”可复用相同 IP、端口、协议、HOST、有效 SNI、WS 路径和 UUID 的结果。成功缓存 10 分钟、失败缓存 1 分钟，内存最多保留 2048 条，配置修订号变化或服务重启后失效。握手只验证 WebSocket 升级，不证明 UUID 认证或完整代理链路可用。

缓存期间网络状态可能变化。需要实时检查时，点击“重新校验并发布”，或运行 `edgepick subscriptions generate ID --force-verify`。强制选项仅对本次生效，即使默认校验关闭也会执行握手；校验后节点数未达到发布门槛时保留上一版。

“已发布版本检查”从当前出版物读取实际候选、筛除、WS 通过/尝试、缓存命中数和节点数量，刷新页面后仍可查看；“本次发布检查”显示当前操作的成功或失败报告，切订阅或刷新页面后清除。WS 通过/尝试和命中缓存均计入校验数量，探测统计只记录实际网络握手。优选任务触发的逐订阅发布报告同时保存在任务历史中。配置备份保留三项质量策略，但不包含探测报告、发布内容或内存中的 WS 缓存。

“程序更新”提供版本列表、中文发行说明和“下载源”窗口，并显示当前版本、目标版本、运行平台及对应安装包。版本信息始终通过 GitHub 直连获取，加速源仅用于发行包及 SHA-256 校验文件的下载。网页记忆当前浏览器选择的版本和下载源；首次默认 GitHub 直连。支持单项与批量测速，先直连获取所选版本元数据，再对当前平台发行包发出 HEAD 请求测响应延迟，不下载文件；每个源连同版本解析最多 10000ms，最多三个并发。网页安装明确使用选定来源，不自动切换。旧配置中的下载源不再生效，更新通道和检测间隔保存在当前数据目录的 `config.json`。

登录后自动检测新版本，页面可见期间默认每 24 小时检测一次，可在更新页改为 1、6、12、24、48 或 168 小时。发现新版时显示全局提醒和更新页入口，不自动安装或重启；隐藏页面、退出登录会停止前端检测，网络失败逐步退避。最近成功结果保存在当前浏览器，切页、刷新或暂时检测失败时仍显示上次结果和检测时间。缓存绑定访问地址、服务实例、运行版本、通道与版本选择，只供展示；安装前必须重新检查，检测失败、版本变化、结果过期或已有更新运行时禁止安装。

rc.25 起，更新器的元数据、源响应头测试、校验文件和发行包请求统一使用 HTTP/1.1，避免部分对端的 HTTP/2 流重置；不影响优选或节点下载测速。旧版遇到 `stream error ... INTERNAL_ERROR` 时，应先选择可用加速源下载新版。源测试只检查响应头，不保证完整下载；HTTPS 证书、重定向白名单、SHA-256、二进制预检及原更新失败回滚规则均不放宽。

“日志”页独立显示程序更新、优选任务和定时任务最近执行结果。程序更新保留最近 50 条，可查看时间、前后版本、错误原文与结果 JSON，重启和下一次更新后仍保留。已结束任务的失败和回滚说明只在当次操作用吐司提醒，重新进入页面不重复弹出；历史目标和进度不常驻业务页面。恢复未完成、连接故障、配置错误仍会提示。日志刷新不会覆盖设置表单草稿。

网页版按当前页面的协议、IP 或域名及端口生成订阅链接，复制、二维码和客户端导入使用同一地址。复制先在点击事件中尝试兼容方式，失败才使用浏览器剪贴板 API；API 超过 2 秒无响应或被拒时打开并选中链接，不一直等待或显示虚假的复制成功。终端默认使用本机服务地址，也可以用 `--base-url` 指定其他设备能访问的地址。

v2rayNG 使用 `v2rayng://install-sub?url=...#订阅名称` 请求导入，通过真实链接触发客户端。打开应用不代表已完成导入；在“订阅设置”检查记录，再更新订阅拉取节点。同一完整 URL 通常不重复新增。手动使用复制的 V2Ray Base64 URL 时，应在“订阅设置”添加 URL，而不是把 URL 当作节点配置从剪贴板导入。项目不会为重复导入轮换密钥或给 URL 添加随机参数；实际 APP 导入需要对应设备验收。

### Android 客户端导入

| 客户端 | 复制及导入的格式 | 导入协议 |
| --- | --- | --- |
| [v2rayNG](https://github.com/2dust/v2rayNG) | V2Ray Base64 | `v2rayng://install-sub?url={url}#{name}` |
| [FlClash](https://github.com/chen08209/FlClash) | Mihomo YAML | `flclash://install-config?url={url}` |
| [Clash Meta for Android](https://github.com/MetaCubeX/ClashMetaForAndroid) | Mihomo YAML | `clashmeta://install-config?url={url}&name={name}` |
| [NekoBox for Android](https://github.com/Matsuridayo/NekoBoxForAndroid) | V2Ray Base64 | `sn://subscription?url={url}&name={name}` |

`{url}` 和 `{name}` 分别完整编码，保留订阅密钥、额外查询参数及中文名称；不通过第三方转换、不改变原订阅 URL。FlClash 使用专属协议减少多个 Clash 应用争抢默认入口，其导入处理器只读取 URL，订阅名称按客户端实际结果处理。Clash Meta 的 `clashmeta` 和 NekoBox 的 `sn` 仍可能被其他已安装应用注册，出现选择窗口时选目标应用。没有安装或浏览器拦截时，可复制该客户端对应格式的链接，手动添加远程订阅。

新增协议核对 FlClash v0.9.5、Clash Meta for Android v2.11.37、NekoBox 1.4.2 的 Android Manifest 和处理器，不等于 GUI APP 已验收。NekoBox 只对应上述 Matsuridayo 上游 GitHub 发行版，不采用搜索中的 fork；其上游 README 说明 Google Play 版本自 2024 年 5 月起被第三方控制、非开源，不能用本兼容说明替代该版本的验证。原 sing-box、Mihomo、v2rayN、Shadowrocket、Hiddify 入口保留，尚未核实导入协议的客户端只提供复制链接，不显示虚假的导入按钮。

订阅地址、二维码和客户端导入在弹窗内显示；“订阅节点”窗口可筛选和查看当前发布的节点。默认节点名为 `{name}#{region}#{source}#{ip}#{latency}`，例如 `我的订阅#中国香港#official#192.0.2.1#12.34ms`。订阅配置可修改格式，支持 `{name}`、`{region}`、`{source}`、`{ip}`、`{latency}`、`{port}`、`{index}`；来源为 `official` 或 `relay`。升级自动迁移旧默认格式，自定义格式保持不变。新生成订阅的延迟使用平均 TCP 延迟，重名会自动加序号以保证客户端标签唯一；已发布的旧订阅快照保持不变，需重新生成才应用当前延迟。

IP 结果的中文地区来自 Cloudflare trace 数据中心代码映射，不代表候选 IP 的注册地址；无法识别时显示“未知地区”。升级或修改命名格式不会替换已发布订阅，需点击“从已保存 IP 生成”才应用新名称和节点元信息，原订阅密钥与链接不变。旧快照未记录的延迟、地区不会用当前测速结果冒充。

节点的 TLS 服务器名称（SNI）默认取 edgetunnel HOST。连接优选 IP 时，客户端用该域名进行 TLS 握手并验证证书。需要单独指定域名时，可展开设置页的“高级 TLS 设置”。

`/sub?token=订阅密钥` 根据客户端标识（User-Agent）自动选择格式，也可通过 `format=clash|singbox|v2ray|vless` 明确指定格式。普通旧版 Clash 不支持 VLESS，请使用 Mihomo/Clash Meta。所有格式在本机生成，不调用第三方订阅转换服务。

## 出口风险检测

结果页可选择最多 20 个端点，在“出口风险检测”窗口启动独立任务。使用 sing-box 1.14.7 的固定 VLESS + WS 出站，通过公开 `https://my.ippure.com/v1/info` 查询真实出口；仅作注释，不改变优选排名、当前结果或订阅。评分越高风险越高，缺失评分和 IPv6 显示未知，不换算成纯净百分比。

首期支持 Linux/Android，需自行安装并校验官方 sing-box 1.14.7，将其放在服务的 PATH 中或设置 `EDGEPICK_SINGBOX=/absolute/path/sing-box` 后启动服务。不会自动下载执行核心。核心临时配置仅当前用户可读，加载后删除；保持节点及提供方 TLS 校验，不接受任意目标 URL，不使用环境代理，也不提供 direct 回退。Linux/Android 下服务异常退出时核心跟随退出。

单并发、每项 10 秒、请求间隔 1 秒、整任务 300 秒、正文最多 64 KiB。每个端点都实际请求 API 核验出口，确认出口相同后才复用 6 小时评分缓存；首期缓存不减少出口核验请求。遇到 429 停止任务并遵守 Retry-After。保留最近 20 个任务和最多 200 条评分缓存；失败不删除旧成功记录。服务中断后可续测未完成项，已完成项不重复测试；原结果版本、HOST/UUID/path/SNI 或当前端口配置不一致时拒绝续测。凭据不写入任务记录或核心日志。

CLI：`edgepick exit-risk start --profile official --run RUN_ID --endpoints 'https://192.0.2.1:443'`；查看 `edgepick exit-risk status`，取消 `edgepick exit-risk cancel`，恢复 `edgepick exit-risk resume --profile official --run RUN_ID --task TASK_ID`。公开 API 非任意 IP 批量风险接口，批量由本地受限任务实现。

## 配置备份

从 rc.13 起提供配置备份。网页“备份管理”可创建并下载 ZIP、仅上传 ZIP、上传并恢复，或选择服务器列表中已有备份恢复。每个备份支持下载、恢复和删除，列表展示备份时间、大小、程序版本、订阅及计划数量。手机和电脑通过文件选择器上传本地压缩包；文件保存在当前数据目录的 `backups/`，Linux root 对应 `/var/lib/edgepick/backups/`。

最多保存 **5 个**备份。满额后拒绝创建和上传，请先删除旧备份；不会自动清理用户备份。备份包含主配置（HOST、UUID、来源与优选设置）、订阅设置及其密钥、定时计划，不包含管理 Token、会话、控制密钥、systemd 自启、优选结果、已发布节点和日志。压缩包包含敏感配置，不要公开分享或提交到 Git。

恢复需要确认，会替换上述配置和订阅密钥，保留当前登录、自启及已保存 IP；失败时回滚，进程中断后会在下次启动时处理恢复日志。优选、订阅生成或更新正在运行时拒绝恢复。定时计划会重算下一次执行时间，不补跑备份中的旧计划；修改的监听地址可在设置页重启应用，也可使用 CLI 重启。恢复后请从已保存 IP 重新生成订阅，旧发布文件不会被删除，但不会当作备份生成的节点继续发布。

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

工作区新增自动保留，默认关闭。每个 profile 额外保留最新 10 个可清理历史快照，每个订阅额外保留最新 10 个可清理历史发布；只有超过数量且至少 30 天的历史才可删除。已结束更新临时目录至少保留 7 天；不再属于任何当前来源身份的缓存和报告至少保留 30 天。当前发布引用的历史快照、被保留复测快照引用的源快照也受保护。父快照可在引用它的历史被清理后的下一轮再进入候选。

参数位于 `retention`，0 使用默认值，不代表无限或清空。网页保存策略后可预览候选并确认清理；执行时核对同一配置版本、候选 ID、大小与时间，预览失效会拒绝操作。后台每分钟检查是否到期，每小时最多执行一轮；忙碌时跳过。运行结果保存在 `state/retention.json`。清理持有共享维护协调器的独占许可，任务、订阅生成、来源刷新、配置恢复、更新及重启不能与删除重叠。

设置页的“端点健康”只检查当前快照中的有限端点，不抓来源、不下载文件、不更新结果指针或发布订阅，也不因失败触发全量优选。手动检查使用已保存配置；周期检查默认关闭，启用后默认每 30 分钟、每个 profile 最多 10 个端点、单样本、最多 2 并发、整体 30 秒；端点上限 50，整体上限 120 秒。摘要保留原 runId、可用/失败/取消/未完成数量、有界探测诊断、上次全部可用时间，并写入 `state/health.json`。界面取消和服务关闭都能停止检查。

终端菜单第 19 项或 CLI 共用后端接口：

```sh
edgepick maintenance preview
edgepick maintenance apply --yes
edgepick maintenance health --profile official
edgepick maintenance status
edgepick maintenance cancel
edgepick config set retention.enabled true
edgepick config set health.enabled true
```

## 客户端验证

`scripts/check-clients.sh` 固定 Mihomo v1.19.34、sing-box 1.14.7 及下载校验和，支持 Linux amd64/arm64、Android arm64，也可通过 `--mihomo` / `--singbox` 指定已有二进制。`--traffic` 使用本地成熟 sing-box 服务端，覆盖 IPv4/IPv6、VLESS + WS 明文/TLS、HTTP/HTTPS 目标，并要求停止隧道后请求失败。TLS 使用本地 CA 且保持证书校验，不依赖公网目标。

Android 普通 Termux 进程无法使用 sing-box 的接口监视器，测试配置将 `auto_detect_interface` 设为 false；该调整不会修改导出的订阅。此证据只涵盖本地 mixed 代理。固定 sing-box 版本将 WS `path` 中的 `?` 当作路径字符编码，而 Mihomo 按查询串发送；fixture 分别校验服务端接受的路径。依赖查询串路由的服务端仍需目标环境验证，不能把两者视为相同的 HTTP Request-URI。

当前验证层级：结构化编码、固定核心配置检查、本地核心流量；实际 GUI APP 导入和 TUN 模式未验收。核心通路通过不代表 FlClash、v2rayNG、SFA 或其他 APP 已完成导入测试。

命令行恢复和删除需要 `--yes`；下载写入新的 `0600` 文件，拒绝覆盖已有文件。自定义数据目录时照常添加 `--data-dir PATH`。`backup create` 不指定 `--output` 时只在服务器保存。

## 更新与卸载

更新脚本调用已安装程序的内置更新器，保留健康检查和失败回滚。新版通过已安装程序的 `data path` 获取环境默认目录；Linux 默认目录不依赖工作目录，Termux/macOS 默认仍为当前工作目录的 `.cfip/`，需要从原启动目录运行或显式传入原 `--data-dir PATH`。自定义数据目录必须与服务一致。Linux/macOS/Termux 支持 sh/bash/dash/ash：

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

POSIX 更新/卸载脚本优先使用显式 `--install-dir PREFIX`，其次 `EDGEPICK_BIN`；自动查找依次为解压包的 `../bin/edgepick`、脚本同目录的 `bin/edgepick` / `edgepick`、当前目录的 `bin/edgepick` / `edgepick`、PATH、`$PREFIX/bin/edgepick`、`$HOME/.local/bin/edgepick`、旧版 `$HOME/bin/edgepick`、`/usr/local/bin/edgepick`。仅检查这些固定位置，不递归扫描或静默重装。自定义位置可用 `--install-dir PREFIX` / `-InstallDir PREFIX` 指定，前缀不包含末尾的 `bin`；多套安装需指定目标，数据目录也保持原路径。Windows 仅清理默认 EdgePick 专用目录的 PATH 项，不移除自定义共享目录；旧终端需重新打开。Linux/Termux 不修改 shell 启动文件。发行 ZIP 包含这些脚本，发行工作流也将它们作为独立附件发布，测试仍仅在本地执行。

## 从源码运行

需要 Go 1.26+、Node.js 22+ 和 npm。开发服务器：

```sh
npm ci --prefix web
npm --prefix web run build
go run ./cmd/edgepick serve
```

默认在 `127.0.0.1:19199` 提供仅本机可访问的管理页面。设置页可切换到 `0.0.0.0` 以允许局域网或全局访问；切换前请确认防火墙和登录令牌。Linux 使用上述环境数据路径；本地开发需要隔离数据时显式加 `--data-dir "$PWD/.cfip"`。运行 `edgepick start` 可查看本机管理地址。优选需要可访问的 IP 来源及 Cloudflare trace；订阅发布另外需要用户自己的 HOST、UUID，项目不提供可用节点或凭据。

可用终端命令：`serve`、`start`、`stop`、`restart`、`status`、`data`、`service`、`optimize`、`results`、`subscriptions`、`schedule`、`update`、`config` 和 `auth reset`。具体参数见 `edgepick help`。

GitHub Actions 仅负责构建、八个平台打包和发行：推送 `v*` 标签会发布发行版，也可手动触发打包。所有测试在本地按开发环境执行，普通提交和拉取请求（PR）不运行工作流。Go 测试、前端类型检查、Playwright 浏览器测试、客户端配置校验及安装/更新冒烟脚本均保留在仓库；前端测试可运行 `npm --prefix web run test:e2e`，需先在本地安装可用的 Playwright 浏览器。

发布前在仓库根目录运行 `node scripts/check-version.mjs`，核对 VERSION、前端 package/lock 根版本、当前安装与更新示例及对应 changes 文件；历史发行说明不参与当前版本引用检查。检查器回归使用 `node --test scripts/check-version.test.mjs`，不在 Actions 添加测试任务。

固定版本配置校验覆盖 Mihomo 1.19.34 和 sing-box 1.14.7；Termux 已在 Android arm64 实际运行。Linux ARM、Windows arm64、root/Magisk/KernelSU 尚需对应设备验证，未验证的客户端不能宣称导入成功。发布前的 WebSocket 可达性检查只校验协议升级握手，不代表完整 VLESS 代理流量已验证。项目不提供 HOST、UUID 或可用节点。可执行文件当前未签名或公证。

## 参考

- [CFData-WEB](https://github.com/PoemMisty/CFData-WEB)：官方与非标 IP 优选流程。
- [Sub-Store](https://github.com/sub-store-org/Sub-Store)：客户端识别、格式转换与兼容性设计。
- [StyleKit Neumorphism](https://www.stylekit.top/zh/styles/neumorphism)：管理界面视觉方向。

参考不代表复用其代码；实际引入代码和资源时应记录来源与许可证。第三方组件、图标和许可证说明见 [第三方声明](THIRD_PARTY_NOTICES.md)。
