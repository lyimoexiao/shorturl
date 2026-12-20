# ShortURL Agent 开发指南

本文件是 Coding Agent 进入仓库后的第一入口。开始修改前，按顺序阅读：

1. [开发文档](docs/development.md)：当前架构、数据模型、运行流程与功能边界。
2. [项目规范](docs/code-standards.md)：代码、Element Plus 页面、交互、构建与提交流程规范。
3. [插件生态与 ABI](docs/plugin-roadmap.md)：当前插件 ABI、宿主安全边界、官方插件与后续路线；其中“后续路线”章节不代表当前已实现能力。
4. 与任务直接相关的源码与配置，不要只读文档后猜测实现。

如果改动改变了接口、状态流转、权限、数据模型或用户可见行为，必须在同一次变更中同步更新文档。

## 项目基线

- 后端：Go 1.26、chi、GORM、SQLite（WAL）、进程内 TTL 缓存、MaxMind GeoIP（支持 GeoLite2-City + GeoCN + GeoLite2-ASN 合并库）、Extism/Wazero WASM 插件运行时、WebAuthn（`github.com/go-webauthn/webauthn`）。
- Go 模块路径：`github.com/lyimoexiao/shorturl`。
- 前端：Vue 3、TypeScript、Vite、Element Plus、Pinia、Vue Router、Axios、ECharts；包管理使用 pnpm 10.34.10（`web/pnpm-lock.yaml`）。
- 管理后台入口：`/admin/`；API 前缀：`/api`；短链跳转：`/{code}`。
- 默认存储：`data/shorturl.db`（含运行时 `settings` 表）；默认缓存：进程内 TTL + LRU 缓存。
- 前端 Lint：`@antfu/eslint-config`；后端格式与检查：`gofmt`、`go vet`、`go test`。
- 许可证：MIT + NO CLAUDE License (MITNC-1.0)，SPDX 标识 `LicenseRef-MITNC-1.0`，见 `LICENSE`。
- 远端：`origin`，分支：`main`。
- 默认 Docker 镜像在构建期合并 GeoLite2-City（P3TERX `2026.12.16`）、GeoCN（`v26.4.19`）与 GeoLite2-ASN（P3TERX `2026.12.16`），中国大陆优先使用 GeoCN 并可精确到区县，同时提供 ASN、网络组织与 GeoCN 运营商；合并库只打包进 Docker 镜像，不提交 Git 或 Release 压缩包。
- CI 位于 `.github/workflows/ci.yml`，推送 `v*` tag 触发 `.github/workflows/release.yml`，发布 GitHub Release（Linux/macOS `.tar.gz` 与 Windows `.zip`）并推送 `ghcr.io/lyimoexiao/shorturl` 多架构镜像。当前主仓库版本：`v0.0.3`。
- 官方插件仓库（已实现）：`https://github.com/lyimoexiao/shorturl-plugins`；包含 `official.openlist`、`official.custom-pages`、`official.challenge`、`official.interstitial`、`official.public-links`、`official.multidomain` 六个官方插件。插件模块使用 Go 1.24 构建 WASM（`//go:wasmexport`）；插件仓库 CI 对六个插件执行格式、vet、单测、WASM 构建与打包，推送 `v*` tag 时将全部插件 ZIP 发布到 GitHub Release。

## 不可擅自改变的产品决策

以下约束来自已有需求和多次界面反馈，没有用户明确要求时不得改回去：

