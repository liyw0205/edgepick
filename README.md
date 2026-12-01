# EdgePick

Cloudflare 官方与中转 IP 优选、订阅生成和跨平台管理工具。

当前处于设计阶段，仓库已建立，应用与安装器尚未发布。以下为开发目标。

- Go 单文件程序，内嵌响应式 Web 管理界面，同时提供彩色终端菜单。
- 默认端口 **19199**，可配置；运行数据保存在工作目录的 `.cfip/`。
- 官方优选与中转优选，默认 IPv4、HTTPS 443/8443，可选择 IPv6 与其他 HTTP/HTTPS 端口。
- 并发测延迟、去重、默认保存前 50；支持手动优选和定时优选。
- VLESS + WebSocket 订阅，支持 V2Ray、Mihomo/Clash Meta、sing-box；`/sub` 自动选择格式。
- 首次设置管理 Token，订阅使用独立密钥；支持客户端导入和复制链接。
- Linux、Android/Termux、Windows 和 macOS 的发布包、一键安装与菜单更新。

本地开发方案存放在 `docs/`，按项目约定排除在 Git、GitHub 和发布包之外。

## 参考

- [CFData-WEB](https://github.com/PoemMisty/CFData-WEB)：官方与非标 IP 优选流程。
- [Sub-Store](https://github.com/sub-store-org/Sub-Store)：客户端识别、格式转换与兼容性设计。
- [StyleKit Neumorphism](https://www.stylekit.top/zh/styles/neumorphism)：管理界面视觉方向。

参考不代表复用其代码；实际引入代码和资源时应记录来源与许可证。
