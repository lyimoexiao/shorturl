# ShortURL 项目规范

本规范来自项目需求和历史页面反馈，面向实现与代码评审。Agent 入口与工作流程见 [AGENTS.md](../AGENTS.md)，系统结构见 [开发文档](development.md)。

## 1. 变更原则

| 规则 | 要求 |
| --- | --- |
| 只做目标需要的事 | 每个行为变化都要有明确原因；无关重构、额外功能和风格改造不要混入同一提交 |
| 修复根因 | 不只掩盖表面症状；沿用户输入、校验、持久化、缓存、接口响应到 UI 的完整路径检查 |
| 处理同类问题 | 同一模式存在多个分支、页面或调用点时一并检查，不只修被截图指出的一处 |
| 不改变既有产品决策 | 固定侧栏、标题位置、右侧 Drawer、弹窗、主题按钮位置等由用户确认过的设计不得擅自改回 |
| 不破坏已有数据 | 修改 JSON 字段、路由或模型时兼容历史记录；避免破坏性迁移 |
| 失败不能伪装成空数据 | 读取或解析失败要明确处理并保留错误语义，不要静默展示为“空”或“成功” |
| 文档与代码同步 | 行为、接口、状态或约束变化时，同一次提交更新 `README.md` 或 `docs/` |
| 不顺手修无关问题 | 发现无关 bug 可在最终回复说明，但不要混入本次改动 |

## 2. Go 与后端规范

### 2.1 分包边界

- `cmd/server` 只做依赖装配和启动。
- `internal/httpapi` 按职责拆文件：认证、短链、目标探测配置、用户、API Key、会话、缓存、统计、设置与插件管理 API；只负责编排参数、权限和响应，不在其中写具体插件特判。
- 主仓库 Go 模块路径固定为 `github.com/lyimoexiao/shorturl`；新增 import 必须使用该前缀，不使用旧的无域名模块路径。
- `internal/httpapi/plugin_runtime.go` 只编排首页、挑战验证、插件公开/管理 HTTP 转发、插件页面菜单与资源浏览，不包含任何具体插件业务。
- `internal/store` 负责数据库连接、迁移、初始化和清理，不依赖 HTTP。
- `internal/linkutil` 负责短码校验、域名/请求 Host 规范化、短链与缓存键生成；必须被 HTTP、插件建链和存储迁移共用，不能各自实现一套域名规则。
- `internal/plugin` 负责 Manifest 与插件包校验、密钥加解密（含列表嵌套密钥）、宿主 HTTP、页面渲染、请求守卫、规则求值、挑战验证、资源浏览、插件建链、Extism/WASM 运行时、解析缓存与插件生命周期；可以依赖 model/store/cache，不依赖 HTTP 层。
- `internal/balancer` 只负责选择目标和健康探测；不直接导入 `internal/plugin`，通过抽象目标和 `TargetURLResolver` 回调解析插件探测地址；不要在其中读写数据库。
- `internal/cache` 只负责 TTL 缓存和统计；调用方负责缓存键与失效。
- `internal/settings` 只定义运行时设置 key、默认值、范围/枚举校验和解析；不依赖 HTTP 或存储层。
- `internal/model` 只放数据模型、JSON 标签和 GORM 标签。
- OpenList 等具体插件实现与构建脚本只能位于独立插件仓库 `lyimoexiao/shorturl-plugins`；不要复制进主仓库，也不要在 `internal/httpapi` 或 `internal/balancer` 写 OpenList 特判。
- `cmd/geomerge` 只负责构建期合并 GeoLite2-City、GeoCN 与 GeoLite2-ASN；运行时业务只能通过 `internal/geo` 查询地域、ASN、网络组织与运营商。不要把 `.mmdb`、GeoCN 下载的 `full.txt` 或临时合并库提交到 Git；合并数据只打包进 Docker 镜像，不进入 Release 二进制压缩包。
- `internal/geo` 只读 `.mmdb` 并返回结构化的 `Location`，不写数据库、不做 HTTP 校验；兼容 `ShortURL-GeoIP` 合并库与传统 GeoLite2 库，缺字段时返回零值。合并顺序必须保持 GeoLite2-City → GeoCN 覆盖中国大陆 → GeoLite2-ASN 顶层合并，ASN 叠加不得覆盖已有地域或 ISP。
- 新增业务逻辑优先留在已有包内，不随意创建无职责的新包或 `pkg/` 层。

### 2.2 数据访问与 ORM

- 使用 GORM，不绕过 ORM 写大量原生 SQL。
- 需要多条写入一致时使用 `DB.Transaction`；删除用户必须保持级联清理的原子性。
- 使用参数化查询，不拼接用户输入到 SQL。
- 新字段要考虑 SQLite 兼容和 `AutoMigrate`；涉及旧数据兼容时在读取侧提供默认值。
- 可能反复读取的结构化列表由后端解析 JSON 后输出，前端不自行解析数据库字段。

### 2.3 HTTP 与校验

