# EdgePick

Cloudflare 官方与中转 IP 优选、订阅生成和跨平台管理工具。

当前处于早期开发阶段，尚无正式 Release 或一键安装包。仓库源码持续开发中。

- Go 单文件程序，内嵌响应式 Web 管理界面，同时提供彩色终端菜单。
- 默认端口 **19199**，可配置；运行数据保存在工作目录的 `.cfip/`。
- 官方优选与中转优选，默认 IPv4、HTTPS 443/8443，可选择 IPv6 与其他 HTTP/HTTPS 端口。
- 并发测延迟、去重、默认保存前 50；支持手动优选和定时优选。
- VLESS + WebSocket 订阅，支持 V2Ray、Mihomo/Clash Meta、sing-box；`/sub` 自动选择格式。
- 首次设置管理 Token，订阅使用独立密钥；支持客户端导入和复制链接。
- 目标运行平台为 Linux、Android/Termux、Windows 和 macOS；各平台发行包、安装器与更新器尚未发布。

## 从源码运行

需要 Go 1.26+、Node.js 22+ 和 npm。开发服务器：

```sh
npm ci --prefix web
npm --prefix web run build
go run ./cmd/edgepick
```

默认在 `0.0.0.0:19199` 提供管理页面，数据写入当前目录 `.cfip/`。首次启动的 Bootstrap Code 会打印在终端；后台运行时可用 `edgepick start` 查看初始化码。当前测速和订阅发布需要有效的网络来源及用户自己的 HOST、UUID；项目不提供可用节点或凭据。

可用终端命令：`serve`、`start`、`stop`、`restart`、`status`、`optimize`、`results`、`subscriptions`、`schedule`、`config` 和 `auth reset`。具体参数见 `edgepick help`。

当前没有已验证的平台 Release、安装器或自更新功能。跨平台构建结果不等于对应设备的运行验证。

## 参考

- [CFData-WEB](https://github.com/PoemMisty/CFData-WEB)：官方与非标 IP 优选流程。
- [Sub-Store](https://github.com/sub-store-org/Sub-Store)：客户端识别、格式转换与兼容性设计。
- [StyleKit Neumorphism](https://www.stylekit.top/zh/styles/neumorphism)：管理界面视觉方向。

参考不代表复用其代码；实际引入代码和资源时应记录来源与许可证。
