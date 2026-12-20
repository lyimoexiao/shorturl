# ShortURL 插件生态与动态目标

本文记录 ShortURL 插件体系的当前实现、契约边界和后续路线。当前行为以 [开发文档](development.md) 和源码为准；未完成能力明确列在“后续路线”中，不属于现有功能。

官方插件仓库：[lyimoexiao/shorturl-plugins](https://github.com/lyimoexiao/shorturl-plugins)。

## 1. 状态总览

| 阶段 | 状态 | 说明 |
| --- | --- | --- |
| Phase 0 契约与验证 | 已完成 | 固化 Manifest、插件包、`target.resolve` 输入输出、宿主 HTTP 能力、资源限制与许可证 |
| Phase 1 核心插件与 OpenList 闭环 | 已完成 | 插件宿主、密钥加密、生命周期、管理 API/页面、短链插件目标、OpenList 官方插件 |
| Phase 2 宿主扩展与安全加固 | 已完成 | 多实例/列表字段/嵌套密钥、资源浏览 Explorer、页面渲染、请求守卫、人机验证、插件规则求值（`rule.evaluate`）、插件建链、域名注册、插件页面 iframe 与六个官方插件已实现；插件解析失败负缓存、熔断与密钥轮换未实现 |
| Phase 3 生态扩展 | 规划中 | 签名/市场、插件 SDK、更多扩展点、异步事件与第三方开发者文档 |

## 2. 目标与边界

### 2.1 目标

- 保持核心短链、规则、负载均衡、探测、审计和统计稳定，把外部服务解析逻辑隔离到可独立发布和升级的插件中。
- 支持静态 URL 与插件动态目标混合使用；跳转时先在请求链路内解析插件目标，再执行请求守卫并返回最终地址。
- 通过 Extism WASM 沙箱运行官方与后续第三方同步插件，默认最小权限，限制网络、密钥、超时、内存和响应大小。
- 插件安装、配置、启停、测试、升级、清缓存和删除全部在 Element Plus 管理后台完成，表单由 Manifest 驱动，禁止手写 JSON。
- 支持插件提供的首页、403/404/503 页面、人机验证、中间页、公共短链创建、多域名短链、资源浏览管理页与后台 iframe 页面。
- 官方插件（OpenList、自定义页面、验证挑战、中间页、公共短链、多域名短链）统一走 ShortURL 的规则、多目标、探测、访问记录和审计体系。

### 2.2 非目标与当前不做的事

- 不在核心进程中加载任意原生 Go `.so` / `.dll` 插件。
- 不向插件暴露 `*gorm.DB`、原始 `*http.Request`、浏览器 Cookie、Authorization 头、进程环境变量或任意文件系统。
- 不复制、链接或内嵌 OpenList 源码；OpenList 使用 AGPL-3.0，集成只通过公开 HTTP API。
- 当前不提供插件市场、在线脚本执行、插件签名/自动更新、跨重启持久 KV、SQLite Outbox/Webhook 或语言无关 SDK。

## 3. 总体架构

```text
短链请求 / 后台操作
        │
        ▼
短链核心（规则、目标选择、探测、缓存、审计、统计）
        │
        ▼
internal/plugin 宿主（Manifest、权限、密钥、WASM 运行时、缓存、生命周期）
        │
        ├── Extism + Wazero（受控 WASM 沙箱）
        ├── 扩展导出：target_resolve / rule_evaluate / page_render / request_guard / challenge_verify / browse_list / http_handle
        ├── shorturl_http 宿主函数（白名单出站 + SSRF 防护）
        ├── shorturl_create_link 宿主函数（links.write 权限 + 域名/唯一性校验）
        ├── 运行时配置注入（按权限提供普通配置与密钥）
        └── 插件运行时变量（内存 KV，受 max_var_bytes 限制）
                │
                ▼
外部服务 / 浏览器页面 / 后台 iframe
```

仓库边界：

| 仓库 | 职责 |
| --- | --- |
| `lyimoexiao/shorturl` | 短链核心、插件宿主、Manifest/ABI 校验、管理后台、审计、缓存和探测 |
| `lyimoexiao/shorturl-plugins` | 官方插件源码、Manifest、构建/打包脚本、CI 与 Release 发布流程 |

主仓库模块路径为 `github.com/lyimoexiao/shorturl`，插件仓库不得导入 `github.com/lyimoexiao/shorturl/internal/...`。宿主与插件只通过 Extism 导出函数、JSON 输入输出、`shorturl_http` 与 `shorturl_create_link` 宿主函数通信。

## 4. 当前 ABI 与 Manifest 契约

### 4.1 Manifest

Manifest 文件为插件包根目录的 `manifest.json`，当前版本：

- `manifest_version`: 必须为 `1`
- `api_version`: 必须为 `"1"`
- `runtime`: 必须为 `"wasm"`
- `id`: 3–64 位小写字母、数字、点、下划线或连字符，建议使用反向域名式稳定 ID，例如 `official.openlist`
- `version`: SemVer，例如 `0.1.0`
- `entrypoint`: 顶层 `.wasm` 文件名，例如 `plugin.wasm`
- `entrypoint_sha256`: 可选 64 位十六进制摘要；提供时必须与实际 WASM SHA-256 一致，宿主会计算并写入规范化 Manifest
- `extensions`: 至少声明一个已支持扩展：`target.resolve`、`rule.evaluate`、`page.render`、`request.guard`、`challenge.verify`、`resource.browse`、`http.handle`、`domain.registry`
- `permissions`: 可声明 `http.request`、`secrets.read`、`kv.readwrite`、`request.read`、`links.write`
- `allowed_hosts`: 固定主机或 `http(s)` origin 列表，最多 64 项
- `allowed_host_fields`: 引用字符串字段或 `列表字段.子字段` 作为出站 origin 白名单，最多 64 项
- `allow_private_network_field`: 引用布尔配置字段，决定是否允许访问受信私网/loopback
- `secret_fields`: 宿主从 `config_fields`（顶层及列表条目）的 `secret: true` 字段自动规范化生成，包含嵌套路径 `列表字段.条目标识.子字段`
- `config_fields`: 插件实例配置 Schema，最多 64 项
- `target_fields`: 短链目标配置 Schema，最多 64 项
- `rule_fields`: 插件规则配置 Schema，最多 64 项；随插件规则在短链规则编辑器中渲染，不允许 `secret`
- `admin_pages`: 可选管理页面声明，最多 8 项；每项含 `key`、`title`、`route`、`menu`、`description`
- `limits`: 运行时资源限制

约束：

- 声明 `http.request` 时必须同时声明 `allowed_hosts` 或 `allowed_host_fields`。
- 声明 `allowed_host_fields` / `allow_private_network_field` 时必须声明 `http.request`。
- `challenge.verify` 依赖 `request.guard` 或 `rule.evaluate`；`request.guard` 与 `rule.evaluate` 依赖 `request.read`；`admin_pages` 依赖 `http.handle`；`domain.registry` 要求配置字段 `domains` 为 `list` 且条目含必填非密钥字符串字段 `domain`。
- 声明任一 `secret` 配置字段（含列表条目）时必须声明 `secrets.read`；目标字段与规则字段不允许标记为密钥。
- 字段类型支持 `string`、`number`、`integer`、`boolean`、`select`、`list`；字符串可配置 `format: "uri"`、`pattern`、`rows`，数字可配置 `min`/`max`，下拉必须提供非空且不重复的 `options`。
- `list` 字段仅用于 `config_fields`/`target_fields`/`rule_fields` 顶层（不可嵌套列表），必须声明 `item_fields` 与 `item_key_field`（引用必填非密钥字符串子字段），可选 `min_items`/`max_items`（0–32）；条目键在列表内唯一，配置字段的条目内允许 `secret` 子字段。
- 每组字段最多 64 项，下拉选项最多 64 项，允许主机条目最多 64 项，扩展/权限最多各 16 项；字段标签最多 100 字符，描述最多 2000 字符，占位符最多 200 字符，正则最多 512 字符。
- 默认限制：`timeout_ms` 100–10000（默认 2000）、`memory_mb` 16–256（默认 64）、`max_http_response_bytes` 64 KiB–8 MiB（默认 1 MiB）、`max_var_bytes` 16 KiB–4 MiB（默认 1 MiB）。
- 未知顶层 Manifest 字段会被拒绝，避免契约漂移。

### 4.2 插件包

- 插件包为 ZIP，最大 32 MiB，最多 32 个非目录条目。
- 只允许顶层文件名；包含 `/`、`\`、`..` 或重复条目的包会被拒绝。
- 根目录必须包含 `manifest.json` 和 Manifest 指定的入口 `.wasm`。
- Manifest 最大 512 KiB，WASM 入口最大 24 MiB；入口必须以 `\x00asm` 开头。
- 宿主只写入规范化后的 `manifest.json` 和入口 `.wasm`，保存到 `PLUGIN_DIR/<id>/<version>-<wasm_hash前12位>/`。

### 4.3 插件导出

插件使用 Extism PDK（当前官方插件使用 `github.com/extism/go-pdk v1.1.3`）并导出：

```text
target_resolve() -> JSON
rule_evaluate() -> JSON
page_render() -> JSON
request_guard() -> JSON
challenge_verify() -> JSON
browse_list() -> JSON
http_handle() -> JSON
test_connection() -> JSON
```

按 Manifest `extensions` 启用对应导出；`test_connection` 所有插件均可实现。各导出通过 `pdk.InputJSON` / `pdk.OutputJSON` 交换 JSON。

#### target.resolve

输入包含 `target_config` 与可选 `context`；`context` 仅当声明 `request.read` 时提供，白名单字段为 `link_code`、`code`、`target_url`、`country_code`、`client_ip`、`user_agent`、`referer`、`path`、`method`、`host`、`base_url`，不包含 Cookie、Authorization 或原始请求体。

- 插件通过 `pdk.GetConfig(key)` 读取 Manifest `config_fields` 中的普通配置和已授权密钥。
  - 列表字段配置以 JSON 字符串形式注入；嵌套密钥按 `pdk.GetConfig("列表字段.条目标识.子字段")` 读取。
- 输出：

```json
{
  "ok": true,
  "target_url": "https://cdn.example.com/file.zip?sign=...",
  "cache_ttl_seconds": 60,
  "metadata": {
    "provider": "openlist"
  }
}
```

失败输出使用 `ok: false`、`error_code` 和脱敏后的 `message`。宿主会再次校验 `target_url` 必须为 `http`/`https`、有 Host、无凭据；解析缓存 TTL 会被限制在 0–3600 秒，默认 60 秒，0 表示不缓存。插件不能自行写 HTTP 响应、指定状态码、修改访问日志或绕过规则。

#### page.render

输入 `{"page": "home|forbidden|not_found|error", "context": {...}}`。页面上下文包含 `page`、`status`、`code`、`path`、`host`、`base_url`、`message`，并可按 `request.read` 追加白名单请求字段。输出 `{ok, handled, html, message}`；`handled=false` 时宿主继续回退纯文本响应。HTML 最大 512 KiB、必须为 UTF-8 且非空，渲染前宿主会对已知密钥脱敏。

#### request.guard

输入 `{context}`，额外提供 `plugin_id`、`clearance`（验证通过 Cookie 是否有效）、`challenge_endpoint` 与 `plugin_base_path`。输出 `{action: "allow"|"page"|"deny"|"error", html, message}`：`page` 直接返回 200 HTML，`deny` 映射为 403 并可带脱敏消息，`error` 使跳转返回 503。多个守卫插件按启用顺序执行，任一非 `allow` 立即终止。短链存在某插件的 `rule.evaluate` 规则时，该短链跳过同一插件的全局 `request.guard`，避免验证挑战等能力重复触发。

#### rule.evaluate

输入 `{rule_config, context}`。`rule_config` 必须符合 Manifest `rule_fields`，宿主会补齐默认值并校验类型、范围、正则和列表条目；插件配置必须完整且已启用。`context` 与 `request.guard` 相同（按 `request.read` 白名单过滤，并注入 `plugin_id`、`clearance`、`challenge_endpoint`、`plugin_base_path`），规则求值阶段尚未确定目标，因此不包含 `target_url`。

输出 `{action: "allow"|"deny"|"page"|"error", matched, html, message}`：

- `allow`：继续求值后续规则；`matched: true` 且规则配置了合法静态 `target_url` 时覆盖基础路由目标。
- `deny`：立即返回 403，可携带脱敏后的 `message`。
- `page`：返回 200 HTML；`matched: true` 且规则配置了 `target_url` 时将其写入访问记录。
- `error`：返回 503；插件停用、配置不完整、Schema 校验失败或求值异常同样安全失败为 503。

`matched` 仅在动作是 `allow`/`page` 且为 `true` 时参与 `target_url` 覆盖，未命中不得覆盖基础路由结果。同一短链配置了某插件的规则后，该短链跳过同一插件的全局 `request.guard`，其他短链不受影响。HTML 与消息会校验大小上限、UTF-8 并对已知密钥脱敏。

#### challenge.verify

输入 `{token, context}`，输出 `{ok, clearance_ttl_seconds, error_code, message}`。仅在插件声明 `challenge.verify` 且启用时可用；宿主将 TTL 限制为 60–86400 秒，签发 HMAC-SHA256 Cookie（绑定插件 ID 与配置修订号），验证通过后浏览器重试原短链。验证接口为 `POST /__shorturl/challenge/verify`。

#### resource.browse

输入 `{source, path, page, page_size}`，输出 `{ok, sources, source, path, parent, entries, total, page, page_size}`。`sources` 为 `{id, label}`，`entries` 为 `{name, path, is_dir, size, modified}`；宿主限制来源最多 32 个、路径 4096 字节、单页最多 100 条、单次条目最多 200 条，并将目录设为不可选、文件设为可选，用于前端 Explorer 选择文件目标。

#### http.handle

输入 `{method, path, query, body, content_type, context}`。上下文只包含 `plugin_id`、`plugin_base_path`、`admin`、`host`、`request_host`、`base_url` 及可选白名单请求字段，**不包含**用户 ID、用户名或角色；`admin` 仅在 `/__shorturl/admin/plugins/{id}/*` 管理员路由下为 `true`。管理路由的审计操作者由宿主上下文另行传递，插件无法伪造。

输出 `{ok, status, content_type, body, cache_control, error_code, message}`；状态码必须在 200–499，Content-Type 只允许 `text/html`、`application/json`、`text/plain`，响应体最大 512 KiB。插件若提供管理页面或管理接口，必须检查 `context.admin` 并拒绝公开路由访问。

#### test_connection

`test_connection` 输出：

```json
{
  "ok": true,
  "steps": [
    {
      "name": "ping",
      "ok": true,
      "message": "连接成功",
      "duration_ms": 3
    }
  ]
}
```

宿主记录测试时间、步骤和脱敏后的错误信息；测试请求可以带 `target_config`，用于额外验证目标路径解析。

### 4.4 宿主 HTTP 能力

`http.request` 通过 Extism 宿主函数 `shorturl_http` 提供，插件传入和接收 JSON：

```json
{
  "method": "GET",
  "url": "https://openlist.example.com/api/fs/get?path=...",
  "headers": {},
  "body": "",
  "timeout_ms": 2000
}
```

强制约束：

- 只允许 `GET`、`POST`、`HEAD`。
- 请求体最大 256 KiB，请求头最多 32 个；禁止 `Host`、`Cookie`、`Proxy-Authorization`、连接相关头等。
- URL 必须为 `http`/`https`，禁止 userinfo；目标必须命中 `allowed_hosts` 或配置字段给出的 origin。
- 不跟随重定向，不读取 `Set-Cookie`，不转发浏览器 Cookie 或原始请求头。
- 连接前解析 DNS 并校验所有结果 IP；默认拒绝 loopback、私网、CGNAT、组播、未指定和特殊用途地址。开启受信内网字段后允许私网/loopback，但 link-local、云元数据地址始终拒绝。
- 响应体大小不能超过 Manifest `max_http_response_bytes`；单次请求超时范围 100–10000 ms。
- 出站详细错误不会直接返回给短链访问者；管理测试页只显示脱敏后的诊断。

### 4.4.1 插件建链能力

`links.write` 通过 Extism 宿主函数 `shorturl_create_link` 提供，插件传入 JSON：

```json
{
  "code": "",
  "code_length": 7,
  "destination_url": "https://example.com/target",
  "domain": "go.example.com",
  "active": true,
  "expires_at": null,
  "cache_ttl_seconds": 0
}
```

返回 `{ok, id, code, domain, error_code, message}`。宿主强制校验：

- 插件必须已启用、配置完整且声明 `links.write`；`destination_url` 必须为合法 `http(s)` 地址；短码符合 `[A-Za-z0-9_-]{2,64}`，留空时生成随机的 4–64 位短码；`cache_ttl_seconds` 范围 0–86400；域名经 `linkutil.NormalizeDomain` 规范化，若启用了 `domain.registry` 插件则只允许注册域名。
- `(domain, code)` 唯一冲突返回 `error_code = "conflict"`；创建成功后立即清理对应短链缓存与 `linkmiss` 负缓存。
- 通过 `/__shorturl/admin/plugins/...` 管理路由调用时，宿主使用该管理请求的当前用户写入操作审计；公开路由不写用户审计。插件不能传入或伪造操作者。

### 4.5 密钥

- 插件密钥字段通过 `PluginSecret` 单独保存，使用 AES-256-GCM（版本前缀 `v1:`）。
- 主密钥来自 `SHORTURL_SECRET_KEY`；未配置时宿主在 `DATA_DIR/secret.key` 生成 32 字节随机密钥（权限 `0600`）。
- 未授予 `secrets.read` 时，宿主在加载运行时前移除全部密钥配置。
- 管理 API 只返回 `secret_configured`（包含 `列表字段.条目标识.子字段` 嵌套路径）；配置更新留空保持原密钥，可显式清除已配置的非必需密钥；列表条目被删除或改键时其旧密钥会被清理。
- 已实现运行期静态密钥与文件密钥；密钥轮换、KMS/Vault 接入尚未实现。

## 5. 动态目标与解析流程

### 5.1 目标模型

`Link.TargetsJSON` 当前保存静态/插件联合数组：

```json
[
  {
    "type": "plugin",
    "plugin_id": "official.openlist",
    "config": { "instance": "primary", "path": "/downloads/demo.zip" },
    "weight": 1
  },
  {
    "type": "url",
    "url": "https://backup.example.com/demo.zip",
    "weight": 1
  }
]
```

兼容规则：

- 缺少 `type` 且 `url` 非空的历史目标按 `type = "url"` 读取。
- 存在静态目标时 `destination_url` 保存第一个静态目标；纯插件目标允许 `destination_url` 为空。
- 静态目标按 URL 去重；插件目标按 `plugin_id` + 规范化配置摘要去重。
- 规则中的 `target_url` 覆盖仍只接受静态 `http`/`https` 地址；规则不能直接引用插件目标 ID。

### 5.2 当前解析顺序

1. 规范化请求域名并按 `(domain, code)` 读取短链缓存/数据库（域名短链优先，未命中回退通用短链 `domain = ""`）；检查启停和过期；使用 `page.render` 的 `forbidden` / `not_found` / `error` 页面渲染对应错误。
2. 获取 GeoIP 国家并按优先级执行内置规则与 `rule.evaluate` 插件规则；`deny` 或 allow 列表未命中返回 403，`page` 返回 200 HTML，`error`/异常返回 503；被拒绝或返回页面的请求不触发目标插件。
3. 命中带静态 `target_url` 的最高优先级规则（含 `matched: true` 的插件规则）时确定目标，否则使用 `balancer` 选择静态或插件目标；若需要探测，插件目标先通过解析缓存得到最终 URL，再执行统一 HEAD/GET 探测。
4. 选中插件目标后再次从解析缓存或插件运行时取得地址；校验 URL 失败返回 503。
5. 执行 `request.guard` 插件链（如验证挑战、中间页），跳过已由当前短链规则接管的插件：`allow` 继续，`page` 直接返回 200 HTML，`deny` 返回 403，`error` 返回 503。
6. 通过后返回 302；插件解析地址的 query 值全部脱敏为 `***` 后写入访问记录，记录请求域名、状态、地域与客户端信息。
7. 解析或守卫失败时返回通用 503（或插件拒绝的 403 页面），不向访问者泄露上游状态、路径或凭据。

### 5.3 解析缓存与并发

- 缓存键：`target:resolve:<plugin_id>:<plugin_version>:<config_revision>:<sha256>`。
- 摘要包含规范化目标配置；仅当插件有 `request.read` 权限时分页/访客相关上下文才进入摘要。OpenList 未声明该权限，因此不同访客和短链可跨请求复用同一 OpenList 路径的解析结果。
- 相同缓存键的并发未命中由 `singleflight` 合并；单插件运行时内调用串行化，避免 Extism 实例并发冲突。
- 只缓存成功且通过 URL 校验的结果；当前不缓存失败结果，也没有负缓存/熔断。
- 插件配置变更、升级、启停、删除、手动清缓存会关闭运行时（清空 token 等变量）并删除该插件解析缓存；链接/全局缓存清理范围见开发文档。

## 6. 生命周期、权限与审计

### 6.1 生命周期

安装 → 配置 → 测试 → 启用 → 运行 → 禁用 → 升级 / 删除。

- 安装后默认禁用，必须配置完整并通过加载校验后才能启用。
- 启用前管理界面展示权限列表并确认。
- 升级需同插件 ID；保留仍存在的非敏感配置和密钥字段；若权限、主机限制或密钥字段定义变化，升级后自动禁用并要求重新启用确认。
- 停用关闭运行时并清理解析缓存；删除要求已禁用且无短链目标或规则引用，删除密钥记录和包目录。
- 后台操作：安装、升级、配置、启停、测试、清缓存、删除均写入操作审计，记录实际操作者和资源 ID，不记录密钥值和原始 password 值。

### 6.2 权限

- 插件管理接口仅管理员可用。
- `/api/plugins/available` 对已登录用户返回已启用插件；普通成员只会看到 `member_usable = true` 的插件。
- `GET /api/plugins/pages` 仅管理员可用；公开插件 HTTP 与管理插件 HTTP 严格分离，管理页面 iframe 只能由管理员路由加载。
- 插件默认不对成员开放；管理员可在插件配置中开启“成员可用”。
- 服务端在创建/更新短链时再次检查插件启用状态、配置完整性、成员可用权限和字段 Schema（含插件目标的 `target_fields` 与插件规则的 `rule_fields`），不依赖前端隐藏。
- `links.write` 是高风险权限：插件只能通过宿主函数创建普通单目标短链，不能修改/删除已有短链或访问其他用户数据；管理路由创建时由宿主写入实际操作用户的审计记录。

## 7. 官方插件

官方插件仓库：[`lyimoexiao/shorturl-plugins`](https://github.com/lyimoexiao/shorturl-plugins)，仓库采用 MIT + NO CLAUDE License (MITNC-1.0)；WASM 静态链接的 Extism Go PDK 使用 BSD-3-Clause，许可证文本随仓库 `licenses/extism-go-pdk-BSD-3-Clause.txt` 提供。所有插件均为独立实现，不与上游服务存在隶属、合作或背书关系；详细配置与行为见各插件 README 及 [开发文档](development.md)。

| 插件 ID | 版本 | 扩展 | 能力摘要 |
| --- | --- | --- | --- |
| `official.openlist` | 0.2.0 | `target.resolve`、`resource.browse` | 多实例 `instances` 列表（每实例独立密钥）、多文件目标解析、Explorer 目录浏览 |
| `official.custom-pages` | 0.1.0 | `page.render` | 自定义默认页 `/`、403、404、503 页面，支持占位符与暗色主题 |
| `official.challenge` | 0.2.0 | `request.guard`、`challenge.verify`、`rule.evaluate` | Cloudflare Turnstile / Google reCAPTCHA v2；全局守卫按短码、UA、Referer、国家地区触发，规则模式通过 `rule_fields` 独立配置条件 |
| `official.interstitial` | 0.1.0 | `request.guard` | 按短码、UA、Referer、国家地区展示倒计时中间页 |
| `official.public-links` | 0.1.0 | `page.render`、`http.handle` | 默认页公共短链创建表单 + 插件专属接口；按当前域名创建，与多域名插件兼容 |
| `official.multidomain` | 0.1.0 | `http.handle`、`domain.registry` | 多域名独立短码空间；`admin_pages` 后台页面（iframe）；同短码跨域名互不冲突 |

共同约束：

- 列表配置字段以 `list` Schema 驱动可视化编辑；嵌套密钥通过 `pdk.GetConfig("列表字段.条目标识.子字段")` 获取，管理接口仅返回已配置状态。
- 每个插件使用 `//go:wasmexport` 导出对应扩展函数；`build.sh` 运行单测并以 `GOOS=wasip1 GOARCH=wasm` 构建 `plugin.wasm`，`package.sh` 生成 `dist/<plugin-id>-<version>.zip` 与 `.sha256`。
- 插件仓库 `.github/workflows/ci.yml` 在 `main` 推送和 Pull Request 上对六个插件分别执行 `gofmt` 检查、`go vet`、`go test`、WASM 构建与 ZIP 打包；`.github/workflows/release.yml` 在推送 `v*` tag 时重新打包全部插件，并将所有 `dist/*.zip`、各自 `.zip.sha256` 与汇总 `checksums.txt` 发布到该 tag 的 GitHub Release。
- OpenList 插件 token 只保存在运行时变量中；`raw_url` 解析、401/403 重登重试、相对地址基址补全与路径编码规则保持不变。当前不支持 `/@s` 分享路径、受保护路径密码或 `forward_client_ip`。
- 带后台页面的插件必须校验 `context.admin`，并通过宿主 `admin_pages` 注册菜单；iframe 页面应跟随宿主主题且不重复页面主标题。

## 8. 当前管理 API 与界面

### 8.1 已实现 API

| 方法与路径 | 权限 | 说明 |
| --- | --- | --- |
| `GET /api/plugins/available` | 已登录 | 返回已启用且当前用户可用的插件及 `target_fields` / `rule_fields` Schema |
| `GET /api/plugins/pages` | 管理员 | 返回已启用插件的管理页面与 `frame_url` |
| `GET /api/plugins` | 管理员 | 插件列表、状态、权限、配置 Schema 和密钥配置状态 |
| `POST /api/plugins/install` | 管理员 | multipart 上传字段 `package` 安装插件 |
| `POST /api/plugins/{id}/upgrade` | 管理员 | multipart 上传同 ID 新包升级 |
| `PUT /api/plugins/{id}/config` | 管理员 | 保存非敏感配置、`member_usable` 和 `clear_secret_fields` |
| `POST /api/plugins/{id}/enable` | 管理员 | 校验配置并加载后启用 |
| `POST /api/plugins/{id}/disable` | 管理员 | 停用并清理运行时/解析缓存 |
| `POST /api/plugins/{id}/test` | 管理员 | 运行连接测试，可带 `target_config` |
| `POST /api/plugins/{id}/browse` | 已登录（非管理员需 `member_usable`） | 浏览 `resource.browse` 资源列表与目录 |
| `POST /api/plugins/{id}/cache/clear` | 管理员 | 清理该插件运行时和解析缓存 |
| `DELETE /api/plugins/{id}` | 管理员 | 仅允许删除已禁用且无短链目标或规则引用的插件 |
| `POST /__shorturl/challenge/verify` | 公开 | 校验挑战 token 并签发宿主清除 Cookie |
| `/__shorturl/plugins/{id}/*` | 公开 | 插件公开 HTTP（`admin=false`） |
| `/__shorturl/admin/plugins/{id}/*` | 管理员 | 插件管理 HTTP（`admin=true`，携带审计操作者） |

### 8.2 管理页面

[`web/src/components/PluginsView.vue`](../web/src/components/PluginsView.vue) 已实现：

- 懒加载路由 `/admin/plugins`，仅管理员可见。
- `el-table` + `TablePagination` + `v-loading` + `el-empty`；启用状态用 `el-switch`，切换前确认权限。
- 安装/升级使用 `el-dialog` + `el-upload`；配置使用右侧 `el-drawer`；测试结果使用 `el-dialog` + 步骤表格；删除/清缓存使用 `ElMessageBox.confirm`。
- 配置表单由 `config_fields` 生成 `el-form` + `FormInstance` + `FormRules`；`PluginFieldControl.vue` 映射到 `el-input`、`el-input-number`、`el-switch`、`el-select`，`PluginListField.vue` 处理 `list` 字段的增删、排序和条目校验，不暴露 JSON 编辑。
- 密钥字段（含 `列表字段.条目标识.子字段`）仅显示“已配置/未配置”，留空保持当前值；已配置的非必需密钥可勾选清除，已配置的必填密钥不强制重新输入。
- 短链 Drawer 中每条目标可选择静态 URL 或插件目标，插件目标由 `target_fields` 自动生成可视化表单，并通过 `PluginExplorerDialog.vue` 浏览 `resource.browse` 资源选择文件。
- 短链规则编辑器可选择声明 `rule.evaluate` 的插件规则，由 `rule_fields` 生成 Element Plus 可视化字段并挂载外层 `el-form` 校验，不暴露 JSON 编辑。
- 插件管理菜单通过 `AdminLayout.vue` 动态渲染，点击进入 `/admin/plugin-pages/:pluginId/:pageKey`，由 `PluginPageView.vue` 在同源 iframe 中渲染并同步亮暗主题。

### 8.3 缓存与审计

- 缓存页区分“短链”和“插件解析”缓存键，支持刷新和全局清除；插件页提供按插件清理缓存。
- 操作审计记录插件管理操作和实际操作者；详情通过“查看详情”弹窗展示，不在表格中直接堆 JSON。
- 访问记录继续倒序编号、分页展示；目标地址 query 值脱敏。
- 插件仓库发布由独立 CI/Release 完成，主仓库发布不打包插件 ZIP；插件包由管理员在后台安装或升级。

## 9. 后续路线

### 9.1 近期加固（原 Phase 2 剩余项）

- 为插件目标解析失败增加短时负缓存、实例级熔断和半开探测，避免上游故障放大（当前 `linkmiss` 仅用于短链域名回退，不缓存插件失败）。
- 增加按插件/目标的故障诊断指标（解析耗时、缓存命中、失败类型），同时保持签名 URL 和凭据脱敏。
- 支持规则引用目标 ID（包括插件目标），保留现有静态 `target_url` 兼容。
- 完善密钥轮换与旧版本密文兼容，评估环境变量引用或外部密钥管理。
- 评估 OpenList `/@s` 分享路径、受保护路径密码和显式 `forward_client_ip`。
- 为插件管理页面增加更严格的内容安全策略（CSP）与可选沙箱属性，评估插件声明式表单页能力。
- 补充官方插件版本兼容矩阵与升级说明。

### 9.2 生态扩展（原 Phase 3）

- 插件签名校验、官方插件目录和安装/升级兼容提示。
- 语言无关 ABI 文档与 Go SDK，开放第三方 WASM 插件开发与契约测试工具。
- 实现 `link.validate`、`route.select`、`probe.check` 等新扩展点，并提升 `api_version`。
- 使用 SQLite Outbox + 后台 worker 提供 `access.observe`、Webhook 和告警等非关键路径扩展。
- 在威胁模型、资源隔离和签名机制成熟后再开放第三方插件上架。

## 10. Agent 实施约束

- 修改插件行为前先阅读 [开发文档](development.md)；任何 ABI、权限、状态、缓存或 UI 行为变化必须同步更新本文和 README。
- 插件逻辑留在 `internal/plugin` 与独立插件仓库；不要在 `internal/httpapi` 写 OpenList 特判，也不要让 `internal/balancer` 直接依赖插件运行时。
- 新增插件能力必须声明明确权限并经过宿主实现；不得给插件开放原始请求、数据库、文件系统或进程环境。
- 插件 `http_handle` 必须检查 `context.admin` 以保护管理接口；插件页面 iframe 必须跟随宿主亮暗主题且不重复页面主标题。
- 密钥、token、Cookie、API Key 和签名下载地址不得写入日志、审计详情、访问记录、测试快照或提交。
- 所有管理表单必须由 Schema 驱动并使用 Element Plus 可视化控件，禁止 JSON 文本框；保留固定侧栏、中文 locale、右侧 Drawer、表格分页和亮暗主题。
- 提交使用全局 Git 配置和简短单行 Conventional Commits，完成验证后推送远端。