- 统一通过 `writeJSON` / `writeError` 返回 JSON。
- 校验顺序：请求体合法 → 参数范围和枚举 → 身份与权限 → 资源存在与所有权 → 写入。
- 区分 400、401、403、404、409、500，不要把所有错误都变成 500 或 200。
- 管理列表服务端分页统一使用 `page`（默认 1）和 `page_size`（默认 20，最大 100），响应为 `{items, total, page, page_size}`；非法参数返回 400，越界页夹紧到最后一页，空列表的 `items` 必须是 `[]`。
- 访问记录筛选参数必须校验：`status` 为 100–599、`country_code` 为两位字母、`code` 符合短码格式、`province` / `city` / `county` 最长 128 字节、时间使用 RFC3339 且起始不晚于结束；文本包含匹配必须转义 SQLite `LIKE` 通配符，并始终叠加成员范围，不能让筛选绕过资源归属。
- 操作审计筛选仅管理员可用，参数必须校验：`user_id` 为正整数，`action` / `resource_type` 最长 64 字节并精确匹配，`resource_id` 最长 128 字节、`ip` 最长 64 字节并做包含匹配，时间使用 RFC3339 且起始不晚于结束；重复、空值或非法参数返回 400，包含匹配同样必须转义 SQLite `LIKE` 通配符。
- `GET /api/geo/lookup` 必须受 `requireAuth` 保护，只接受一个 `ip` 查询参数（最长 64 字节，必须能被 `net.ParseIP` 解析，返回规范化 IP）；缺失、重复、空值、超长或非法 IP 返回 400，未配置 GeoIP 数据库返回 503，查询成功返回 `{ip, country_code, country_name, province, city, county, asn, asn_organization, isp}`，私有或未覆盖地址允许返回空归属字段。该接口只读，不写访问记录或审计。
- 输入长度和范围必须有明确上限；短链目标、权重、探测间隔、状态码等复用 `internal/httpapi/targets.go` 中的常量。
- 系统设置必须经过 `internal/settings.Normalize` 校验：`PUT /api/settings` 遇到任一非法值应整次返回 400，不得部分写入；保存成功后同步刷新运行时快照、缓存 TTL/容量、探测超时、清理周期和 balancer 健康状态，并写入审计。
- 单链 `cache_ttl_seconds` 必须校验为 0–86400 的整数；0 表示跟随系统默认缓存 TTL。列表快速开关启停时必须保留原值，不能把单链 TTL 重置为 0。
- 公开跳转 `GET /{code}` 不走后台 API 认证；后台接口使用 `requireAuth` 和管理员检查。
- 不信任客户端传入的角色、owner、用户 ID 或审计字段。
- 插件管理 API 仅管理员可用；`GET /api/plugins/available` 对已登录用户开放，成员只能看到已启用且 `member_usable = true` 的插件。创建/更新短链时必须在服务端再次校验插件启用状态、配置完整性、成员可用权限和目标字段 Schema，不能只靠前端隐藏。
- 短链 `rules` 中 `type = "plugin"` 的规则必须在创建/更新时由服务端再次校验：插件已安装、已启用、配置完整、当前用户可用且声明 `rule.evaluate`，`config` 符合 Manifest 的 `rule_fields` 且不含密钥字段。短链最多 64 条规则，优先级范围 0–9999，匹配内容最长 2048 字节，目标 URL 最长 4096 字节；插件规则在对应优先级实时求值，不缓存。
- 同一短链存在某插件的插件规则时，跳转阶段必须跳过该插件的全局 `request.guard`，避免同一插件重复执行；配置了其他插件的规则不影响未引用插件的全局守卫。
- 短链 `domain` 字段必须经 `linkutil.NormalizeDomain` 规范化并保留非默认端口；`(domain, code)` 为唯一约束。启用 `domain.registry` 插件时，服务端必须校验绑定域名在插件的 `domains` 列表中；未启用时允许任意合法域名。
- 插件公开 HTTP（`/__shorturl/plugins/{id}/*`）与管理 HTTP（`/__shorturl/admin/plugins/{id}/*`）必须严格分离：管理路由走 `requireAuth` 并校验管理员角色，转发上下文中的 `admin` 字段供插件判断。带有管理页面的插件若不需要公开访问，必须在 `http_handle` 中拒绝 `admin=false` 的请求。
- 根路径 `/` 只通过 `page.render` 的 `home` 页面渲染，未命中时返回 404，禁止重定向到 `/admin/`。
- 插件包上传限制请求体为 32 MiB 加 1 MiB 开销；ZIP 最大 32 MiB、最多 32 个非目录条目，只允许顶层文件，拒绝路径穿越、反斜杠和重复条目；Manifest 最大 512 KiB，WASM 最大 24 MiB，入口必须符合 WASM magic 与可选 SHA-256。
- 插件通过 `links.write` 宿主函数 `shorturl_create_link` 创建短链时，宿主必须再次校验链接写入权限、插件启用状态、目标 URL、短码、域名注册、缓存 TTL 范围和唯一冲突；管理路由携带的审计操作者只能由宿主上下文传递，不能通过插件 HTTP 请求字段注入。
- 挑战通过 Cookie 必须由宿主 HMAC 签名并绑定插件 ID、配置修订号与过期时间；有效期限制在 1 分钟到 24 小时，配置修订变化后自动失效。
- Passkey 接口必须校验 `challenge_id` 对应的服务端挑战（5 分钟有效、按 `kind` 区分、一次消费即删除）与注册/登录类型，不接受客户端传入的挑战或用户 ID；挑战存入 `passkey_challenges`，过期后由清理任务或下一次创建挑战时删除。
- Passkey 的 RP ID / Origin 必须从运行时 `server_url`、`SERVER_URL` 或请求 `Origin`/代理头推导并校验：除 `localhost` 外必须为 HTTPS，禁止 IP 地址；配置了外部访问地址时请求 Origin 主机名必须一致。WebAuthn 校验使用 `go-webauthn/webauthn`，必须验证用户存在（UV）且凭据可发现（resident key）。

### 2.4 安全

