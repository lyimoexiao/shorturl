# ShortURL 插件生态与动态目标

本文记录 ShortURL 插件体系的当前实现、契约边界和后续路线。当前行为以 [开发文档](development.md) 和源码为准；未完成能力明确列在“后续路线”中，不属于现有功能。

官方插件仓库：[lyimoexiao/shorturl-plugins](https://github.com/lyimoexiao/shorturl-plugins)。

## 1. 状态总览

| 阶段 | 状态 | 说明 |
| --- | --- | --- |
| Phase 0 契约与验证 | 已完成 | 固化 Manifest、插件包、`target.resolve` 输入输出、宿主 HTTP 能力、资源限制与许可证 |
| Phase 1 核心插件与 OpenList 闭环 | 已完成 | 插件宿主、密钥加密、生命周期、管理 API/页面、短链插件目标、OpenList 官方插件 |
| Phase 2 探测与安全加固 | 部分完成 | 静态/插件混合多目标、插件目标健康探测、可配置状态码、成员可用、按插件清缓存已实现；负缓存、熔断、密钥轮换等未实现 |
| Phase 3 生态扩展 | 规划中 | 签名/市场、插件 SDK、更多扩展点、异步事件与第三方开发者文档 |

## 2. 目标与边界

### 2.1 目标

- 保持核心短链、规则、负载均衡、探测、审计和统计稳定，把外部服务解析逻辑隔离到可独立发布和升级的插件中。
- 支持静态 URL 与插件动态目标混合使用；跳转时先在请求链路内解析插件目标，再返回最终地址。
- 通过 Extism WASM 沙箱运行官方与后续第三方同步插件，默认最小权限，限制网络、密钥、超时、内存和响应大小。
- 插件安装、配置、启停、测试、升级、清缓存和删除全部在 Element Plus 管理后台完成，表单由 Manifest 驱动，禁止手写 JSON。
- OpenList 作为首个官方插件，将配置的 OpenList 文件路径解析为下载直链，统一走 ShortURL 的规则、多目标、探测、访问记录和审计体系。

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
        ├── shorturl_http 宿主函数（白名单出站 + SSRF 防护）
        ├── 运行时配置注入（按权限提供普通配置与密钥）
        └── 插件运行时变量（内存 KV，受 max_var_bytes 限制）
                │
                ▼
OpenList HTTP API / 后续受支持的插件上游
```

仓库边界：

| 仓库 | 职责 |
| --- | --- |
| `lyimoexiao/shorturl` | 短链核心、插件宿主、Manifest/ABI 校验、管理后台、审计、缓存和探测 |
| `lyimoexiao/shorturl-plugins` | 官方插件源码、Manifest、构建/打包脚本与发布说明 |

`shorturl` 模块路径为 `shorturl`，插件仓库不得导入 `shorturl/internal/...`。宿主与插件只通过 Extism 导出函数、JSON 输入输出和 `shorturl_http` 宿主函数通信。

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
- `extensions`: 当前必须且只能声明 `target.resolve`
- `permissions`: 可声明 `http.request`、`secrets.read`、`kv.readwrite`、`request.read`
- `allowed_hosts`: 固定主机或 `http(s)` origin 列表，最多 64 项
- `allowed_host_fields`: 引用字符串配置字段作为出站 origin 白名单，最多 64 项
- `allow_private_network_field`: 引用布尔配置字段，决定是否允许访问受信私网/loopback
- `secret_fields`: 必须与 `config_fields` 中 `secret: true` 的字段集合一致
- `config_fields`: 插件实例配置 Schema，最多 64 项
- `target_fields`: 短链目标配置 Schema，最多 64 项
- `limits`: 运行时资源限制

约束：

- 声明 `http.request` 时必须同时声明 `allowed_hosts` 或 `allowed_host_fields`。
- 声明 `allowed_host_fields` / `allow_private_network_field` 时必须声明 `http.request`。
- 声明任一 `secret` 配置字段时必须声明 `secrets.read`；目标字段不允许标记为密钥。
- 字段类型支持 `string`、`number`、`integer`、`boolean`、`select`；字符串可配置 `format: "uri"`、`pattern`、`rows`，数字可配置 `min`/`max`，下拉必须提供非空且不重复的 `options`。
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
test_connection() -> JSON
```

`target_resolve` 输入：

```json
{
  "target_config": {
    "path": "/downloads/demo.zip"
  },
  "context": {
    "link_code": "download",
    "country_code": "US",
    "client_ip": "203.0.113.10"
  }
}
```

- `context` 仅当插件声明 `request.read` 时提供；即使声明，也只包含当前短码、非空国家代码和客户端 IP，不包含 Cookie、请求头或请求体。
- 插件通过 `pdk.GetConfig(key)` 读取 Manifest `config_fields` 中的普通配置和已授权密钥。

`target_resolve` 输出：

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

### 4.5 密钥

- 插件密钥字段通过 `PluginSecret` 单独保存，使用 AES-256-GCM（版本前缀 `v1:`）。
- 主密钥来自 `SHORTURL_SECRET_KEY`；未配置时宿主在 `DATA_DIR/secret.key` 生成 32 字节随机密钥（权限 `0600`）。
- 未授予 `secrets.read` 时，宿主在加载运行时前移除全部密钥配置。
- 管理 API 只返回 `secret_configured`；配置更新留空保持原密钥，可显式清除已配置的非必需密钥。
- 已实现运行期静态密钥与文件密钥；密钥轮换、KMS/Vault 接入尚未实现。

## 5. 动态目标与解析流程

### 5.1 目标模型

`Link.TargetsJSON` 当前保存静态/插件联合数组：

```json
[
  {
    "type": "plugin",
    "plugin_id": "official.openlist",
    "config": { "path": "/downloads/demo.zip" },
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

1. 读取短链缓存/数据库，检查启停和过期。
2. 获取 GeoIP 国家并执行规则；`deny` 或 allow 列表未命中直接 403，不触发插件。
3. 命中带静态 `target_url` 的最高优先级规则时直接 302。
4. 使用 `balancer` 选择静态或插件目标；若需要探测，插件目标先通过解析缓存得到最终 URL，再执行统一 HEAD/GET 探测。
5. 选中插件目标后再次从解析缓存或插件运行时取得地址；校验 URL 后返回 302。
6. 写入访问记录；插件解析地址的 query 值全部脱敏为 `***`。
7. 解析失败时返回通用 503，不向访问者泄露上游状态、路径或凭据。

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
- 停用关闭运行时并清理解析缓存；删除要求已禁用且无短链引用，删除密钥记录和包目录。
- 后台操作：安装、升级、配置、启停、测试、清缓存、删除均写入操作审计，记录实际操作者和资源 ID，不记录密钥值和原始 password 值。

### 6.2 权限

- 插件管理接口仅管理员可用。
- `/api/plugins/available` 对已登录用户返回已启用插件；普通成员只会看到 `member_usable = true` 的插件。
- 插件默认不对成员开放；管理员可在插件配置中开启“成员可用”。
- 服务端在创建/更新短链时再次检查插件启用状态、配置完整性、成员可用权限和字段 Schema，不依赖前端隐藏。

## 7. 官方 OpenList 插件（`official.openlist`）

### 7.1 位置与许可证

- 源码位于 `lyimoexiao/shorturl-plugins` 仓库 `plugins/openlist`。
- 仓库采用 MIT；WASM 静态链接的 Extism Go PDK 使用 BSD-3-Clause，许可证文本随仓库 `licenses/extism-go-pdk-BSD-3-Clause.txt` 提供。
- 插件不含 OpenList 源码，不链接 AGPL 代码，只调用公开 HTTP API。

### 7.2 配置与目标字段

| 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `base_url` | string (`uri`) | 必填 | OpenList 地址，可带部署路径前缀 |
| `username` | string | 必填 | 专用 OpenList 服务账号 |
| `password` | secret string | 必填 | 加密保存、不回显 |
| `request_timeout_ms` | integer | `2000` | 单次 OpenList 请求超时，范围 100–3000 ms |
| `cache_ttl_seconds` | integer | `60` | 解析缓存时间，0–3600 秒 |
| `allow_private_networks` | boolean | `false` | 允许访问受信内网/本机 OpenList，云元数据与 link-local 始终拒绝 |

目标字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `path` | string | 以 `/` 开头的 OpenList 文件路径，匹配 `^/.*`，最长 4096 字节，不允许 NUL/换行；支持中文和空格 |

### 7.3 API 对接与行为

| 用途 | 请求 | 行为 |
| --- | --- | --- |
| 连通性测试 | `GET {base_url}/ping` | HTTP 200 且文本为 `pong` |
| 登录 | `POST {base_url}/api/auth/login` | JSON `{username, password}`，读取 `data.token` |
| 文件解析 | `GET {base_url}/api/fs/get?path=...` | Bearer token；读取 `data.raw_url`、`data.is_dir` |

实现细节：

- `base_url` 支持路径前缀；拼接 API 路径和解析相对下载地址时保留前缀。
- 路径经标准 URL 编码；支持中文、空格和特殊字符。
- 同时检查 HTTP 状态码和业务 `code`（登录与 `fs/get` 接受 `0` 或 `200`）。
- token 只保存在当前插件运行时的 Extism 变量 `openlist_bearer_token` 中，不写入日志、审计、访问记录或管理接口。
- `fs/get` 遇到 HTTP 401/403 或业务 code 401/403 时清除 token、重新登录并最多重试一次。
- 只返回 `data.raw_url`；目录、空 `raw_url`、非 `http(s)`、带凭据的地址一律失败。
- `raw_url` 为绝对地址、根路径、协议相对地址或相对地址时分别处理；相对地址按配置的 OpenList 基址目录补全。
- 上游错误只返回脱敏诊断；访问者得到通用 503。
- 当前不支持 `/@s` 分享路径、受保护路径密码或 `forward_client_ip`。

### 7.4 构建与打包

```bash
cd plugins/openlist
./scripts/build.sh
./scripts/package.sh
```

- 插件模块使用 Go 1.24，因为 `//go:wasmexport` 从 Go 1.24 起可用；宿主主仓库仍保持 Go 1.23 基线，不需要降级本机 Go。
- `build.sh` 运行 `go test ./internal/openlist`，再执行 `CGO_ENABLED=0 GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared` 生成 `plugin.wasm`。
- `package.sh` 产出 `dist/official.openlist-0.1.0.zip`（包含 Manifest 与 WASM）和 `.sha256` 校验文件；构建产物不提交 Git。
- 管理后台通过“插件管理”上传 ZIP 安装，无需手工编辑文件。

## 8. 当前管理 API 与界面

### 8.1 已实现 API

| 方法与路径 | 权限 | 说明 |
| --- | --- | --- |
| `GET /api/plugins/available` | 已登录 | 返回已启用且当前用户可用的目标 Schema |
| `GET /api/plugins` | 管理员 | 插件列表、状态、权限、配置 Schema 和密钥配置状态 |
| `POST /api/plugins/install` | 管理员 | multipart 上传字段 `package` 安装插件 |
| `POST /api/plugins/{id}/upgrade` | 管理员 | multipart 上传同 ID 新包升级 |
| `PUT /api/plugins/{id}/config` | 管理员 | 保存非敏感配置、`member_usable` 和 `clear_secret_fields` |
| `POST /api/plugins/{id}/enable` | 管理员 | 校验配置并加载后启用 |
| `POST /api/plugins/{id}/disable` | 管理员 | 停用并清理运行时/解析缓存 |
| `POST /api/plugins/{id}/test` | 管理员 | 运行连接测试，可带 `target_config` |
| `POST /api/plugins/{id}/cache/clear` | 管理员 | 清理该插件运行时和解析缓存 |
| `DELETE /api/plugins/{id}` | 管理员 | 仅允许删除已禁用且无短链引用的插件 |

### 8.2 管理页面

[`web/src/components/PluginsView.vue`](../web/src/components/PluginsView.vue) 已实现：

- 懒加载路由 `/admin/plugins`，仅管理员可见。
- `el-table` + `TablePagination` + `v-loading` + `el-empty`；启用状态用 `el-switch`，切换前确认权限。
- 安装/升级使用 `el-dialog` + `el-upload`；配置使用右侧 `el-drawer`；测试结果使用 `el-dialog` + 步骤表格；删除/清缓存使用 `ElMessageBox.confirm`。
- 配置表单由 `config_fields` 生成 `el-form` + `FormInstance` + `FormRules`；`PluginFieldControl.vue` 映射到 `el-input`、`el-input-number`、`el-switch`、`el-select`，不暴露 JSON 编辑。
- 密钥字段仅显示“已配置/未配置”，留空保持当前值；已配置的非必需密钥可勾选清除，已配置的必填密钥不强制重新输入。
- 短链 Drawer 中每条目标可选择静态 URL 或插件目标，插件目标由 `target_fields` 自动生成可视化表单。

### 8.3 缓存与审计

- 缓存页区分“短链”和“插件解析”缓存键，支持刷新和全局清除；插件页提供按插件清理缓存。
- 操作审计记录插件管理操作和实际操作者；详情通过“查看详情”弹窗展示，不在表格中直接堆 JSON。
- 访问记录继续倒序编号、分页展示；目标地址 query 值脱敏。

## 9. 后续路线

### 9.1 近期加固（原 Phase 2 剩余项）

- 为插件解析失败增加短时负缓存、实例级熔断和半开探测，避免上游故障放大。
- 增加按插件/目标的故障诊断指标（解析耗时、缓存命中、失败类型），同时保持签名 URL 和凭据脱敏。
- 支持规则引用目标 ID（包括插件目标），保留现有静态 `target_url` 兼容。
- 完善密钥轮换与旧版本密文兼容，评估环境变量引用或外部密钥管理。
- 评估 OpenList `/@s` 分享路径、受保护路径密码和显式 `forward_client_ip`。
- 补充官方插件版本兼容矩阵、升级说明和发布流程。

### 9.2 生态扩展（原 Phase 3）

- 插件签名校验、官方插件目录和安装/升级兼容提示。
- 语言无关 ABI 文档与 Go SDK，开放第三方 WASM 插件开发与契约测试工具。
- 实现 `link.validate`、`rule.evaluate`、`route.select`、`probe.check` 等新扩展点，并提升 `api_version`。
- 使用 SQLite Outbox + 后台 worker 提供 `access.observe`、Webhook 和告警等非关键路径扩展。
- 在威胁模型、资源隔离和签名机制成熟后再开放第三方插件上架。

## 10. Agent 实施约束

- 修改插件行为前先阅读 [开发文档](development.md)；任何 ABI、权限、状态、缓存或 UI 行为变化必须同步更新本文和 README。
- 插件逻辑留在 `internal/plugin` 与独立插件仓库；不要在 `internal/httpapi` 写 OpenList 特判，也不要让 `internal/balancer` 直接依赖插件运行时。
- 新增插件能力必须声明明确权限并经过宿主实现；不得给插件开放原始请求、数据库、文件系统或进程环境。
- 密钥、token、Cookie、API Key 和签名下载地址不得写入日志、审计详情、访问记录、测试快照或提交。
- 所有管理表单必须由 Schema 驱动并使用 Element Plus 可视化控件，禁止 JSON 文本框；保留固定侧栏、中文 locale、右侧 Drawer、表格分页和亮暗主题。
- 提交使用全局 Git 配置和简短单行 Conventional Commits，完成验证后推送远端。
