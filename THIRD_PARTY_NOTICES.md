# Third-Party Notices

EdgePick is independently implemented. Reference projects CFData-WEB and
Sub-Store inform behavior; their application source is not included.

Runtime dependencies are pinned by `go.sum` and `web/package-lock.json`:

| Component | License | Source |
| --- | --- | --- |
| Go standard library / x/crypto / x/sys / x/term / x/mod | BSD-3-Clause | https://go.dev/ |
| gofrs/flock | BSD-3-Clause | https://github.com/gofrs/flock |
| robfig/cron | MIT | https://github.com/robfig/cron |
| go-yaml | MIT and Apache-2.0 | https://github.com/yaml/go-yaml |
| Vue | MIT | https://github.com/vuejs/core |
| Lucide | ISC | https://lucide.dev/ |
| node-qrcode | MIT | https://github.com/soldair/node-qrcode |

Client entries currently use Lucide's generic local device icons with client
names. No client trademarks or logos are redistributed. QR codes are generated
locally. Full dependency license texts are included in release license bundles.

Build/test dependencies include Vite (MIT), TypeScript (Apache-2.0), Vue TSC
(MIT), Playwright (Apache-2.0), and their transitive dependencies. Their upstream
licenses apply to their respective components.