- 密码使用 bcrypt，不记录明文密码，不在 JSON 中返回 `PasswordHash`。
- 密码最小长度读取运行时设置（`password_min_length`，默认 8，范围 8–64），创建用户与修改密码使用同一规则；前端校验和后端校验必须一致。
- 会话 token 与 API Key 只保存哈希；原始值仅在生成时返回一次。
- Passkey 凭据记录只保存公钥等 WebAuthn 数据，`credential_json` 与公钥不得出现在管理 API 响应、审计详情或日志中；登录成功后必须写回更新后的 `sign_count` 与 `last_used_at`，并复用统一的会话创建逻辑（`createSession`）。
- Passkey 登录失败（挑战无效/过期、凭据不存在、用户停用、签名/Origin/RP ID 校验失败）统一返回 401 通用错误，不泄露账号或凭据是否存在；Passkey 管理只允许操作当前用户自己的凭据。
- 会话 Cookie 保持 `HttpOnly`、`SameSite=Lax`，TLS 下 `Secure`。
- 会话时长读取 `session_ttl_hours`；滑动续期只在 `session_sliding_ttl` 开启且 Cookie 会话剩余有效期不足一半时执行，并同步数据库 `expires_at` 与 Set-Cookie。
- 客户端 IP 必须统一通过 `Server.clientIP` 按 `client_ip_source` 读取；代理头（`CF-Connecting-IP`、`X-Real-IP`、`X-Forwarded-For`）和 `custom` 模式下的自定义请求头只应在可信反向代理之后启用，默认 `auto` 的优先级与 `remote` 直连模式必须保持明确。
- `client_ip_header` 必须校验为合法 HTTP Header 名（RFC 7230 token，最长 64 字符）；`client_ip_source = custom` 时必须填写请求头，否则后端返回 400；读取时取请求头第一项，缺失时回退到直连地址，并按 `client_ip_source`/`client_ip_header` 组合做整次保存的跨字段校验。
- 管理员接口必须在服务端检查角色，不能只靠前端隐藏菜单。
- 成员只能修改自己的短链和 API Key；更新/删除时必须带 `owner_id` 条件。
- 不能删除自己、不能停用/降级最后一个有效管理员。
- 日志、文档、测试输出中不要暴露真实密码、Cookie 或 API Key。
- 插件密钥使用 AES-256-GCM 保存于 `PluginSecret`，密文带 `v1:` 版本前缀；主密钥来自 `SHORTURL_SECRET_KEY`，未配置时使用 `DATA_DIR/secret.key`（权限 `0600`）。密钥不得出现在 `PluginView.Config`、审计详情、访问记录、测试结果或日志中；管理 API 只返回 `secret_configured` 状态。
- 插件配置更新时密钥字段留空表示保持当前值；已配置的非必填密钥允许显式清除；已配置的必填密钥不要求重复输入。服务端只接受 Manifest 声明的字段，拒绝未知字段和把非密钥字段当密钥清除。
- 插件出站请求必须通过 `shorturl_http` 宿主能力：只允许 `GET`、`POST`、`HEAD`，受 Manifest 的 `allowed_hosts` / `allowed_host_fields` 约束；连接前解析并校验目标 IP，默认拒绝 loopback、私网、CGNAT、组播、未指定和特殊用途地址，只有显式开启内网配置字段时才允许受信私网/loopback，link-local 与云元数据地址始终拒绝；不跟随重定向、不转发 Cookie、不读取 `Set-Cookie`，并受请求体、响应体、请求头数量和单次超时限制。
- 插件返回的 `target_url` 必须由宿主再次校验为 `http`/`https`、有 Host、无凭据；访问记录对 query 值统一脱敏为 `***`，上游错误不得原样返回给访问者，公开跳转统一返回 503 通用文案。
- 插件返回的 HTML 页面、JSON 响应和资源浏览结果在转发前必须校验大小上限、UTF-8、Content-Type 白名单，并对已知密钥做脱敏；插件不得获得浏览器 Cookie、Authorization、原始请求体或进程环境。
- `rule.evaluate` 的 `action` 只允许 `allow`、`deny`、`page`、`error`；`page` 返回 HTML、`deny` 返回脱敏消息，`error` 或插件停用/配置不完整/Schema 校验失败/求值异常时公开跳转必须安全失败为 503，不得回退放行。规则求值上下文与 `request.guard` 使用同一 `request.read` 白名单，规则阶段尚未确定目标，不传入 `target_url`；`matched: true` 且动作为 `allow`/`page` 时才应用规则静态 `target_url`（`allow` 覆盖跳转目标，`page` 写入访问记录）。

### 2.5 审计与副作用

- 所有有业务影响的管理操作都应调用 `s.audit`，记录实际操作者、动作、资源类型、资源 ID、IP 和必要详情。
- 短链创建、更新、删除后必须同步：
  - 失效 `link:<code>` / `link:<domain>:<code>` 与域名未命中缓存 `linkmiss:<domain>:<code>`（改短码或域名时旧值和新值都要失效）。
  - 重置 balancer 中对应 `(domain, code)` 的计数和健康状态。
- 插件安装、升级、配置更新、启用、停用、测试、清缓存和删除都必须写审计；配置审计只记录变更字段名、清除密钥字段名和 `member_usable`，不记录字段值或密钥；测试审计只记录脱敏后的步骤结果。删除插件前必须同时检查 `targets_json` 与 `rules_json` 引用，仍被短链目标或规则引用时返回冲突错误。
- 插件配置变更、升级、停用、清缓存和删除后必须关闭对应插件运行时并删除该插件的 `target:resolve:` 缓存；启用前必须校验配置并成功加载运行时；上述管理操作均重置 balancer 状态。
- 短链更新/删除时清理插件解析缓存；全局清缓存必须同时清空短链缓存、插件解析缓存、所有插件运行时和 balancer 健康状态。
- 删除用户后清理其短链对应缓存和 balancer 状态。
- 设置修改、缓存清除、API Key 撤销/删除、会话强制注销、登录/退出都应留下审计记录。
- Passkey 注册写 `create / passkey` 审计，删除写 `delete / passkey` 审计，Passkey 登录写 `login / session` 审计并在详情中记录 `method = passkey` 与凭据名称；审计中不得记录凭据 ID 或公钥内容。
- 清理访问记录和清理操作审计仅管理员可执行，使用 `DELETE /api/access-logs` / `DELETE /api/audit-logs`，返回删除条数并写入审计；清理操作审计后保留本次清理记录。

### 2.6 并发与缓存

- 不在持有互斥锁时执行网络请求、通道阻塞或其他可能长时间等待的调用。
- balancer 并发探测后统一写入健康状态；缓存和统计更新必须互斥保护。
- 插件解析缓存键为 `target:resolve:<plugin_id>:<version>:<config_revision>:<sha256>`；摘要包含目标配置，仅当插件声明 `request.read` 权限时才包含请求上下文。相同缓存键的并发未命中由 `singleflight` 合并，只缓存通过 URL 校验的成功结果，TTL 限制在 0–3600 秒（默认 60 秒）。
- 每个插件运行时的 WASM 调用通过实例互斥锁串行化；加载、替换和关闭运行时不得在持有服务锁时执行 WASM 或网络请求，缓存清理需覆盖对应前缀并正确处理统计。
- 修改并发逻辑后运行 `go test -race ./...`。
- 缓存 TTL 和容量行为明确；`Clear` 后统计计数重置符合管理页面预期。
- 短链缓存默认 TTL 读取 `cache_ttl_seconds`，单链 `cache_ttl_seconds > 0` 时优先；进程内缓存按 `cache_max_entries` 限制容量（0 表示不限），超限时先清理过期条目，再按 LRU 淘汰最久未使用条目并累计 `evictions`。
- 短链解析必须先查 `link:<domain>:<code>`，未命中再查 `linkmiss:<domain>:<code>` 与数据库中的域名短链，最后回退通用短链 `link:<code>`；不能用通用缓存跳过域名短链查询。创建/更新/删除域名短链时必须同时清除对应 `linkmiss` 负缓存，避免新域名短链被旧回退缓存遮蔽。
- 修改缓存容量、默认 TTL、探测超时、默认探测间隔、默认状态码或清理周期后，必须立即在运行时生效；清理任务使用 `NotifyCleanupScheduleChanged` 重新计时，探测配置变更必须重置健康状态。
- 大表列表使用数据库分页（`Count` + 排序 + `Limit`/`Offset`），只对当前页记录做批量补充信息；成员日志和统计使用 SQL 子查询按 `owner_id` 过滤，不先 `Pluck` 全部短链 ID；访问记录使用 `(link_id, id)` 复合索引支持按短链过滤和倒序分页。
- 访问日志筛选优先复用 `code`、`created_at` 与 `(link_id, id)` 索引；审计日志筛选优先复用 `user_id`、`created_at` 与主键倒序分页；不要为 IP、User-Agent、Referer、资源 ID 的包含匹配随意新增写入放大索引。