- 后台使用固定左侧 Sider，不增加顶部 Header；页面主标题只放在主内容容器的 `.page-heading` 中。
- 卡片头部不要重复页面主标题，只放说明、计数、筛选或操作按钮。
- 严格优先使用 Element Plus 组件与设计令牌，不用手写控件替代 `el-form`、`el-input`、`el-select`、`el-button`、`el-switch`、`el-table`、`el-pagination`、`el-dialog`、`el-drawer` 等基础控件。
- Element Plus 中文化必须在 `App.vue` 通过 `ElConfigProvider` 配置 `zhCn`，并保持 `size="default"`；不得移除或绕过。
- 所有表单都使用 `el-form` + `:model` + `:rules` + `FormInstance` 校验；规则配置必须使用可视化编辑器，禁止让用户手写 JSON。
- 新建、编辑短链使用右侧 `el-drawer`（`direction="rtl"`），不得改回居中弹窗。
- 新增用户、编辑用户、新增 API Key 使用按钮触发的 `el-dialog`；删除操作使用 `ElMessageBox.confirm`。
- 所有管理列表页使用 `el-table` 并配置分页（总览的“最近短链”摘要表除外）；空状态使用 `el-empty`；操作列保持固定。
- 短链列表使用 `el-switch` 作为启停状态，可直接快速切换。
- 操作审计与访问记录显示序号，并按最新记录在前的倒序编号。
- 访问记录的国家/地区字段统一展示为“国家地区”，同时保存国家地区代码/名称与省/直辖市、城市、区县；筛选支持国家地区、省、市、区县与其他条件组合查询。
- 访问记录、操作审计和登录会话表格中的 IP 是可点击的 Element Plus 链接，点击后通过受保护的 `/api/geo/lookup?ip=...` 打开 `el-dialog`，用 `el-descriptions` 展示国家地区、省市区县、ASN、运营商、网络组织等信息；禁止在表格中堆砌归属字段或直接展示原始 JSON。
- 操作审计必须显示操作用户；有操作详情时在操作列提供“查看详情”，点击后用 `el-dialog` + `el-descriptions` 展示，不把 JSON 堆在表格单元格里。
- 用户删除必须真正落库并级联清理短链、访问记录、API Key、会话、Passkey 凭据与 Passkey 挑战；现存用户不得被显示成“已删除用户”。已删除用户的历史审计才使用 `已删除用户 #<id>` 兜底。
- 支持 Passkey（WebAuthn）免密登录与个人 Passkey 管理；登录页保留密码登录并提供“使用 Passkey 登录”，已登录用户可在 `/admin/passkeys` 添加、查看与删除自己的凭据。Passkey 要求 HTTPS 或 `localhost`，不支持 IP 地址。
- API Key 必须先撤销再删除；未撤销的密钥删除请求必须被拒绝。
- 多目标分发支持 `single`、`round_robin`、`failover`；负载均衡可独立开关存活探测，主备模式始终探测；正常状态码必须可配置。
- 管理后台必须能查看会话、强制注销、查看缓存状态与清除缓存，并在“系统设置”统一配置基础短链参数、缓存 TTL/容量、清理周期、探测默认值、访问日志开关/采样、客户端 IP 来源（含自定义请求头）、会话时长/滑动续期、密码最小长度和日志保留时间。
- 运行时设置以数据库为准，保存后立即应用到运行时、写审计并刷新清理周期和探测健康状态；环境变量仅作为首次初始化默认值（`SERVER_URL` 可在设置为空时回退）。
- 单个短链支持独立缓存 TTL（`cache_ttl_seconds`，0 表示跟随全局默认，0–86400 秒）；短链列表快速开关启停不得重置该字段。
- 进程内缓存受容量上限约束（0 表示不限），超限时先清理过期条目，再按 LRU 淘汰最久未使用条目；缓存页面显示上限与淘汰次数。
- 支持亮色/暗色主题。切换按钮放在固定侧栏底部、用户信息右侧；登录页右上角也提供同一入口。默认跟随系统，手动切换持久化到 `localStorage`。
- `ElAlert` 只用于确实需要强调的一次性/风险提示，例如 API Key 仅显示一次；普通说明使用 `el-text`，操作反馈使用 `ElMessage`，确认使用 `ElMessageBox`，表单错误使用校验规则。
- 颜色、边框、背景优先使用 `--el-*` 和项目已定义的侧栏变量，不新增破坏暗色模式的硬编码色块。
- 插件目标可与静态 URL 混用；静态目标与插件目标均参与多目标路由和探测。
- 短链支持绑定域名，`(domain, code)` 组合唯一；访问时先按当前请求域名匹配短链，再回退到通用短码。启用 `domain.registry` 插件后，仅允许绑定插件已注册的域名。
- 根路径 `/` 由 `page.render` 插件的 `home` 页面接管；未命中时返回 404，不得跳转 `/admin/`。403、404、503 页面同样可由插件渲染；未命中插件时回退原有纯文本响应。
- 插件页面能力：声明 `http.handle` 的插件可通过 `admin_pages` 注册管理页面，后台左侧动态渲染菜单，点击后路由 `/admin/plugin-pages/:pluginId/:pageKey` 在主内容区用 iframe 嵌入插件页面。iframe 必须跟随宿主亮暗主题；宿主已显示页面主标题时 iframe 内不得重复大标题。
- 插件 `list` 字段与嵌套密钥必须由 Element Plus 列表编辑器可视化增删、排序与配置，禁止用 JSON 文本框；`PluginExplorerDialog` 通过 `resource.browse` 浏览实例目录并支持多选文件追加为多目标。
- 插件配置、目标配置与规则配置完全由 Manifest Schema（`config_fields` / `target_fields` / `rule_fields`）驱动 Element Plus 控件，禁止手写 JSON。
- 插件管理页 `/admin/plugins` 仅管理员可见；安装/升级使用 `el-dialog` + `el-upload`，配置使用右侧 `el-drawer`，测试结果使用 `el-dialog`，删除/清缓存使用 `ElMessageBox.confirm`。
- 插件密钥必须加密保存且管理接口不回显，只返回是否已配置；留空保持原值，已配置的必填密钥不强制重新输入，已配置的非必填密钥可勾选清除。
- 短链规则支持 `geo`、`ua`、`ref` 与 `plugin`；插件规则按优先级执行，可返回 `allow`、`deny`、`page`、`error`，命中时可用 `matched` 配合规则的静态 `target_url` 覆盖目标。插件规则先于目标解析执行，同一短链配置了某插件的规则后不再重复执行该插件的全局 `request.guard`；插件禁用、配置不完整或规则求值失败必须安全失败并返回 503。
- 插件配置、升级、启停、清缓存、删除必须同步关闭插件运行时、清理插件解析缓存并重置 balancer 探测状态；删除仅允许已禁用且未被短链目标或短链规则引用的插件；全局清缓存也要清理插件运行时和解析缓存。
- 插件解析结果必须再次验证为合法的 `http`/`https` 地址，访问记录只保存脱敏后的目标 URL，解析失败对访问者返回通用 503。
- OpenList 对接逻辑只能位于独立插件仓库，核心代码不得写 OpenList 特判；插件出站 HTTP 必须经过宿主域名白名单、SSRF 防护、无重定向和响应大小/超时限制。

