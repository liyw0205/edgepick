# 第三方声明

EdgePick 为独立实现。CFData-WEB 和 Sub-Store 仅作为功能行为的参考，本项目不包含这两个项目的应用源代码。

更新检测缓存及重启轮询参考并改编自同作者 MIT 项目 CFPanel（728a46d、bb37e0a）。版权与许可原文保存在 `licenses/CFPanel-MIT.txt`，并随发行包提供；其余功能沿用 EdgePick 架构。

运行时依赖的版本及校验信息记录在 `go.sum` 和 `web/package-lock.json` 中：

| 组件 | 许可证 | 来源 |
| --- | --- | --- |
| Go 标准库 / x/crypto / x/sys / x/term / x/mod | BSD-3-Clause | https://go.dev/ |
| gofrs/flock | BSD-3-Clause | https://github.com/gofrs/flock |
| robfig/cron | MIT | https://github.com/robfig/cron |
| go-yaml | MIT 和 Apache-2.0 | https://github.com/yaml/go-yaml |
| Vue | MIT | https://github.com/vuejs/core |
| Lucide | ISC | https://lucide.dev/ |
| node-qrcode | MIT | https://github.com/soldair/node-qrcode |

客户端入口目前使用随程序提供的 Lucide 通用设备图标，并显示客户端名称，不分发客户端商标图形或标志。二维码在本机生成。发行包的许可证目录中包含依赖许可证的完整原文。

构建和测试依赖包括 Vite（MIT）、TypeScript（Apache-2.0）、Vue TSC（MIT）、Playwright（Apache-2.0）及其间接依赖。各组件遵循其上游许可证；许可证原文不做翻译或改写。

出口风险检测通过外部可选 sing-box 1.14.7 进程执行代理协议。sing-box 由 SagerNet 发布，采用 GPL-3.0-or-later，来源为 https://github.com/SagerNet/sing-box；EdgePick 发行包不包含该核心或其源代码，用户自行安装并遵守上游许可。IPPure 为外部公开 API 服务，EdgePick 不包含其网页应用代码。