### 2.7 可读性与函数

- 使用 `any`，不要写 `interface{}`。
- 函数保持单一职责，长处理器拆成校验、解析、持久化、审计等辅助函数。
- 注释解释“为什么”和业务约束，不复述代码；引用函数名而不是易过期的行号。
- 错误信息描述可定位的问题，不隐去真实失败原因。

## 3. 前端结构与 Vue 规范

### 3.1 技术约束

- 使用 Vue 3 Composition API + `<script setup lang="ts">`，不使用 Options API。
- 页面和功能组件放在 `web/src/components`；跨页面状态放 `web/src/stores`；路由放 `web/src/router`；接口类型放 `web/src/api.ts`。
- 使用 `ref` / `computed` 最小化状态，派生数据用 `computed`，不重复存储。
- 明确标注 props、emits 和复杂类型；避免 `any`，错误处理优先使用结构化错误类型或已有模式。
- 保持单文件职责清晰：短链表单、规则编辑器、分页器已经拆分，不要重新合并成大组件。
- 插件 Schema 字段模型、动态校验规则和 payload 转换集中在 `web/src/pluginFields.ts`，不要散落到页面或硬编码具体插件字段。
- 组件文件顺序保持 `<script setup>` → `<template>` → `<style>`（当前全局样式集中由 `style.css` 管理）。

### 3.2 Element Plus 全局配置

[`web/src/App.vue`](../web/src/App.vue) 必须保留：

```vue
<ElConfigProvider :locale="zhCn" size="default">
  <div class="app-root"><RouterView /></div>
</ElConfigProvider>
```

- `zhCn` 来自 `element-plus/es/locale/lang/zh-cn`。
- 所有 Element Plus 组件都在这个上下文中渲染，确保分页、日期选择、消息框等内置文案为中文。
- 不要移除 `ElConfigProvider`，不要在局部重新覆盖成英文 locale。
- `web/src/main.ts` 必须同时引入基础样式和暗色变量：
  - `element-plus/dist/index.css`
  - `element-plus/theme-chalk/dark/css-vars.css`

### 3.3 严格遵循 Element Plus

- 优先使用 Element Plus 提供的组件、属性、状态色和 CSS 变量，不自造基础控件。
- 表单使用 `el-form`、`el-form-item`、`el-input`、`el-select`、`el-input-number`、`el-date-picker`、`el-switch`、`el-checkbox`、`el-radio-group`。
- 操作使用 `el-button`，表格使用 `el-table`，分页使用 `el-pagination`（统一通过 `TablePagination.vue`）。
- 弹窗使用 `el-dialog`，侧边表单使用 `el-drawer`，确认使用 `ElMessageBox.confirm`，结果提示使用 `ElMessage`。
- 状态和标签使用 `el-tag`，展示指标使用 `el-statistic`，空数据使用 `el-empty`，详情使用 `el-descriptions`。
- 不使用原生 `<select>`、`alert()`、`confirm()` 或手写按钮替代 Element Plus 基础控件。
- 使用 Element Plus 的尺寸、间距、圆角、边框、阴影和状态色变量；不要随意覆盖组件内部结构。

## 4. 页面与交互规范

### 4.1 全局布局

- 使用固定左侧 Sider（`AdminLayout.vue`），不添加顶部 Header。
- Sider 宽度 232px，1200px 以下缩为 200px；主内容 `margin-left` 与之匹配。
- 页面主标题只在主内容容器的 `.page-heading` 渲染一次。
- 卡片头部不重复页面标题，只放说明文本、数量标签、筛选或操作按钮。
- 侧栏底部固定展示用户信息，主题切换按钮放在用户信息右侧；不要在顶部或其他位置重复放主题入口（登录页除外）。
- 侧栏品牌区与底部用户区固定，仅中间导航菜单使用 `el-scrollbar` 滚动；主内容区同样使用 `el-scrollbar`，避免出现原生滚动条。
- 页面的公共容器使用 `.page-container` / `.page-view`，保持 1400px 最大宽度和统一间距。
- 布局调整后必须查看亮色和暗色截图，避免文字对比度不足、按钮挤压或卡片错位。

### 4.2 登录页

- 使用 Element Plus `el-card` + `el-form` 表单，不用自绘登录表单或旧式大面积渐变背景。
- 表单字段使用 `el-form-item` 的 `label`、`prop`、`rules`，按钮使用 `el-button`。
- 保留用户名密码登录，同时提供“使用 Passkey 登录”按钮：按钮不能触发表单校验和提交，通过 `el-divider` 与密码登录区分；Passkey 登录无需填写用户名，失败与取消通过 `ElMessage` 给出中文提示，不使用 `ElAlert`。
- 卡片和页面背景使用 `--el-bg-color-page`、`--el-card-bg-color`、`--el-box-shadow-light` 等主题变量。
- 右上角提供主题切换圆形 `el-button`，与登录后的主题状态保持同步。
- 登录成功进入总览；失败用 `ElMessage.error` 显示用户可理解的提示。

### 4.3 表单与校验