完整约束见 [项目规范](docs/code-standards.md)。

## 目录与分包

| 目录 | 职责 |
| --- | --- |
| `cmd/server` | 仅负责进程启动与依赖装配 |
| `cmd/geomerge` | 构建期下载校验并合并 GeoLite2-City、GeoCN 与 GeoLite2-ASN（调用方为 Dockerfile）；不参与运行时导入 |
| `internal/config` | 环境变量配置 |
| `internal/model` | GORM 模型与持久化字段 |
| `internal/store` | SQLite 打开、迁移、默认数据、清理任务 |
| `internal/httpapi` | 路由、认证与 Passkey、业务处理器、校验、审计 |
| `internal/linkutil` | 短码校验、域名/Host 规范化、短链与缓存键生成 |
| `internal/balancer` | 加权轮询、主备选择、健康探测 |
| `internal/cache` | 进程内 TTL 缓存与状态统计 |
| `internal/settings` | 运行时设置 key、默认值、范围/枚举校验与解析 |
| `internal/plugin` | 插件 Manifest/包校验、密钥加密、宿主 HTTP、页面/校验/挑战/规则求值/浏览/建链能力、Extism 运行时、解析缓存与生命周期 |
| `internal/geo` | 合并库与传统 MaxMind GeoLite2 查询（国家地区、省、市、区县、ASN、网络组织、运营商 ISP） |
| `web/src/components` | Element Plus 页面与功能组件 |
| `web/src/stores` | Pinia 状态层（会话、后台数据、主题） |
| `web/src/router` | Vue Router 懒加载路由与权限守卫 |
| `web/src/pluginFields.ts` | 插件 Schema 字段模型、校验规则与提交转换 |
| `web/src/webauthn.ts` | Passkey 浏览器能力检测、WebAuthn JSON 编解码与错误文案映射 |
| `web/src/api.ts` | 共享 Axios 实例与接口类型 |
| `web/src/style.css` | 全局布局、主题变量和组件补充样式 |
| `docs` | 面向 Agent 和开发者的架构与规范文档 |

不要新增无必要的顶层目录。功能应落在既有包边界内；确实需要拆分时，先确认职责并同步文档。

`internal/balancer` 不直接依赖 `internal/plugin`，通过 `TargetURLResolver` 回调解析插件探测地址；`internal/httpapi` 只编排插件服务，不承载插件特定逻辑。OpenList 源码与构建脚本位于独立仓库。

## 工作流程

1. 确认需求对应的真实运行路径，从输入、校验、持久化、缓存到界面展示完整追踪。
2. 优先修复根因，不覆盖症状；检查同模式的其他调用点和同类页面是否也需要一并处理。
3. 保持改动聚焦，不顺手重构无关代码，不改变用户没有要求改变的产品决策。
4. 修改前端时同步检查 Element Plus 组件用法、中文 locale、暗色模式、分页、空状态、响应式布局，以及 Passkey 流程、插件 Schema 表单和密钥不回显行为。
5. 修改后端时同步检查权限、资源归属、审计记录、缓存失效、Passkey 挑战与 Origin/RP 校验、插件运行时关闭和负载均衡状态重置。
6. 运行对应验证；涉及 UI 时在浏览器中实际查看亮暗两种主题。
7. 更新受影响的文档，检查 diff 中只有本次目标文件。

