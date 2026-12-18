# ShortURL 插件生态与动态目标规划

> 状态：规划中，尚未实现。
>
> 本文描述后续演进方案，不代表当前能力。当前 ShortURL 仍只支持静态 `http` / `https` 跳转目标；现有行为以 [开发文档](development.md) 和源码为准。
>
> 官方插件仓库：[lyimoexiao/shorturl-plugins](https://github.com/lyimoexiao/shorturl-plugins)（已创建并初始化 README，插件实现尚未开始）。首个官方插件为 **OpenList 动态下载直链插件**，插件 ID 规划为 `official.openlist`。

## 1. 目标与范围

### 1.1 目标

- 在保持核心短链、规则、负载均衡和探测稳定的前提下，引入可独立发布和升级的插件体系。
- 支持**插件动态目标（plugin target）**：短链跳转时不直接跳到固定 URL，而是先在请求链路中调用插件解析出最终可跳转地址。
- 将 OpenList 作为第一个官方插件，通过 OpenList HTTP API 将配置的 OpenList 文件路径解析为下载直链，再由 ShortURL 返回 302 跳转。
- 插件安装、配置、启停、升级、测试和缓存管理都可以在 Element Plus 管理后台完成，禁止让用户手写 JSON 配置。
- 默认最小权限、安全隔离、可审计、可观测；插件故障不能拖垮核心短链服务。

### 1.2 典型场景

管理员在 ShortURL 中创建短链 `/download`，目标选择插件 `official.openlist`，配置路径 `/cloud/downloads/demo.zip`。访问 `/{code}` 时：

1. ShortURL 先执行短链启停、过期、GeoIP、UA、Referer 规则校验。
2. 命中允许逻辑后，选择配置的插件目标。
3. 插件调用 OpenList 的 `GET /api/fs/get?path=...`，读取返回中的 `raw_url`。
4. ShortURL 校验 `raw_url` 后返回 302 跳转。
5. 本次访问写入访问记录，但不记录 OpenList 密码、token 或带签名的完整 query。

### 1.3 非目标

首期不包含以下能力：

- 在核心进程中动态加载任意原生 Go `.so` / `.dll` 插件。
- 允许插件直接访问数据库、文件系统、进程环境变量或原始 HTTP 请求。
- 插件市场、计费、评论、在线执行用户提交的脚本。
- 用消息队列替换 SQLite Outbox，或把请求链路全部改成异步。
- 修改、分发或内嵌 OpenList 源码。

## 2. 总体架构

采用“稳定内核 + 版本化契约 + 分级运行时 + Schema 驱动 UI”的方式：

```text
短链请求 / 后台操作
        │
        ▼
短链核心（规则、路由、探测、审计、统计）
        │
        ▼
插件宿主（Manifest、权限、生命周期、缓存、超时）
        │
        ├── 内置受信 Go 运行时（核心自身的最小扩展）
        ├── WASM 沙箱运行时（官方与第三方插件的默认选择）
        └── 异步事件 / Webhook / Sidecar（非请求链路扩展）
                │
                ▼
OpenList HTTP API / 其他外部服务
```

### 2.1 运行时分级

| 运行时 | 适用场景 | 约束 |
| --- | --- | --- |
| 内置受信 Go | 核心自带的极少量可信扩展或测试替身 | 随核心编译发布，不承接独立仓库的第三方代码 |
| WASM 沙箱 | 官方插件（含 OpenList）和第三方同步插件 | 通过宿主能力访问网络、密钥和 KV；严格限制超时、内存、响应大小 |
| 异步事件 / Webhook / Sidecar | 访问回调、告警、外部同步等非跳转关键路径 | 不阻塞跳转；使用 SQLite Outbox 和后台 worker 投递 |

默认不使用 Go `plugin` 共享库模式，避免跨平台、Go 工具链和依赖版本强耦合。Phase 0 需要验证 WASM 运行时（候选为 `wazero` 或 Extism 兼容方案）对 Go 插件的体积、启动耗时和 HTTP 能力是否满足要求；若验证不通过，再评估独立 Sidecar 进程作为官方插件备选运行时。

### 2.2 仓库边界

插件生态拆分为两个仓库：

| 仓库 | 职责 |
| --- | --- |
| `lyimoexiao/shorturl` | 短链核心、插件宿主、通用目标契约、管理后台、审计与缓存 |
| `lyimoexiao/shorturl-plugins` | 官方插件源码与发布包、Manifest、SDK、Schema、契约测试夹具和假 OpenList 服务 |

`shorturl-plugins` 建议目录：

```text
plugins/openlist/       首个官方插件：Manifest、源码、测试、发布说明
sdk/go/                 可选的 Go 插件 SDK（嵌套 Go module）
schemas/                Manifest、配置与插件 RPC 的 JSON Schema
fixtures/fake-openlist/ 用于契约测试的 OpenList 模拟服务
docs/                   插件开发者文档
```

当前 `shorturl` 的 Go 模块路径是 `shorturl`，不是外部可导入路径。插件仓库不得导入 `shorturl/internal/...`。宿主与插件之间只通过版本化 ABI 通信；若提供 Go SDK，可放在 `github.com/lyimoexiao/shorturl-plugins/sdk/go` 的嵌套模块中，无需为此先修改核心模块路径。

`shorturl` 核心内的职责边界：

- `internal/model`：动态目标联合类型、插件元数据模型。
- `internal/store`：插件配置、加密密钥记录、加性迁移和清理。
- `internal/plugin`：Manifest 校验、插件注册表、生命周期、目标解析编排。
- `internal/plugin/runtime`：WASM / 受信运行时适配器和资源限制。
- `internal/plugin/host`：受控能力实现，如 HTTP 出站、KV、密钥读取。
- `internal/balancer`：只选择抽象目标和执行健康检查接口，不直接依赖插件运行时。
- `internal/httpapi`：插件管理 API、短链目标接入、审计和缓存失效，不承载插件业务实现。
- `cmd/server`：只负责依赖装配。

插件逻辑不能硬编码进 `internal/httpapi`，也不能为了插件在 `cmd/server` 中堆叠业务分支。

## 3. Manifest 与插件契约

### 3.1 版本与标识

- 每个插件使用反向域名式稳定 ID，例如 `official.openlist`。
- Manifest 版本、插件自身 SemVer 版本、插件 ABI 版本分别管理。
- 宿主只加载 ABI 兼容且通过 JSON Schema 校验的 Manifest；不兼容插件保持禁用并展示原因。
- 任何破坏性契约变更必须提升 ABI 版本，不能静默改变旧插件语义。

Manifest 草案（非最终字段规范，Phase 0 固化 Schema）：

```json
{
  "manifest_version": 1,
  "id": "official.openlist",
  "name": "OpenList",
  "version": "0.1.0",
  "api_version": "1",
  "runtime": "wasm",
  "entrypoint": "plugin.wasm",
  "extensions": ["target.resolve"],
  "permissions": ["secrets.read", "http.request", "kv.readwrite"],
  "secret_fields": ["password"],
  "config_schema": {},
  "limits": {
    "timeout_ms": 2000,
    "memory_mb": 64
  }
}
```

### 3.2 扩展点规划

| 扩展点 | 阶段 | 说明 |
| --- | --- | --- |
| `target.resolve` | 首期 | 将目标配置解析为最终跳转 URL，OpenList 使用此扩展点 |
| `link.validate` | 后续 | 保存短链时校验插件目标配置，例如路径合法性 |
| `rule.evaluate` | 后续 | 自定义规则判断，返回 allow / deny / 覆盖目标建议 |
| `route.select` | 后续 | 自定义多目标选择策略，在宿主边界内返回候选目标 |
| `probe.check` | 后续 | 自定义健康检查；未提供时由宿主探测解析后的 URL |
| `access.observe` | 后续 | 访问记录异步事件，不阻塞跳转，失败时 fail-open |

同步扩展点（尤其是 `target.resolve`）必须设置严格超时和资源上限。安全拒绝规则不能静默 fail-open；统计通知等非关键扩展失败时可以 fail-open。

### 3.3 宿主能力

插件不能获得 `*gorm.DB`、原始 `*http.Request`、Cookie、Authorization 头、进程环境变量或任意文件系统访问。宿主只按声明和授权提供受控能力：

| 能力 | 允许内容 | 强制约束 |
| --- | --- | --- |
| `request.read` | 白名单请求元数据，例如国家代码、短码、可选的客户端 IP | 不返回 Cookie、原始头或请求体；高风险，默认不授予 |
| `links.read` | 当前短链的受控元数据 | 只返回调用范围内字段，不开放全表查询 |
| `kv.readwrite` | 插件实例命名空间内的 KV | 限制键前缀、单值与总容量；不得存明文密码 |
| `http.request` | 宿主代理的 HTTP 出站请求 | 域名白名单、超时、响应大小上限、禁凭据、SSRF 校验、重定向策略 |
| `secrets.read` | 当前插件实例声明的密钥字段 | 只读、按实例隔离、不进日志、不返回管理 API |

权限必须在启用插件前明确展示，并由管理员确认。运行中不得动态扩权；变更权限需要重新确认。

### 3.4 生命周期与升级

插件生命周期：安装 → 校验 → 配置 → 启用 → 运行 → 禁用 → 升级 / 卸载。

- 安装包必须通过 Manifest Schema、文件大小、哈希和 ABI 兼容校验；首期支持本地上传或官方 Release 包，自动更新在后续阶段提供。
- 安装、升级、配置修改、启停、测试、卸载和手动清缓存都写入操作审计，记录实际操作者。
- 升级、配置变化或启停后必须失效该插件实例相关的动态目标解析缓存、探测健康状态和 token 缓存。
- 停用或卸载插件后，引用它的短链不得回退到任意 URL，应返回明确错误或走管理员显式配置的备用目标。
- 插件运行失败不能阻塞核心启动或已有静态短链；启动时只记录插件不可用状态。

## 4. 动态目标数据与解析契约

### 4.1 目标模型演进

现有 `Link.DestinationURL` 与 `Link.TargetsJSON` 只支持静态 URL。计划将 `TargetsJSON` 演进为向后兼容的联合类型：

```json
[
  {
    "type": "url",
    "url": "https://primary.example.com/file.zip",
    "weight": 2
  },
  {
    "type": "plugin",
    "plugin_id": "official.openlist",
    "config": {
      "path": "/downloads/demo.zip"
    },
    "weight": 1
  }
]
```

兼容规则：

- 缺少 `type` 且 `url` 非空的历史目标，按 `type = "url"` 读取，不重写旧记录。
- `destination_url` 继续保留用于旧客户端和单静态目标兼容；存在静态目标时保持同步，纯插件短链允许 `destination_url` 为空，所有依赖“非空静态 URL”的旧逻辑必须在实现时一起检查。
- 静态目标按规范化 URL 去重；插件目标按 `plugin_id` 与规范化配置摘要去重，避免用户误配完全相同的动态目标。
- 规则中的原有静态 `target_url` 覆盖语义首期保持不变；后续增加“规则引用目标 ID”的能力，使 Geo / UA / Referer 规则也能选择某个插件目标。
- 规则拒绝判断先于插件解析执行；被 UA / Referer 规则拒绝的请求不得调用 OpenList。

### 4.2 插件解析输入与输出

宿主调用 `target.resolve` 时传入受控上下文，不传原始请求对象。输入草案（仅包含插件已获授权的能力字段）：

```json
{
  "target_config": {
    "path": "/downloads/demo.zip"
  },
  "context": {
    "link_code": "download"
  }
}
```

例如只有在插件获得 `request.read` 授权时，才可提供 `country_code` 或客户端 IP 等白名单字段。

插件输出草案：

```json
{
  "target_url": "https://storage.example.com/demo.zip?sign=...",
  "cache_ttl_seconds": 60,
  "metadata": {
    "provider": "openlist",
    "path": "/downloads/demo.zip"
  }
}
```

约束：

- 插件只返回 `target_url`、可选缓存 TTL 和不含密钥的元数据；HTTP 状态码由宿主控制（默认仍为 302）。
- 宿主必须再次校验 `target_url` 只能为 `http` / `https`、必须有 Host、不得含 `user:pass@` 等凭据；相对地址只能按明确的配置基址补全。
- 插件只能返回目标地址，不能自行写响应、修改访问日志、绕过规则或指定任意状态码。
- 返回的元数据不得包含密码、token、Cookie、完整签名 URL 等敏感信息。

### 4.3 解析流程

1. 短链基础校验和规则检查完成，得到允许跳转的候选目标。
2. 若目标是静态 URL，保持现有逻辑；若是插件目标，计算解析缓存键。
3. 缓存命中且插件版本、配置版本未变化时直接使用缓存。
4. 未命中时通过宿主能力调用插件，施加总超时、内存上限和并发限制。
5. 插件解析完成后，宿主校验最终 URL、缓存 TTL 上限和敏感字段。
6. 写入解析缓存，返回 302 跳转，并写入脱敏后的访问记录。
7. 失败时记录结构化错误和耗时，按策略返回 503/502 或尝试显式配置的备用目标。

### 4.4 缓存、并发与失效

- 解析缓存继续使用 `internal/cache`，但使用独立前缀，例如 `target:resolve:<plugin_id>:<plugin_version>:<config_revision>:<target_hash>:<link_id>:<context_hash>`。
- 缓存键不得包含密码、token 等敏感值；上下文变化（例如显式透传国家或客户端 IP）必须进入摘要。
- 同一缓存键的并发未命中使用 singleflight 去重，避免同一路径同时登录 OpenList 或重复抓取。
- 不在持有互斥锁或数据库事务时执行插件网络调用。
- 默认解析缓存 60 秒，可由插件配置在 0–3600 秒范围内调整；0 表示不缓存。插件返回的 TTL 只能缩短，不能突破宿主上限。
- 只缓存解析成功且通过 URL 校验的结果；瞬态失败可做短时间负缓存，防止故障放大。
- 短链更新 / 删除、插件配置变更、插件升级 / 启停 / 卸载、手动清缓存和全局清缓存都必须失效相关条目。
- 管理后台的缓存明细只展示键和统计，绝不能展示缓存值中的签名下载地址、token 或密钥。

## 5. OpenList 首个官方插件（`official.openlist`）

### 5.1 定位与合规

- OpenList 插件放在 `shorturl-plugins` 仓库，不写死在 `shorturl` 核心中。
- 仅通过 OpenList 公开 HTTP API 集成，不链接、复制或修改 OpenList 源码。OpenList 使用 AGPL-3.0，本仓库和插件仓库不得将其源码带入。
- `shorturl-plugins` 的许可证需在首个插件发布前明确；默认建议与主仓库保持 MIT，并在实施前由用户确认。
- 插件应使用独立的 OpenList 服务账号，只授予解析目标路径所需的最小目录权限。

### 5.2 插件实例配置

配置界面由 Manifest + JSON Schema 自动生成 Element Plus 表单。规划字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `base_url` | URL | OpenList 站点地址，可带部署路径前缀；仅允许 `http` / `https` |
| `username` | string | OpenList 服务账号用户名 |
| `password` | secret | OpenList 密码；保存后只显示已配置状态，不回显 |
| `request_timeout_ms` | number | 单次 OpenList 请求超时，默认 2000ms，设置合理上下限 |
| `cache_ttl_seconds` | number | 解析结果默认/最大缓存 TTL，默认 60 秒，上限 3600 秒 |
| `allow_private_networks` | boolean | 是否允许访问显式配置的内网 OpenList 地址，默认关闭 |
| `forward_client_ip` | boolean | 可选将访问者 IP 作为客户端信息传给 OpenList，默认关闭 |

短链目标配置首期仅需 `path`（以 `/` 开头，支持中文和空格的 URL 编码）。OpenList 的分享路径 `/@s/...` 与受密码保护路径的密码字段作为后续增强，契约需预留扩展空间，禁止把路径密码写进日志或明文 JSON 配置。

### 5.3 OpenList API 对接

按当前 OpenList HTTP API 规划以下调用（实施前以目标 OpenList 版本联调确认）：

| 用途 | 请求 | 说明 |
| --- | --- | --- |
| 连通性测试 | `GET {base_url}/ping` | 预期 HTTP 200 且文本为 `pong`；不是 JSON 接口 |
| 登录 | `POST {base_url}/api/auth/login` | JSON `{username, password}`；读取响应 `data.token` |
| 获取文件信息 | `GET {base_url}/api/fs/get?path=<urlencoded>` | 带 `Authorization: Bearer <token>`；读取 `data.raw_url`、`data.is_dir` |

实现要求：

- 正确处理 `base_url` 自带路径前缀的情况，路径拼接不能丢掉前缀。
- `path` 以 `/` 开头并进行标准 URL 编码，支持中文、空格和特殊字符。
- 同时检查 HTTP 状态码和响应业务 `code`；不能把 HTTP 200 但业务失败的响应当成功。
- 只使用 `data.raw_url` 作为跳转候选，不直接把 `/api/fs/get` 地址当跳转目标，也不自行伪造 `/p` 地址。若 `raw_url` 本身是 OpenList 的代理下载地址，则是合法结果。
- `raw_url` 可能是绝对地址、OpenList 代理地址或相对地址；相对地址按配置的 OpenList 基址补全，再进行 scheme / host 校验。
- 目录、空 `raw_url`、非 `http(s)` 协议、包含凭据的 URL 一律视为失败，不缓存、不跳转。
- 不自动跟随 OpenList API 或 `raw_url` 的重定向；下载地址的真实重定向由访问者浏览器处理。
- 不把访问者的 Cookie、Authorization 或完整请求头转发给 OpenList。

### 5.4 登录态、重试与故障处理

- OpenList token 只在内存或受保护的插件 KV 中缓存，不写入访问日志、审计详情或管理 API 响应。
- 同一插件实例的并发登录使用 singleflight，避免短时间内触发 OpenList 登录限流或锁定。
- `fs/get` 遇到 401/403 时失效 token，重新登录并最多重试一次；仍失败则终止请求。
- 不对任意 5xx 自动重试，避免放大延迟；超时、上游不可用和限流可以进入短路/负缓存。
- OpenList 开启交互式 2FA 时，无人值守解析需要专用非交互账号或后续设计 token 注入方案；首期不支持自动完成人工 OTP。
- 上游错误面向访问者返回通用 502/503，不回显路径是否存在、账号是否错误或上游响应正文；管理员在插件测试页看到脱敏后的诊断信息。
- 后续加入按插件实例的熔断与半开探测；在熔断期快速失败或走显式配置的主备静态目标。

### 5.5 探测与健康状态

- 区分“插件连通性”（`/ping`、登录是否正常）和“目标可用性”（解析后的 `raw_url` 是否健康）。
- 插件目标参与 `round_robin` / `failover` 探测时，先利用解析缓存得到 `raw_url`，再复用现有 `HEAD` → `GET Range`、超时和可配置正常状态码逻辑。
- 探测不得每次都重新登录 OpenList；token 和解析缓存必须复用。全部目标异常时的回退语义要与现有多目标模式保持一致。
- 后台插件列表展示最近测试时间、连通状态、最近一次脱敏错误和缓存命中概况，不展示签名 query。

### 5.6 安全与日志脱敏

- 保存 OpenList 密码使用专用加密存储，API 只返回 `configured: true/false`；更新时留空表示保持原密钥，并显式提供清除动作。
- 服务端请求 OpenList 必须防 SSRF：连接前解析并校验目标 IP，屏蔽 loopback、link-local、云元数据地址和未授权内网段；内网部署需管理员显式启用并配置允许范围。
- 返回给浏览器的 `raw_url` 校验协议和 Host；服务端探测私有地址必须单独受内网白名单约束，不能仅因为浏览器可以跳转就允许服务端访问。
- 访问记录中的 `target_url` 必须脱敏：保留 scheme、host、path，query 值（尤其 `sign`）替换为占位符；不记录密码、token 或签名原文。
- 操作审计记录插件安装、启停、配置变更、测试、升级、清缓存等动作及用户，敏感字段一律显示为 `[REDACTED]`。

## 6. 密钥、权限与多用户

### 6.1 密钥管理

- 插件非敏感配置保存在插件实例记录中，密钥字段单独加密保存。
- 首期建议使用 `SHORTURL_SECRET_KEY` 提供主密钥，以 AES-256-GCM 加密密钥字段；密钥值带版本号前缀，便于后续轮换。未配置主密钥时，带密钥字段的插件不得保存并给出明确提示。
- 环境变量 / 文件引用方式可在后续作为 GitOps 友好选项加入，但不得把真实密钥写入仓库。
- 密钥只在插件调用期间按最小范围注入；测试、日志、错误详情和管理界面都不能回显。

### 6.2 权限

- 插件安装、卸载、配置、启停、升级、测试和清缓存仅管理员可用。
- 插件是否允许普通成员在短链中使用，默认关闭，由管理员按插件显式开启。
- 成员创建或修改短链时，后端必须再次校验目标插件已启用且对该用户可用，不能只靠前端隐藏选项。
- 插件仍受短链所有权约束；成员不能通过插件目标读取或影响他人的短链配置。

## 7. 后端接口与数据模型规划

以下接口是规划草案，不是已实现 API：

| 方法与路径 | 权限 | 说明 |
| --- | --- | --- |
| `GET /api/plugins` | 管理员 | 已安装插件、版本、状态、配置 Schema、健康与缓存概况 |
| `POST /api/plugins/install` | 管理员 | 上传或安装插件包，校验 Manifest 后落库 |
| `PUT /api/plugins/{id}/config` | 管理员 | 保存非敏感配置与密钥；返回脱敏结果 |
| `POST /api/plugins/{id}/enable` | 管理员 | 启用插件，记录审计并清相关缓存 |
| `POST /api/plugins/{id}/disable` | 管理员 | 禁用插件，清 token、解析缓存和探测状态 |
| `POST /api/plugins/{id}/test` | 管理员 | 测试连通性、登录和可选路径解析 |
| `POST /api/plugins/{id}/cache/clear` | 管理员 | 清除该插件实例的解析缓存 |
| `POST /api/plugins/{id}/upgrade` | 管理员 | 升级插件，校验 ABI 和权限变化 |
| `DELETE /api/plugins/{id}` | 管理员 | 仅允许删除已禁用且无短链引用的插件 |

模型规划：

- 新增 `Plugin` 记录保存插件 ID、版本、Manifest、非敏感配置、配置修订号、启用状态和时间戳。
- 密钥使用独立加密表或独立加密字段保存，具体结构由实现前 ADR 决定；禁止把明文密码存入 `config_json`。
- `Link.TargetsJSON` 使用联合类型；旧 JSON 继续可读。迁移为加性变更，不破坏既有短链。
- 可选为 `AccessLog` 增加 `plugin_id`、`resolution_cache_hit`、`resolution_ms` 等加性字段，便于审计和排障；不得改变现有按短链聚合的统计口径。
- `balancer` 通过抽象健康检查接口探测目标，避免把插件运行时耦合进负载均衡包。
- 插件动态目标解析成功与否都要记入访问记录：成功记录脱敏目标；失败记录状态码和错误类别，用户仍看到现有访问日志界面。

## 8. 管理后台与 Element Plus 设计

所有页面遵守 [项目规范](code-standards.md)：固定左侧 Sider、无顶部 Header、主标题仅在 `.page-heading`、中文 locale、亮暗主题、表格分页与空状态，不滥用手写控件或 `ElAlert`。

### 8.1 插件管理页

- 新增懒加载路由 `/admin/plugins`，页面组件放在 `web/src/components/PluginsView.vue`；入口仅管理员可见。
- 列表使用 `el-table`、`TablePagination.vue`、`v-loading`、`el-empty` 和固定右侧操作列。
- 列展示插件名称 / ID、版本、启用状态、连通状态、最近测试时间、操作。
- 启用状态使用 `el-switch`，带加载态和失败回滚；安装、升级、卸载使用 `el-dialog`；配置使用右侧 `el-drawer`（`direction="rtl"`）。
- 配置表单由 Manifest + JSON Schema 生成 `el-form`，使用 `FormInstance`、`FormRules` 和 `formRef.validate()`；基础映射到 `el-input`、`el-input-number`、`el-switch`、`el-select`，密钥字段使用密码输入框且不回显旧值。
- 启用前展示插件权限与风险确认（网络出站、密钥读取、内网访问等），不要用多条 `el-alert` 堆叠页面。
- 连接测试展示阶段结果（ping、登录、路径解析）和脱敏诊断，不展示 token 或带签名下载地址。

### 8.2 短链表单中的目标编辑

- 继续使用现有右侧短链 Drawer，不改成居中弹窗。
- 每条目标使用 `el-select` 选择“静态 URL / 插件目标”；选择插件后展示插件选择器及 Schema 生成的可视化配置表单，例如 OpenList 路径输入。
- 禁止让用户手写 JSON。动态表单必须接入 `el-form-item` 校验和错误提示。
- 静态目标与插件目标可以混合配置，继续支持权重、`single` / `round_robin` / `failover` 和可配置探测状态码。
- 未启用或当前用户无权限使用的插件不出现在可选列表，后端同步校验。

### 8.3 缓存与审计

- 现有缓存页增加插件解析缓存统计和“清除插件缓存”入口；清除操作使用 `ElMessageBox.confirm` 并写入审计。
- 操作审计显示插件管理操作、实际操作者；详情通过操作列“查看详细”打开 `el-dialog` + `el-descriptions`，不直接在表格中堆 JSON。
- 访问记录与统计维持现有序号、倒序、分页和脱敏规则。

## 9. 分阶段计划

### Phase 0：契约与验证

- 固化插件 ABI、Manifest Schema、`target.resolve` 输入输出、权限表和插件包格式。
- 完成 WASM 运行时技术验证：启动/调用延迟、内存上限、HTTP 宿主能力、错误沙箱化。
- 初始化 `shorturl-plugins` 仓库结构、许可证决策、OpenList 插件骨架和假 OpenList 测试服务。
- 本阶段不改现有短链运行行为，不发布不可用功能。

验收：

- 文档、Schema 和测试夹具能约束后续实现。
- OpenList API 契约经过假服务和真实测试实例联调验证。
- 宿主不依赖 OpenList 或第三方代码编译。

### Phase 1：核心插件基础与 OpenList 最小闭环

- 引入 `RedirectTarget` 联合类型，保证历史 JSON 与静态短链行为不变。
- 实现插件注册表、WASM 运行时、宿主能力（`http.request`、`secrets.read`、`kv.readwrite`）、超时与资源限制。
- 实现插件元数据持久化、加密密钥、生命周期和审计。
- 实现 `target.resolve` 缓存、singleflight、短链与插件变更时的缓存失效。
- 实现插件管理 API、管理员后台页面、短链 Drawer 中的插件目标编辑器。
- 在 `shorturl-plugins` 发布首个官方插件 `official.openlist`：ping、登录、`fs/get`、`raw_url` 校验、token 重试、连接测试、缓存、错误处理和脱敏日志。
- 支持单个 OpenList 插件目标跳转；实现访问记录与测试验证。

验收：

- 原有静态短链、GeoIP、UA/Referer、多目标、探测、审计和缓存功能不回归。
- 创建插件目标短链后，访问返回的是 OpenList `fs/get` 的 `raw_url`，不是 `/api/fs/get` 自身。
- 同路径在 TTL 内命中缓存，不重复登录或请求 OpenList；修改配置或禁用插件后缓存立即失效。
- 密码、token、签名 query 不出现在 API 响应、访问记录、审计详情和服务日志中。
- 假 OpenList 服务的契约测试覆盖成功、401 重试、目录、空 `raw_url`、相对地址、超时、500、非法 URL。
- 后端 `go test -race ./...`、`go vet ./...`，前端 `npm run lint`、`npm run build` 通过，并在浏览器检查亮暗主题。

### Phase 2：多目标、探测与安全加固

- 静态目标与插件目标混合参与 `round_robin` / `failover`；存活探测复用插件解析缓存并遵循可配置正常状态码。
- 实现故障重试上限、负缓存、插件实例级熔断和半开探测；明确语义错误与瞬态错误的备用策略。
- 支持规则引用目标 ID（包含插件目标），同时保留 `target_url` 兼容。
- 完善密钥引用 / 轮换方案、成员可用权限控制、按插件清除缓存与缓存统计。
- 评估并实现 OpenList `/@s` 分享路径、受保护目录路径密码和 `forward_client_ip` 显式开关。
- 发布官方插件文档、版本兼容矩阵和升级流程。

验收：

- 主备模式中插件目标失败可切换到显式配置的静态备用目标，且不会无限重试。
- 探测不会产生登录风暴，状态码配置对插件目标同样生效。
- 内网地址、DNS 重绑定、跨域重定向和非白名单出站在测试中被拒绝。

### Phase 3：插件生态扩展

- 官方插件目录、签名校验、安装 / 升级与版本兼容提示。
- 发布语言无关插件 ABI 与 Go SDK，开放第三方 WASM 插件开发文档。
- 实现 `link.validate`、`rule.evaluate`、`route.select`、`probe.check` 扩展点。
- 用 SQLite Outbox + 后台 worker 提供 `access.observe` 和 Webhook；确有必要时再引入 Sidecar 或外部消息系统。
- 仅在威胁模型和资源限制验证成熟后开放第三方插件上架。

## 10. 后续 Agent 实施约束

- 在开始实现前，重新确认 Phase 0 的契约、运行时选型和 `shorturl-plugins` 许可证；不要跳过契约直接写 OpenList 特判。
- 实施某个阶段时，同步更新本文状态、[开发文档](development.md) 和 [README](../README.md)；未实现内容继续保持“规划中”表述。
- 遵循项目分包，不在 `internal/httpapi` 里写插件实现，不让 `internal/balancer` 直接依赖插件运行时。
- 使用 GORM 和事务处理需要一致性的写入；新增字段保持 SQLite / AutoMigrate 兼容。
- 所有管理 UI 严格使用 Element Plus、中文 locale、固定侧栏、右侧 Drawer、分页、空状态和亮暗主题变量。
- 禁止复制 OpenList 源码或引入其 AGPL 代码；只调用 HTTP API。
- 不在日志、测试输出、文档或提交中写入真实密码、token、Cookie 或 API Key。
- 提交使用全局 Git 配置和简短单行 Conventional Commits；完成验证后再提交并推送。

## 11. 待确认事项

- Phase 0 的 WASM 运行时选型及打包签名方案。
- `shorturl-plugins` 仓库许可证（建议 MIT，与主仓库一致）。
- 普通成员使用已启用插件是否默认关闭（本文建议默认关闭）。
- OpenList 服务账号与 2FA 策略；建议使用无交互 2FA 的专用最小权限账号。
- 首期主密钥配置方式（`SHORTURL_SECRET_KEY`）和部署文档。