- 必须使用 `FormInstance`、`FormRules` 和 `formRef.validate()`；表单内控件绑定 `:model` 与 `prop`。
- 校验规则使用 Element Plus 声明式 `rules`；不要只用按钮点击后的临时判断。
- 密码长度至少为系统设置中的密码最小长度（默认 8 位）；前端 `el-form` 校验与后端保持一致，编辑用户时留空表示不修改密码。
- URL 只允许 `http` / `https`；多目标模式至少需要 2 个目标，URL 不重复。
- 规则配置必须使用可视化编辑器（`RuleEditor.vue`），禁止用户直接编辑 JSON。
- 插件规则（`type = "plugin"`）在 `RuleEditor.vue` 中选择已启用且声明 `rule.evaluate` 的插件，由 Manifest 的 `rule_fields` 通过 `PluginFieldControl.vue` / `PluginListField.vue` 生成可视化字段；动态 `el-form-item` 必须挂载外层短链 `el-form` 的 `prop` 与 `:rules`，由 `FormInstance.validate()` 统一校验，保存时通过 `buildPluginFieldPayload` 转换，不暴露 JSON 编辑，也不在前端硬编码具体插件规则字段。
- 动态目标列表使用 `el-row` / `el-col`、`el-space` 和图标按钮，保持标签对齐。
- 数字输入使用 `el-input-number`，不要用自由文本让用户输入非法权重或间隔。
- 单链缓存 TTL 使用 `el-input-number`（0–86400 秒），并在控件旁使用 `el-text` 说明 0 表示跟随系统默认；不得使用自由文本或让用户输入 JSON。
- 插件配置与短链插件目标字段必须由 Manifest 的 `config_fields` / `target_fields` Schema 驱动：使用 `PluginFieldControl.vue` 映射 `el-input`、`el-input-number`、`el-switch`、`el-select`；`type: "list"` 使用 `PluginListField.vue`（`el-card` + `el-tag` + 图标按钮）可视化增删和上下移动条目，嵌套密钥按“列表字段.条目标识.子字段”路径显示已配置状态并支持清除。校验规则由 `pluginFields.ts` 生成，禁止 JSON 文本框，也不在前端硬编码任何具体插件字段。
- 插件密钥字段保存后不回显，初始输入为空；已配置状态用 `el-tag` 展示，已配置的非必填密钥可勾选清除。必填且已配置的密钥不要求重复输入；保存时留空保持原值，只有用户输入新值才更新。
- 表单校验错误通过 `el-form-item` 呈现；业务级冲突可用 `ElMessage.warning`。

### 4.4 弹窗、抽屉与反馈

- 新增短链、编辑短链：`el-drawer` 从右侧打开（`direction="rtl"`），不得改回居中弹窗。
- 新增用户、编辑用户、新增 API Key：按钮触发 `el-dialog`，不要在页面内展开常驻表单。
- 新增 Passkey：按钮触发 `el-dialog`（使用 `el-form` + `:rules` 填写名称），随后调用浏览器 WebAuthn；删除 Passkey 使用 `ElMessageBox.confirm`。
- 查看操作审计详情：操作列“查看详情”按钮打开 `el-dialog`。
- 查看 IP 归属信息：访问记录、操作审计和登录会话表格中的 IP 使用 `el-button link type="primary"`，点击后打开统一的 `IPLookupDialog.vue`（`el-dialog` + `el-descriptions`），展示 IP、国家地区、省/直辖市、城市、区县、ASN、运营商与网络组织；加载时使用 `v-loading`，失败时可重试，空归属使用 `el-empty` / `el-text` 说明，不弹出浏览器提示框、不在表格中展开原始字段。
- 插件安装、升级：`el-dialog` + `el-upload`；插件配置：右侧 `el-drawer`；插件测试结果：`el-dialog` + 步骤表格；启用插件前用 `ElMessageBox.confirm` 展示权限清单；删除插件、清除插件缓存使用确认框。
- 删除短链、删除用户、撤销/删除 API Key、清除缓存、清理访问记录/操作审计、强制注销会话：使用 `ElMessageBox.confirm`。
- 操作成功/失败使用 `ElMessage`；不要用浏览器原生提示框。
- 谨慎使用 `ElAlert`：
  - 仅用于必须引起注意或只出现一次的风险信息，例如新建 API Key 后“只显示一次”的密钥。
  - 普通说明用 `el-text`；空状态用 `el-empty`；校验用表单规则；不要用多条 `el-alert` 堆砌页面。

### 4.5 表格与分页

- 所有管理列表页使用 `el-table`，启用 `stripe`，加载状态使用 `v-loading`；总览的“最近短链”属于 5 条摘要预览，不强制接入分页。
- 操作列放在右侧并 `fixed="right"`；按钮使用 `link` 样式，危险操作使用 `type="danger"`。
- 每个管理列表表格必须接入 `TablePagination.vue`，支持总数、每页条数、页码和跳转。
- 分页状态与数据量变化联动，数据刷新后回到第 1 页；空数据使用 `el-empty`。
- 访问记录和操作审计必须使用服务端分页：切换页码、每页条数或页签时请求后端，不在前端对全量日志切片；`TablePagination` 使用接口返回的 `total`，不要在 store 或布局中预加载日志。
- 访问记录与操作审计的筛选区都放在卡片内容顶部、表格上方，使用 `el-form` + `FormInstance` + `:rules`；筛选表单可折叠（卡片头部提供展开/收起按钮，配合 `ElCollapseTransition`，默认展开，收起时展示已应用条件数量，收起不改变已应用条件），表格高度随折叠状态调整，避免重复滚动或视觉冲突。
- 访问记录筛选字段：短码使用 `el-select`（`filterable`、`clearable`、`allow-create`），状态使用 `el-select`，IP、国家地区、省/直辖市、城市、区县、User-Agent、Referer 使用 `el-input`，时间范围使用 `el-date-picker` 的 `datetimerange`；表格列标题统一使用“国家地区”，展示国家名称/代码与省/市/区县路径，不把地域信息拆成难读的裸代码。
- 操作审计筛选字段：操作用户使用 `el-select`（`filterable`、`clearable`，选项包含当前用户与当前页已删除用户），动作、资源类型使用 `el-select`（`filterable`、`clearable`、`allow-create`），资源 ID、IP 使用 `el-input`，时间范围使用 `el-date-picker` 的 `datetimerange`。
- 两类筛选的所有条件均按 AND 提交，点击查询或重置后页码回到 1，分页仍由服务端执行；切换访问记录/操作审计时各自保留表单与已应用条件，服务端筛选不得绕过权限与资源范围。
- 短链列表的启用/停用列使用 `el-switch`，带加载态和 `inline-prompt`，切换失败时回滚 UI 并提示。
- 插件列表同样使用 `el-table` + `TablePagination` + `v-loading` + `el-empty`，操作列固定右侧；启用状态使用 `el-switch`，启用前确认权限清单。
- 访问记录和操作审计的“序号”列必须按当前排序倒序显示：最新记录序号最大，分页切换后继续正确计算。
- 访问记录、操作审计与登录会话的 IP 列必须可点击并打开 IP 归属弹窗；无 IP 时显示 `-`，不能把可点击 IP 写成纯文本或 `<a href>` 外部链接。
- 长 URL、UA、Referer、详情等用 `show-overflow-tooltip` 或等价方式处理，不撑破表格布局。

