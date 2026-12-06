# EdgePick

Cloudflare 官方与中转 IP 优选、订阅生成和跨平台管理工具。

当前版本：**v0.1.0-rc.14 候选版**。

- Go 单文件程序，提供手机与电脑网页管理界面和彩色终端菜单。
- 默认监听端口 **19199**；Linux root 数据目录为 `/var/lib/edgepick`，普通用户为 `~/.local/share/edgepick`（支持 `XDG_DATA_HOME`）。其他平台暂保留工作目录的 `.cfip/`。
- Linux 安装器自动注册 systemd 服务，网页可开关自启；没有可用 systemd 时保留原后台运行方式。
- 默认优选 IPv4、HTTPS 443/8443，支持 IPv6 和其他 HTTP/HTTPS 端口。
- 使用 Cloudflare trace 校验与平均 TCP 延迟优选，默认保留 100 个，每地区最多 10 个。
- 支持 V2Ray、Mihomo/Clash Meta、sing-box 订阅和自动格式接口 `/sub`。
- 配置备份支持 ZIP 下载、上传、恢复与删除，最多保存 5 个，网页与终端均可管理。

## 说明文档

- [安装、配置、优选、订阅、备份与更新](docs/README.md)
- [第三方组件与许可证声明](docs/THIRD_PARTY_NOTICES.md)
- [发行版下载](https://github.com/liyw0205/edgepick/releases)
- [版本更新日志](changes/)

公开使用说明位于 `docs/` 并纳入 Git。开发方案和内部验收记录位于本地 `doc/`，不提交、不推送，也不打入发行包。