## 常用验证

后端：

```bash
gofmt -w cmd internal
go vet ./...
go test ./...
go test -race ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /tmp/shorturl.exe ./cmd/server
CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o /tmp/shorturl-arm64.exe ./cmd/server
```

如需本地验证合并库，可运行 `go run ./cmd/geomerge -out /tmp/shorturl-geo.mmdb`，临时下载的文件不要提交；Docker 构建会自动完成相同的合并流程。

前端：

```bash
cd web
pnpm install --frozen-lockfile
pnpm run lint
pnpm run build
```

官方插件仓库（需要 Go 1.24 或更高版本）：

```bash
cd <shorturl-plugins>
for dir in plugins/*; do
  (cd "$dir" && go vet ./... && go test ./... && bash scripts/package.sh)
done
```

后端测试和破坏性实验使用临时 `DATA_DIR`，不要直接操作或提交 `data/`。涉及插件、并发、探测或缓存时，使用本地假 OpenList 服务和临时插件 ZIP 做端到端验证，并优先运行 `go test -race ./...`。

## Git 与提交

- 必须使用当前机器的全局 Git 配置（`git config --global user.name` / `user.email`），不要设置仓库级身份或覆盖全局配置。
- 提交信息使用 Conventional Commits，按用户要求只写简短单行，不附加 body。
- 一个提交只做一件事。示例：
  - `feat: support custom probe status codes`
  - `fix: align login page with Element Plus`
  - `refactor: use right drawer for link form`
  - `docs: add agent development guides`
- 不要提交 `web/dist`、`web/node_modules`、`data/`、环境文件或临时数据库。
- 不要提交任何 `.mmdb`、GeoIP 合并库或下载的 GeoCN 数据文件。
- 除非用户明确说只保留本地改动，完成验证后提交并推送到 `origin main`；推送前确认提交作者来自全局配置，工作区只包含预期文件。
- 官方插件仓库也使用同一全局 Git 配置、单行 Conventional Commits 和 `main` 分支；不要提交 `plugin.wasm`、`dist/` 或临时 ZIP 包。

## 完成前自检

- 功能是否覆盖了完整路径，而不只是单个函数或单个按钮？
- 是否保留了固定侧栏、中文 Element Plus、右侧短链 Drawer、分页、审计详情和主题切换位置等既有决策？
- 是否没有滥用 `ElAlert`、没有手写基础表单控件、没有把 JSON 直接暴露给用户编辑？
- 表格中的 IP 是否可点击并通过 `el-dialog` + `el-descriptions` 展示归属信息，包含 ASN、运营商与网络组织，且亮暗主题、加载与无数据状态正常？
- Passkey：挑战一次性且 5 分钟过期、RP ID/Origin/HTTPS/IP 校验正确、UV 与可发现凭据生效、登录失败不泄露账号状态、凭据公钥不回显、删除用户级联清理凭据与挑战、登录与审计流程是否正常？
- 系统设置是否覆盖全部运行时配置、保存后立即生效并刷新 store；单链缓存 TTL 是否在新建/编辑和快速启停中保持正确？
- 插件配置和目标表单是否由 Schema 驱动、密钥是否不回显且留空保持原值、管理员权限与成员可用是否在服务端校验？
- 插件规则是否由 `rule_fields` 驱动可视化表单并挂载到外层 `el-form` 校验；同一短链的插件规则是否跳过对应插件的全局 `request.guard`，插件停用或求值失败是否安全返回 503？
- 插件解析失败是否返回通用 503、解析 URL 是否复验、访问日志是否脱敏，插件变更是否清理运行时/解析缓存并重置 balancer？
- 是否检查了亮色、暗色、登录页、表格、弹窗和抽屉？
- `pnpm run lint`、`pnpm run build`、`go vet ./...`、`go test ./...`、`go test -race ./...` 是否按影响范围通过？
- Windows `amd64` / `arm64` 交叉编译是否通过，发布工作流是否生成对应 `.zip` 与 `checksums.txt`？
- 受影响官方插件（OpenList、自定义页面、验证挑战、中间页、公共短链、多域名短链）的单测、WASM 构建和 ZIP 打包是否通过？
- 插件仓库 CI/Release 工作流是否覆盖全部插件 ZIP、各自 SHA-256 与汇总 `checksums.txt`？
- 文档是否与当前行为一致？
- 最终回复是否简洁说明了变更、验证结果和提交哈希？