### 4.6 操作审计与用户管理

- 操作审计必须显示操作用户，不能只显示用户 ID。
- 后端返回的审计记录应补充当前用户名；用户被删除后前端才显示 `已删除用户 #<id>`，没有用户记录时显示“系统”。
- 现存用户不能被误报为“已删除用户”；删除操作必须确保数据库记录和关联数据实际删除。
- 审计详情不在表格中直接塞 JSON，使用“查看详情”按钮 + `el-dialog` + `el-descriptions`，JSON 经格式化后用等宽 `pre` 展示。
- 用户管理支持：
  - 新增用户（用户名、初始密码、角色）
  - 编辑角色、启用状态和修改密码
  - 删除用户（带确认提示和当前用户/最后管理员保护）
- Passkey 管理（所有已登录用户，路径 `/admin/passkeys`）：
  - 列表展示名称、同步状态、创建时间、最近使用时间与操作列，使用 `el-table`、`TablePagination`、`v-loading` 与 `el-empty`
  - “添加 Passkey”使用按钮触发的 `el-dialog` + `el-form`，名称必填且最长 100 字符；浏览器不支持、用户取消或校验失败时用 `ElMessage` 提示
  - 删除前使用 `ElMessageBox.confirm`，只能删除自己的凭据
  - WebAuthn 选项与响应转换集中在 `web/src/webauthn.ts`，不得在页面重复实现 Base64URL 转换
- API Key 管理：
  - 新增时弹窗，创建成功后单独弹窗展示一次原始密钥
  - 有效密钥显示“撤销”
  - 已撤销密钥显示“删除”；后端拒绝删除未撤销密钥

### 4.7 缓存、会话与系统设置

- 会话页面显示用户、角色、IP、UA、登录时间、过期时间、当前会话标识，并提供强制注销；IP 使用统一 IP 归属弹窗。
- 缓存页面显示条目数、命中、未命中、命中率、TTL、容量上限、LRU 淘汰次数和缓存键明细，并提供刷新、清除缓存。
- 系统设置页使用单个 `el-form` + `:model` + `:rules` + `FormInstance`，按“基础与短链 / 缓存与清理 / 健康探测默认值 / 访问、会话与安全”分区，全部使用 Element Plus 控件：
  - 外部地址、保留天数和自定义 IP 请求头等使用 `el-input` / `el-input-number`，布尔项使用 `el-switch`，客户端 IP 来源等枚举使用 `el-select`，默认状态码使用 `el-select`（`multiple`、`filterable`、`allow-create`）；自定义请求头输入框仅在来源为 `custom` 时启用，选择 `custom` 却未填写时由表单规则拦截。
  - 禁止让用户手写 JSON 或把设置渲染成原始键值表格；校验规则必须声明式配置，并覆盖范围、URL 合法性、状态码 100–599 等后端约束。
  - 保存后将布尔、数字和状态码数组转换为后端期望的字符串 map，刷新 `admin.settings` 并给出 `ElMessage` 成功提示；保存后缓存、探测、清理和访问策略立即生效。
  - “缓存与清理”分区提供“清理访问记录”和“清理操作审计”两个 `type="danger" plain` 的 `el-button`，点击后用 `ElMessageBox.confirm` 二次确认，成功用 `ElMessage` 展示删除条数；不得用 `ElAlert` 常驻展示清理警告。
- 系统设置保存后不得只更新本地 store 而不重新加载服务端值；遇到后端校验失败应显示错误并保持表单内容，不能伪装成功。

### 4.8 亮暗主题

- 使用 Element Plus 官方暗色变量；不要在亮暗切换时替换组件库。
- 主题状态由 `web/src/stores/theme.ts` 统一管理：
  - 首次访问跟随 `prefers-color-scheme`
  - 手动切换后写入 `localStorage`（`shorturl-theme`）
  - 在 `document.documentElement` 切换 `dark` class 和 `color-scheme`
  - `main.ts` 在挂载前初始化主题
- 主题切换按钮：
  - 后台：固定侧栏底部用户信息右侧，圆形 `el-button`，带 `Moon` / `Sunny` 图标、Tooltip 与 `aria-label`
  - 登录页：右上角圆形按钮
- 所有页面不得残留硬编码白底/深色文字：
  - 背景、文字、边框、填充使用 `--el-*`
  - 侧栏使用 `:root` / `html.dark` 下的 `--app-aside-*` 变量
  - 图表使用 `getComputedStyle` 读取 `--el-color-primary`、`--el-text-color-*`、`--el-border-color-*`、`--el-bg-color-overlay`，切换主题后重新渲染
- 亮暗两种主题都要检查卡片、表格、输入框、下拉层、日期选择器、抽屉、弹窗、IP 归属弹窗、空状态和 ECharts。

### 4.9 视觉与可访问性

- 保持一致的间距层级：卡片间距 16px，主内容内边距 28px/32px（窄屏 20px），卡片内边距使用 Element Plus 默认或统一变量。
- 不保留未使用的旧样式；重构 `style.css` 时确认页面仍使用相关 class。
- 图标按钮必须提供 `aria-label` 或可见文字；纯图标操作配 `el-tooltip`。
- 操作热区、加载态、禁用态和焦点态使用 Element Plus 默认行为，不用自定义 CSS 破坏。
- 文案简洁直接，使用中文界面；日期使用 `zh-CN` 格式。
- 页面调整以“无视觉冲突、对齐清晰、可扫描”为目标，不引入新的装饰性配色或与 Element Plus 冲突的圆角/阴影。

### 4.10 插件管理

- 路由 `/admin/plugins` 使用动态 `import()` 懒加载，只在管理员菜单显示；非管理员访问按权限重定向。
- 页面列表展示插件名称、ID、版本、权限、状态、启用开关和最近测试时间，支持刷新、分页、安装、升级、配置、测试、清缓存和删除。
- 插件页面能力：`GET /api/plugins/pages` 返回已启用插件声明且 `menu: true` 的管理页；`AdminLayout.vue` 动态渲染侧栏菜单项，点击后进入懒加载路由 `/admin/plugin-pages/:pluginId/:pageKey`，由 `PluginPageView.vue` 在主内容区通过 iframe 渲染 `frame_url`。宿主页面标题由 `.page-heading` 显示，iframe 内不得重复同名大标题。
- 插件 iframe 必须跟随宿主亮暗主题：`PluginPageView.vue` 在 `frame_url` 附加 `theme=light|dark` 并通过 `postMessage` 同步主题变化；官方插件页面监听 `shorturl:theme` 消息并切换 `data-theme`，同时支持 `prefers-color-scheme`。
- 插件安装后默认禁用；必须完成配置并通过加载校验后才能启用。启用前展示权限清单并让管理员确认；升级后若权限、主机限制或密钥字段定义变化，必须重新确认启用。
- 插件配置 Drawer 由 `config_fields` 生成 `el-form`，密钥不回显且显示“已配置/未配置”；`member_usable` 开关明确说明普通成员是否可使用。测试弹窗展示 `test_connection` 的步骤、状态、耗时和脱敏说明。
- OpenList Explorer 使用 `PluginExplorerDialog.vue`（`el-dialog` + `el-table` + `TablePagination`），通过 `POST /api/plugins/{id}/browse` 浏览 `resource.browse` 插件暴露的实例与目录，支持单文件选择和多选追加为多目标，不在短链表单中手写实例列表。
- 删除仅允许已禁用且未被短链目标或短链规则引用的插件；服务端必须再次返回明确冲突错误，前端用 `ElMessage` 展示。清除插件缓存后关闭该插件运行时并清理解析缓存，页面反馈清除数量。
- 任何插件错误都用 `ElMessage` 或表单校验展示，不把原始上游响应、JSON 配置或密钥渲染到表格单元格。

## 5. ESLint、TypeScript 与构建

- 前端 ESLint 必须使用 `@antfu/eslint-config`，配置文件为 `web/eslint.config.mjs`。
- 前端包管理必须使用 pnpm 10.34.10，锁文件为 `web/pnpm-lock.yaml`，不得新增 `package-lock.json`。
- 不要关闭规则来绕过问题；修复实际代码。当前项目保留的少量规则关闭项不要随意扩大。
- TypeScript 使用 `strict: true`，不引入隐式 `any` 或忽略类型错误。
- `pnpm run build` 必须通过 `vue-tsc --noEmit` 和 Vite 构建。
- 路由继续使用动态 `import()` 懒加载。
- Vite 分包保持：
  - `vendor-vue`
  - `vendor-element-plus`
  - `vendor-echarts`
  - `vendor-axios`
  - 其他 `vendor`
- 不要把构建产物 `web/dist` 或依赖目录提交到 Git。
- 主仓库 Go 模块基线为 Go 1.26（模块 `github.com/lyimoexiao/shorturl`）；官方插件模块使用 Go 1.24 以支持 `//go:wasmexport`，构建插件时需要 Go 1.24 或更高版本。插件仓库的 `plugin.wasm`、`dist/` 和 `*.zip` 不提交 Git。
- Docker 镜像构建使用 `Dockerfile` 多阶段合并 GeoLite2-City、GeoCN 与 GeoLite2-ASN 数据并输出单库；CI 与发布分别由 `.github/workflows/ci.yml`、`.github/workflows/release.yml` 负责。发布 tag 使用 `v*`（当前版本 `v0.0.3`），推送 GHCR 镜像与 GitHub Release 压缩包（Linux/macOS tar.gz 与 Windows zip）；合并后的 GeoIP 数据只进入 Docker 镜像。
- 官方插件仓库同样配置 `.github/workflows/ci.yml` 与 `release.yml`：CI 分插件矩阵执行格式检查、`go vet`、单测、WASM 构建与打包，tag 发布时把全部插件 ZIP 与校验和上传到 Release。

## 6. Git、许可证与推送

- 仓库已初始化 Git，远端 `origin` 指向 `https://github.com/lyimoexiao/shorturl.git`，默认分支 `main`。
- 当前许可证为 MIT + NO CLAUDE License (MITNC-1.0)（SPDX：`LicenseRef-MITNC-1.0`），见仓库根目录 `LICENSE`；不要删除或替换。该许可证基于 MIT 条款并明确排除 Anthropic, PBC 及其关联方，属于 source-available，并非 OSI 开源许可证。
- 官方插件仓库同样采用 MITNC-1.0；Extism Go PDK 的 BSD-3-Clause 声明保留在 `licenses/extism-go-pdk-BSD-3-Clause.txt`，不要移除；不得移除 `LICENSE` 中的 NO CLAUDE 排除条款。
- 提交必须使用全局 Git 配置：

```bash
git config --global user.name
git config --global user.email
```

不要使用 `git -c user.name=...`、`git -c user.email=...` 或仓库级身份覆盖全局配置。

- 提交信息使用 Conventional Commits，且按用户要求只写简短单行，不写正文：
  - `feat: ...`
  - `fix: ...`
  - `refactor: ...`
  - `docs: ...`
  - `chore: ...`
- 一个提交只包含一个目标；提交前检查 `git diff --check` 和 `git diff --cached --stat`。
- 除用户明确要求只保留本地外，完成并验证后提交并推送到 `origin main`。
- 推送前确认 `git status` 不含 `data/`、`.env`、`web/dist/`、`web/node_modules/`、临时文件或无关改动。
- 官方插件仓库使用同一全局 Git 身份、单行 Conventional Commits 和 `main` 分支；推送前确认不包含 `plugin.wasm`、`dist/` 或临时 ZIP。
- 发布时创建并推送 `v*` tag，确认 GitHub Actions 的 CI/Release 工作流通过、GHCR 镜像可拉取且 GitHub Release 资产完整；不要用发布流程提交任何 `.mmdb` 或 GeoIP 数据文件。
- 插件仓库发布时同样创建并推送 `v*` tag，确认 Release 包含全部官方插件 ZIP、各自 `.sha256` 与 `checksums.txt`。

## 7. 验证与交付

### 7.1 必跑命令

修改后端：

```bash
gofmt -w cmd internal
go vet ./...
go test ./...
go test -race ./...
```

发布前额外验证 Windows 交叉编译：

```bash
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /tmp/shorturl.exe ./cmd/server
CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o /tmp/shorturl-arm64.exe ./cmd/server
```

修改前端：

```bash
cd web
pnpm install --frozen-lockfile
pnpm run lint
pnpm run build
```

修改插件宿主或官方插件时，还要在插件仓库对相关插件运行逻辑测试、WASM 构建与 ZIP 打包：

```bash
cd <shorturl-plugins>/plugins/<plugin-id>
go test ./internal/...
./scripts/build.sh
./scripts/package.sh
```

并使用临时 `DATA_DIR`、临时插件 ZIP 和本地假服务做端到端验证，至少覆盖：安装、配置密钥不回显、连接测试、启用、302 跳转 `raw_url`、解析缓存复用、401 自动重登重试、相对地址保留部署前缀、目录/空地址/非法 URL/上游失败、多实例与 Explorer 浏览、主备探测切换、自定义正常状态码、禁用/删除保护、审计操作者和访问日志脱敏；插件规则（`rule.evaluate`）的命中/未命中、静态目标覆盖、清除 Cookie 后放行、同一插件全局守卫跳过、停用/配置不完整/求值异常返回 503 与删除引用保护；以及自定义页面/挑战/中间页/公共短链/多域名插件与 iframe 页面主题。

修改 UI 时增加实际浏览器验证：

- 登录页 / 主布局 / 对应页面
- Passkey 登录与 Passkey 管理页（添加弹窗、删除确认、空状态）
- 亮色与暗色主题
- 表格分页、弹窗、抽屉、开关和空状态
- 1200px 响应式断点

### 7.2 验证边界

- 后端测试使用临时 `DATA_DIR` 和临时数据库，不碰用户开发数据。
- 不把真实密码、Cookie、API Key 写入测试快照、日志或最终回复。
- 没有运行的检查不要声称已通过；若某环境或检查无法运行，在最终回复明确说明。
- UI 修改至少检查亮色和暗色，不能只凭代码判断 Element Plus 组件样式。

## 8. 代码评审清单

- [ ] 变更只覆盖当前目标，没有混入无关重构。
- [ ] 权限、资源归属、输入校验和错误状态正确。
- [ ] 插件管理仅管理员可操作，成员可用由服务端校验，插件解析失败返回通用 503。
- [ ] 插件密钥加密保存且不回显，配置变更、升级、启停、清缓存和删除同步失效运行时、解析缓存与 balancer 状态。
- [ ] 插件出站 HTTP 经过域名白名单、SSRF 防护、无重定向和大小/超时限制；解析结果 URL 和访问日志已校验/脱敏。
- [ ] 短链域名按 `(domain, code)` 唯一并保留非默认端口；解析先域名后通用回退，域名负缓存与短链缓存失效同步，绑定域名创建经 `domain.registry` 校验。
- [ ] 首页 `/`、403/404/503 插件页面、挑战验证 Cookie、插件公开/管理 HTTP 与 `links.write` 创建短链均经过宿主校验和脱敏；仅管理员路由不得暴露给公开插件路由。
- [ ] 插件 `admin_pages` 菜单、iframe 主题同步、`list` 字段与嵌套密钥表单、资源浏览 Explorer 均按 Element Plus 规范实现，不重复页面主标题。
- [ ] 审计记录包含实际操作者和必要详情。
- [ ] Passkey：挑战一次性且 5 分钟过期、RP ID/Origin/HTTPS/IP 校验正确、UV 与可发现凭据生效、登录失败不泄露账号状态、凭据公钥不回显、删除用户级联清理凭据与挑战、审计记录正确。
- [ ] 缓存失效和 balancer 状态重置与写入操作同步。
- [ ] 系统设置经过范围校验并立即刷新运行时、缓存容量/TTL、清理周期和探测健康状态；单链缓存 TTL 在编辑与快速启停时不丢失。
- [ ] 客户端 IP 来源、访问日志开关/采样、会话滑动续期和密码最小长度均按运行时设置执行，前后端行为一致。
- [ ] 前端使用 Element Plus 表单、表格、分页、弹窗和抽屉规范。
- [ ] 中文 `ElConfigProvider` 仍生效。
- [ ] 固定左侧栏、无顶部 Header、标题只在主内容一次。
- [ ] 短链表单仍是右侧 `el-drawer`，规则编辑器不是 JSON 文本框。
- [ ] 操作审计显示用户、详情用弹窗、日志序号倒序；访问记录和操作审计使用服务端分页。
- [ ] 访问记录与操作审计的手动清理仅管理员可用，清理操作写入审计，清理审计后保留本次清理记录。
- [ ] 访问记录“国家地区”列与筛选支持到区县，GeoCN 优先覆盖中国大陆且 GeoLite2 全球兜底；ASN、网络组织、ISP 合并正确且不覆盖地域；Docker 镜像默认加载合并库，仓库与 Release 不包含 `.mmdb`。
- [ ] 访问记录、操作审计和登录会话的 IP 可点击，IP 归属弹窗包含 ASN、运营商、网络组织，鉴权/参数校验/503 行为正确。
- [ ] CI 覆盖 Go/前端检查与 Docker 冒烟；`v*` 发布流程可生成 Linux/macOS/Windows 压缩包与 `checksums.txt`，并推送 GHCR 多架构镜像。
- [ ] 插件仓库 CI 通过，tag 发布包含全部插件 ZIP 与校验和。
- [ ] 插件表单由 Schema 驱动，没有 JSON 文本编辑；启用确认、测试弹窗、密钥配置和删除保护符合 Element Plus 规范。
- [ ] 亮暗主题、侧栏底部切换按钮和图表配色正常。
- [ ] 没有滥用 `ElAlert`，没有原生弹窗。
- [ ] `pnpm run lint`、`pnpm run build`、必要的 Go 检查（含 `go test -race ./...`）通过。
- [ ] 六个官方插件（OpenList、自定义页面、验证挑战、中间页、公共短链、多域名短链）单测、WASM 构建和 ZIP 打包通过。
- [ ] 文档、README 与当前实现一致。
- [ ] 提交只含预期文件，使用全局 Git 配置，提交信息为简短单行 Conventional Commit。
