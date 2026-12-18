# ShortURL 开发文档

本文描述 ShortURL 当前的架构、数据模型、运行路径和实现边界。规范与界面约束见 [项目规范](code-standards.md)，Agent 入口见 [AGENTS.md](../AGENTS.md)，插件 ABI 与后续路线见 [插件生态说明](plugin-roadmap.md)。

文档中的“当前行为”应当与源码保持一致。未实现的构想不要写成现有能力。

## 1. 系统概览

```text
浏览器 / API 客户端
        │
        ├── /admin/* ──→ Vue 3 + Element Plus 管理后台
        ├── /api/*   ──→ chi HTTP API
        └── /{code}  ──→ 短链跳转处理器
                              │
                              ├── store（GORM / SQLite）
                              ├── cache（进程内 TTL）
                              ├── geo（合并 GeoIP / MaxMind .mmdb）
                              ├── balancer（目标选择与健康探测）
                              └── plugin（Extism WASM 宿主与目标解析）
```

- 后端为单进程 Go 服务，默认监听 `:8080`。
- 数据库默认为 SQLite，路径 `data/shorturl.db`，启用 WAL。
- 短链解析缓存、插件解析缓存、插件运行时和探测健康状态都在进程内，重启后清空。
- 开发时 Vite 运行在 `5173`，将 `/api`、`/health`、`/admin` 代理到 `8080`。
- 生产构建后，Go 服务从 `web/dist` 提供 `/admin/` 静态资源，并回退到 SPA 的 `index.html`。
- 管理后台通过 `http://localhost:5173/admin/`（开发）或 `http://localhost:8080/admin/`（构建后）访问。

## 2. 技术栈

| 区域 | 选型 | 说明 |
| --- | --- | --- |
| 后端语言 | Go 1.26 | 主仓库 `go.mod`；模块路径 `github.com/lyimoexiao/shorturl` |
| HTTP 路由 | `github.com/go-chi/chi/v5` | 路由、中间件 |
| ORM / 数据库 | GORM + `glebarez/sqlite` | 模型迁移与 SQLite |
| 密码与令牌 | `golang.org/x/crypto/bcrypt`、SHA-256 | 密码与 token 摘要 |
| Passkey / WebAuthn | `github.com/go-webauthn/webauthn` | 可发现凭据注册与免密登录、挑战校验与凭据签名计数 |
| GeoIP | `oschwald/maxminddb-golang`、`maxmind/mmdbwriter` | 运行时读取合并库或 GeoLite2 `.mmdb`；`cmd/geomerge` 构建期合并地域、ASN 与运营商 |
| 插件运行时 | `github.com/extism/go-sdk` + Wazero | 受控 WASM 插件 |
| 并发去重 | `golang.org/x/sync/singleflight` | 同目标并发解析合并 |
| 官方插件 | Go 1.24 + `github.com/extism/go-pdk` | 六个官方插件均使用 `//go:wasmexport` 构建 WASM |
| 前端框架 | Vue 3 + TypeScript | Composition API + `<script setup lang="ts">` |
| UI | Element Plus + `@element-plus/icons-vue` | 中文 locale、亮暗主题 |
| 状态与路由 | Pinia + Vue Router 4 | 懒加载路由与守卫 |
| 图表 | ECharts | 总览热门短链柱状图 |
| HTTP 客户端 | Axios | `web/src/api.ts` |
| 构建 | Vite | 手动 vendor 分包 |
| Lint | `@antfu/eslint-config` | `web/eslint.config.mjs` |

## 3. 目录职责

```text
cmd/server/                 Go 入口，装配配置、数据库、GeoIP、缓存、插件服务和 HTTP 服务
cmd/geomerge/               构建期下载、校验并合并 GeoLite2-City、GeoCN 与 GeoLite2-ASN 为精简 MMDB
internal/balancer/          加权轮询、主备选择、HEAD/GET 健康探测及探测缓存
internal/cache/             进程内 TTL 缓存、命中统计、前缀删除和清空
internal/config/            环境变量与默认值
internal/geo/               合并库与 MaxMind GeoLite2 国家地区读取（含省市区县、ASN、网络组织、ISP）
internal/httpapi/           Routes、认证与 Passkey、用户、短链、插件、会话、缓存、日志、统计
internal/linkutil/          短码校验、域名/Host 规范化、短链与缓存键
internal/model/             User、Session、PasskeyCredential、PasskeyChallenge、Link、APIKey、AuditLog、AccessLog、Setting、Plugin
internal/plugin/            Manifest、插件包、密钥加密、宿主 HTTP、页面/守卫/挑战/浏览/建链能力、WASM 运行时和服务
internal/settings/          运行时设置 key、默认值、范围校验与解析
internal/store/             打开 SQLite、AutoMigrate、EnsureAdmin、Cleanup
web/src/components/         页面组件与功能组件
web/src/router/             /admin/ history 路由和登录/管理员守卫
web/src/stores/             session、admin、theme 三个 Pinia store
web/src/api.ts              Axios 实例与接口响应类型
web/src/webauthn.ts         Passkey 浏览器能力检测、WebAuthn JSON 编解码与错误文案映射
web/src/pluginFields.ts     插件 Schema 字段模型、校验和提交转换
web/src/style.css           全局布局、侧栏主题变量、响应式规则
docs/                       开发文档和项目规范
```

目录边界：

- `cmd/server` 只做装配，不写业务逻辑。
- `cmd/geomerge` 只负责构建期的 GeoIP 数据下载、校验与合并（GeoLite2-City、GeoCN、GeoLite2-ASN），不被运行时服务导入；运行时服务只依赖 `internal/geo` 的只读查询。
- `internal/httpapi` 可以依赖 model/store/cache/geo/balancer/plugin，不反向依赖。
- `internal/store` 不处理 HTTP；模型相关持久化、迁移和清理任务在此完成。
- `internal/settings` 只定义设置 key、默认值、范围校验、枚举和解析，不依赖数据库或 HTTP。
- `internal/balancer` 与 `internal/cache` 不依赖 HTTP 层。
- `internal/balancer` 只接收抽象 `model.RedirectTarget` 和可选的目标 URL 解析回调，不直接依赖 `internal/plugin`。
- `internal/plugin` 封装插件契约、权限、密钥、运行时、缓存和生命周期，不把 OpenList 特判写进 `internal/httpapi`。
- OpenList 插件源码与构建脚本位于独立仓库 `lyimoexiao/shorturl-plugins`，不复制 OpenList 源码。
- `internal/linkutil` 是域名规范化、短码校验与缓存键的唯一来源；HTTP、插件建链、存储迁移不得各自实现不一致的规则。
- 前端页面和功能组件集中在 `web/src/components`；跨页面共享状态放 `web/src/stores`；路由只在 `web/src/router` 注册。

## 4. 启动与装配

### 4.1 后端启动顺序

[`cmd/server/main.go`](../cmd/server/main.go) 依次执行：

1. `config.Load()` 读取环境变量。
2. 创建 `DATA_DIR`，通过 `store.Open` 打开 `shorturl.db` 并开启 WAL。
3. `MigrateWithDefaults` 自动迁移 GORM 模型，并以 `internal/settings` 的默认值初始化 `settings` 表；`SESSION_TTL_HOURS`、`ACCESS_RETENTION_DAYS`、`AUDIT_RETENTION_DAYS` 环境变量只在对应设置尚未写入数据库时作为首次初始化默认值。
4. `EnsureAdmin` 在用户表为空时创建初始管理员。
5. `geo.Open` 加载 GeoIP 数据库；`GEOIP_DB` 未设置时按 `shorturl-geo.mmdb`、`GeoLite2-City.mmdb`、`GeoLite2-Country.mmdb` 顺序发现 `DATA_DIR` 下的文件；文件不存在时只记录日志并禁用 GeoIP 查询。Docker 镜像通过 `GEOIP_DB=/app/geo/shorturl-geo.mmdb` 固定使用构建期合并库。
6. 启动时执行一次 `Cleanup`，并启动按 `cleanup_interval_hours`（默认 6 小时）运行的清理任务；保存该设置会重新计时。
7. 创建 `cache.New(5 * time.Minute)`，构造 `httpapi.Server` 和 `balancer.Resolver`；`NewServer` 从数据库加载运行时设置并应用到缓存 TTL/容量和探测超时。
8. `plugin.NewService` 初始化插件目录、密钥加密器和插件服务；初始化失败时只记录 `plugins disabled`，不阻塞静态短链服务启动。
9. 监听 `LISTEN_ADDR` 并挂载 `Routes()`；进程退出时关闭插件运行时。

### 4.2 前端启动顺序

[`web/src/main.ts`](../web/src/main.ts)：

1. 引入 Element Plus 基础样式和 `element-plus/theme-chalk/dark/css-vars.css`。
2. 在挂载前根据 `localStorage` 或系统偏好应用 `html.dark`，避免首屏主题闪烁。
3. 挂载 Pinia、Element Plus 和 Vue Router。

[`web/src/App.vue`](../web/src/App.vue) 使用 `ElConfigProvider` 配置：

- `locale = zhCn`（Element Plus 简体中文）
- `size = "default"`

不能移除或绕过该配置，否则分页、日期选择、消息框等 Element Plus 内置文案会退回英文。

## 5. 数据模型与存储

模型定义见 [`internal/model/models.go`](../internal/model/models.go)。

| 模型 | 关键字段 | 说明 |
| --- | --- | --- |
| `User` | `username` 唯一、`password_hash`、`role`、`active` | 角色为 `admin` 或 `member`；密码哈希永不出现在 JSON 中 |
| `Session` | `token_hash` 主键、`user_id`、`ip`、`user_agent`、`expires_at` | 数据库中只保存会话 token 的 SHA-256 |
| `PasskeyCredential` | `user_id`、`name`、`credential_id` 唯一、`credential_json`、`sign_count`、`last_used_at` | WebAuthn 凭据记录；`credential_json` 保存公钥、AAGUID、flags 等完整凭据 JSON，不通过 API 回传 |
| `PasskeyChallenge` | `id` 主键、`user_id`、`kind`、`session_data_json`、`expires_at` | 一次性 WebAuthn 挑战（`login` / `register`），有效期 5 分钟，验证时在事务内取出并删除 |
| `Link` | `(domain, code)` 组合唯一、`destination_url`、`routing_mode`、`targets_json`、`probe_*`、`cache_ttl_seconds`、`owner_id`、`rules_json` | `domain` 为空表示通用短链；同一短码可同时存在于不同域名。多目标、探测配置、规则以 JSON 文本保存，API 输出时解析为结构化字段；`cache_ttl_seconds` 为 0 表示跟随全局缓存 TTL。`active` 不带 GORM 默认值，新建停用短链会按传入值持久化 |
| `APIKey` | `name`、`key_hash`、`prefix`、`last_used_at`、`revoked_at` | 原始密钥只在创建响应中返回一次 |
| `AuditLog` | `user_id`、`action`、`resource_type`、`resource_id`、`detail_json`、`ip` | 记录管理操作；读取时补充当前用户名 |
| `AccessLog` | `link_id`、`code`、`domain`、`status`、`target_url`、`ip`、`country_code`、`country_name`、`province`、`city`、`county`、`user_agent`、`referer`、`user_id` | 短链存在时的跳转结果（含 200 插件拦截页、403、503）都会记录；无效短码 404 不记录；`domain` 记录请求命中的规范化域名 |
| `Setting` | `key` 主键、`value` | 运行时系统设置的持久化键值；保存后由 `reloadRuntimeSettings` 刷新内存快照 |
| `Plugin` | `id` 主键、`version`、`manifest_json`、`config_json`、`config_revision`、`enabled`、`member_usable`、`status`、`last_error` | 插件元数据、非敏感配置和状态；Manifest 与配置为 JSON 文本 |
| `PluginSecret` | `plugin_id` 主键、`ciphertext`、`updated_at` | AES-256-GCM 加密后的插件密钥集合，与插件主表分开保存 |

`Link.TargetsJSON` 使用向后兼容的 `RedirectTarget` 联合结构：

```json
{
  "type": "url | plugin",
  "url": "静态目标 URL，仅 type=url 时存在",
  "plugin_id": "官方或第三方插件 ID，仅 type=plugin 时存在",
  "config": {"path": "/downloads/demo.zip"},
  "weight": 1
}
```

- 历史记录缺少 `type` 且 `url` 非空时按 `url` 读取。
- `Link.DestinationURL` 保留用于兼容旧客户端：存在静态目标时保存第一个静态目标的 URL；纯插件短链该字段为空字符串。
- 插件目标按 `plugin_id` 与规范化配置摘要去重。
- 规则中的 `target_url` 覆盖仍只接受静态 `http` / `https` 地址，不支持引用插件目标。

迁移兼容：

- 旧版 `links.code` 唯一索引在迁移时改为普通 `idx_links_code`，并建立 `idx_links_domain_code (domain, code)` 唯一复合索引；旧数据 `domain` 默认空字符串，继续作为通用短链解析。
- 旧访问记录缺少 `domain`、地域或 ASN 字段时按空值读取，不影响筛选与统计。

默认设置（统一定义见 `internal/settings/settings.go`，可由管理员在“系统设置”中通过 `PUT /api/settings` 修改，保存后立即生效）：

| 设置 key | 默认值 | 范围 / 选项 | 作用 |
| --- | --- | --- | --- |
| `server_url` | 空 | 合法 `http`/`https` 地址，不含查询参数、锚点和认证信息 | 生成短链地址；为空时回退到 `SERVER_URL` 环境变量，再按请求协议与 Host 推导 |
| `cache_ttl_seconds` | `300` | 30–86400 | 短链默认缓存 TTL；单链 `cache_ttl_seconds` 优先 |
| `cache_max_entries` | `10000` | 0–1000000 | 进程内缓存最大条目数；0 表示不限 |
| `cleanup_interval_hours` | `6` | 1–168 | 后台清理任务运行周期；保存后立即重新计时 |
| `default_probe_interval_seconds` | `30` | 1–3600 | 新建多目标短链未单独设置时的默认探测间隔 |
| `probe_timeout_ms` | `2000` | 500–10000 | 单次健康探测超时；保存后应用到 `balancer.Resolver` 并重置健康状态 |
| `default_probe_status_codes` | 空 | 逗号分隔的 100–599 状态码，最多 30 个 | 单链未配置 `probe_status_codes` 时使用；留空表示 200–399 均正常 |
| `default_code_length` | `7` | 4–16 | 未填写自定义短码时随机生成的长度 |
| `password_min_length` | `8` | 8–64 | 新建用户和修改密码时的最小长度 |
| `access_log_enabled` | `true` | `true` / `false` | 是否写入新的访问记录；关闭后跳转仍正常执行 |
| `access_log_sample_rate` | `100` | 1–100 | 访问记录采样百分比；100 表示全量记录 |
| `client_ip_source` | `auto` | `auto` / `remote` / `cf_connecting_ip` / `x_real_ip` / `x_forwarded_for` / `custom` | 访问记录、审计、会话、GeoIP 和插件请求上下文使用的客户端 IP 来源 |
| `client_ip_header` | 空 | 合法 HTTP Header 名（RFC 7230 token），最长 64 字符 | `client_ip_source = custom` 时读取的请求头名称；该模式下必填，读取第一项，不存在时回退到直连地址 |
| `session_sliding_ttl` | `false` | `true` / `false` | 开启后，会话剩余有效期不足一半时自动续期并刷新 Cookie |
| `stats_top_links_limit` | `10` | 5–50 | `/api/stats` 返回的热门短链数量 |
| `session_ttl_hours` | `24` | 1–720 | 新建登录会话的有效期 |
| `access_retention_days` | `90` | 1–3650 | 访问记录保留天数 |
| `audit_retention_days` | `365` | 1–3650 | 审计日志保留天数 |

设置生效方式：

- `GET /api/settings` 返回全部设置字符串；`PUT /api/settings` 对本次提交的已知 key 逐一校验，任一非法值导致整次更新返回 400 且不部分写入；将 `client_ip_source` 设为 `custom` 但有效配置中缺少 `client_ip_header` 时同样返回 400。
- 保存成功后写入 `settings` 表、刷新 `Server.runtime` 内存快照、更新缓存默认 TTL/容量与探测超时、重置 balancer 探测健康状态、通知清理循环重新计时，并写入 `resource_type = "settings"` 的审计日志（详情为规范化后的键值）。
- `SERVER_URL` 环境变量只在数据库 `server_url` 为空时作为回退；`SESSION_TTL_HOURS`、`ACCESS_RETENTION_DAYS`、`AUDIT_RETENTION_DAYS` 仅在首次迁移时写入默认值，之后以数据库设置为准。

清理逻辑：

- 启动时执行一次，之后按 `cleanup_interval_hours` 周期执行。
- 访问记录早于 `access_retention_days` 会被删除。
- 审计日志早于 `audit_retention_days` 会被删除。
- 已过期的会话会被删除。
- 已过期的 Passkey 挑战会被删除；每次创建新挑战时也会顺带清理已过期记录。
- 管理员可在“系统设置 → 缓存与清理”中通过 `DELETE /api/access-logs` 或 `DELETE /api/audit-logs` 手动清空全部访问记录或操作审计，返回 `{"status":"ok","deleted":N}`；清理操作写入审计，清理操作审计后保留本次清理记录。

插件存储：

- 插件包安装到 `PLUGIN_DIR/<plugin_id>/<version>-<wasm_sha256前12位>/`，只写入规范化后的 `manifest.json` 和入口 `.wasm`。
- `Plugin.ManifestJSON` 保存规范化 Manifest（包含计算得到的 `entrypoint_sha256`）；`Plugin.ConfigJSON` 只保存非敏感配置。
- 插件密钥以 `v1:` 前缀的 AES-256-GCM 密文保存在 `PluginSecret`，同一插件全部密钥字段 JSON 序列化后整体加密。
- 加密主密钥优先使用 `SHORTURL_SECRET_KEY`（32 字节十六进制、Base64 或原始 32 字节）；未配置时首次启动生成 `DATA_DIR/secret.key`（权限 `0600`）并复用。当前不提供密钥轮换工具。
- 插件密码不会出现在 `PluginView.Config`、审计详情、访问记录或测试结果中；管理接口只返回 `secret_configured` 布尔状态。

## 6. 后端关键流程

### 6.1 认证、会话与权限

[`internal/httpapi/auth.go`](../internal/httpapi/auth.go) 支持：

- 登录：校验 bcrypt 密码，创建随机会话 token，数据库保存 SHA-256 摘要，通过 `shorturl_session` Cookie 返回。
- 会话有效期读取 `session_ttl_hours`；`session_sliding_ttl` 开启时，已认证请求若发现剩余有效期不足 TTL 的一半，会将数据库 `expires_at` 延长并刷新 Cookie（仅 Cookie 会话需要重发 Set-Cookie）。
- Cookie 属性：`HttpOnly`、`SameSite=Lax`，TLS 请求启用 `Secure`。
- API 访问：支持 `Authorization: Bearer <key>` 与 `X-API-Key`；API Key 校验哈希且必须未撤销。
- `requireAuth` 保护 `/api` 下除登录外的所有路由。
- `/api/auth/me` 返回当前用户，`/api/auth/logout` 删除当前会话。
- 登录、退出、会话强制注销及管理操作的客户端 IP 统一通过 `Server.clientIP` 按 `client_ip_source` 读取；默认 `auto` 依次尝试 `CF-Connecting-IP`、`X-Real-IP`、`X-Forwarded-For` 的第一项，再回退到 `RemoteAddr`。`client_ip_source = custom` 时读取 `client_ip_header` 指定请求头的第一项，未配置或缺失时回退到 `RemoteAddr`。
- 密码登录与 Passkey 登录共用 `Server.createSession` 创建会话并写入 `shorturl_session` Cookie，因此会话时长、滑动续期和强制注销行为一致。

Passkey（WebAuthn，实现位于 [`internal/httpapi/passkeys.go`](../internal/httpapi/passkeys.go)）：

- RP 配置优先取运行时 `server_url`（设置为空时回退 `SERVER_URL` 环境变量），否则按请求 `Origin` 或代理头 / Host 推导；RP ID 为主机名，必须通过 `protocol.ValidateRPID`，除 `localhost` 外必须使用 HTTPS，IP 地址访问会被拒绝。存在已配置的外部访问地址时，请求 Origin 的主机名必须与其一致。
- 注册（已登录）：`POST /api/auth/passkeys/register/options` 生成可发现凭据注册选项（`residentKey = required`、`userVerification = required`），并写入一次性 `PasskeyChallenge`（`kind = register`，5 分钟有效）；`POST /api/auth/passkeys/register/verify?challenge_id=...` 接收 `{name, credential}`，校验挑战、Origin、RP ID、UV 与重复凭据后保存 `PasskeyCredential`，写入 `create / passkey` 审计。名称必填且不超过 100 字符。
- 登录（公开）：`POST /api/auth/passkey/login/options` 生成无用户名可发现凭据登录选项与一次性挑战；`POST /api/auth/passkey/login/verify?challenge_id=...` 在事务中消费挑战，按凭据 ID 查找启用用户并校验签名，成功后更新 `sign_count` 与 `last_used_at`，创建会话并写入 `login / session` 审计（详情含 `method = passkey`）。失败统一返回 401，不泄露账号是否存在。
- 管理（已登录）：`GET /api/auth/passkeys` 只列出当前用户的凭据；`DELETE /api/auth/passkeys/{id}` 只允许删除当前用户自己的凭据，并写入 `delete / passkey` 审计。凭据公钥与内部 JSON 不通过 API 返回。
- 认证要求：所有 Passkey 必须验证用户存在（UV）且为可发现凭据，因此登录页可以直接免用户名登录；Passkey 是已有账号的补充登录方式，不替代账号创建时的密码。

权限规则：

- 管理员：可查看和管理全部短链、API Key、会话、访问记录、统计、插件、用户、操作审计、缓存和系统设置。
- 成员：仅能访问自己的短链、API Key、访问记录、统计和会话；只能选择管理员明确标记为“成员可用”的已启用插件目标。
- 管理员身份校验由 `isAdmin` 和处理器内的 403 检查完成。
- 不能删除当前登录用户；不能删除或停用最后一个有效管理员。
- 插件安装、升级、配置、启停、测试、清缓存和卸载仅管理员可用；插件列表仅管理员可见。`/api/plugins/available` 对所有已登录用户开放，但按角色过滤可用插件。

### 6.2 短链解析与跳转

[`internal/httpapi/links.go`](../internal/httpapi/links.go) 的 `redirect` 流程：

1. 通过 `linkutil.NormalizeRequestHost` 从 `Host` 与 `X-Forwarded-Host`、`X-Forwarded-Proto` 计算规范化请求域名（小写、去尾点、保留非 80/443 端口）。
2. 按 `(domain, code)` 解析短链：先查 `link:<domain>:<code>`；未命中且无 `linkmiss:<domain>:<code>` 负缓存时查询数据库中的域名短链并写回缓存；域名短链不存在时回退通用短链 `link:<code>`。负缓存只跳过域名短链的数据库查询，不会遮蔽通用短链。
   - 写回缓存时使用单链 `cache_ttl_seconds`（大于 0 时），否则使用系统设置 `cache_ttl_seconds`。
3. 域名短链与通用短链均不存在时，渲染 `page.render` 的 `not_found` 页面并返回 404，不写访问记录；无插件时回退 404 纯文本。
4. 短链停用或已过期时记录 403 访问并渲染 `forbidden` 页面；无插件时回退 403 文本。
5. 获取请求地域（如已加载 GeoIP，包含国家代码、国家名称、省/直辖市、城市、区县），按优先级执行 GeoIP、UA、Referer 与插件规则。`deny` 规则命中或 UA/Referer allow 列表未命中时记录 403 并渲染 `forbidden` 页面；插件返回 `page` 时记录 200 并直接返回挑战/中间页 HTML；插件返回 `error` 或求值失败时记录 503，不调用目标插件。
6. 命中带合法静态 `target_url` 的最高优先级规则（内置规则或返回 `matched: true` 的插件规则）时确定目标地址；否则使用 `balancer.SelectWithProbe` 从静态 URL / 插件目标中选择目标，插件目标解析失败时记录 503 并渲染 `error` 页面，不向访问者暴露上游错误。
7. 如果未解析出有效目标，记录 503 并渲染 `error` 页面，不向访问者暴露内部状态。
8. 执行已启用插件的 `request.guard` 链：`allow` 继续；`page` 返回插件 HTML（状态 200 并记录访问）；`deny` 返回 403 并渲染 `forbidden` 页面（可使用插件提供的脱敏文案）；`error` 或插件异常返回 503。当前短链配置了某插件的规则时，该短链跳过同一插件的全局 `request.guard`，由规则决定动作，避免重复挑战。
9. 成功时 302 跳转到最终地址，并记录状态码、请求域名、IP、国家地区（国家 + 省/市/区县）、UA、Referer、脱敏后的目标地址和时间。
10. 访问记录受 `access_log_enabled` 和 `access_log_sample_rate` 控制：关闭后不写记录，采样率小于 100 时按概率记录；无效短码 404 始终不写访问记录。

其他公开入口：

- `GET /` 只调用 `page.render` 的 `home` 页面；未命中时渲染 `not_found` / 返回 404，**不会**重定向到 `/admin/`。
- `POST /__shorturl/challenge/verify` 校验验证挑战 token，成功后由宿主签发 HMAC-SHA256 签名的 `HttpOnly` Cookie（名称由插件 ID 哈希生成），绑定插件配置修订号与过期时间。
- `GET/HEAD/POST /__shorturl/plugins/{id}/*` 转发给插件的 `http_handle`（公开上下文，`admin=false`）；`/__shorturl/admin/plugins/{id}/*` 走 `requireAuth` 并校验管理员角色（`admin=true`），同时向插件建链宿主函数传递审计操作者（插件输入上下文中不包含用户字段）。

目标校验：

- 短链响应中的 `short_url` 优先使用系统设置中的 `server_url`；为空时回退到 `SERVER_URL` 环境变量；仍为空时根据当前请求的 TLS 状态、`Host` 以及 `X-Forwarded-Proto` / `X-Forwarded-Host` 生成，避免把外部访问地址固定成 `localhost`。
- 绑定域名的短链 `short_url` 使用请求/配置推导出的协议与绑定域名（保留端口）拼成 `scheme://<domain>/<code>`；绑定域名必须经 `linkutil.NormalizeDomain` 规范化，若已启用 `domain.registry` 插件则只允许其注册域名。
- 静态目标只允许 `http` / `https`，且必须有 Host。
- 插件目标必须是已安装、已启用且对当前用户可用的插件；插件配置必须完整，目标参数必须符合 Manifest 的 `target_fields`。
- 插件规则必须是已安装、已启用且对当前用户可用的插件，并声明 `rule.evaluate`；插件配置必须完整，规则参数必须符合 Manifest 的 `rule_fields`。规则求值失败、插件停用或配置不完整时公开跳转安全失败为 503。
- 插件解析返回地址必须再次通过 `http` / `https`、有效 Host、无凭据校验；访问日志中的 query 值统一替换为 `***`，不保存签名原文。
- `single` 恰好 1 个目标；`round_robin` / `failover` 至少 2 个目标；最多 20 个目标。
- 自定义短码仅允许 `[A-Za-z0-9_-]`，长度 2–64；留空自动生成 `default_code_length`（默认 7）位随机短码。
- 单链 `cache_ttl_seconds` 允许 0–86400；0 表示跟随全局默认缓存 TTL。

### 6.3 GeoIP 与地域数据、UA / Referer / 插件规则

规则结构见 `model.Rule`，接口与前端编辑器字段一致：

- `type`: `geo`、`ua`、`ref`、`plugin`
- `mode`: `allow` 或 `deny`（`ua` / `ref` 规则必填）
- `pattern`: UA/Referer 匹配内容；`/regex/` 形式按正则匹配，否则按大小写不敏感的包含匹配（`ua` / `ref` 必填）
- `country_code`: ISO 国家/地区代码（geo 规则；匹配仍以两位代码为准）
- `plugin_id`: `type = "plugin"` 时引用的插件 ID
- `config`: `type = "plugin"` 时的规则参数，符合 Manifest `rule_fields` Schema；规则字段不允许标记为 `secret`
- `target_url`: 命中后可选覆盖的静态目标地址
- `priority`: 数字越大优先级越高，使用稳定降序排序
- 短链最多配置 64 条规则，优先级范围为 0–9999，规则匹配内容最长 2048 字节，目标 URL 最长 4096 字节。

匹配语义：

- `deny` 规则命中立即返回 403。
- 某一类型（UA 或 Referer）存在 `allow` 规则时，只有命中至少一条同类型 allow 规则的请求才允许继续；否则在遍历结束后返回 403。
- 内置规则命中后若配置了合法静态 `target_url`，最高优先级的一条覆盖基础路由选择结果。
- 插件规则在对应优先级调用 `rule_evaluate`，输入包含规则配置、白名单请求上下文、`plugin_id`、`clearance`、`challenge_endpoint` 与 `plugin_base_path`；此时 `target_url` 尚未确定，不传入该字段。
- 插件规则输出 `action` 为 `allow`、`deny`、`page`、`error`。`allow` 继续求值后续规则，`deny` 返回 403 并可使用脱敏消息，`page` 直接返回 200 HTML，`error` 或插件异常返回 503。
- 插件规则返回 `matched: true` 且动作为 `allow` 或 `page` 时，规则的合法静态 `target_url` 会写入该次规则结果（`allow` 时覆盖基础路由选择结果，`page` 时用于访问记录）；未命中（`matched: false`）不会覆盖目标。
- 同一短链存在引用某插件的规则时，该短链不再执行该插件的全局 `request.guard`；其他未配置该规则短链仍按全局守卫工作。
- 规则先于插件解析执行，被规则拒绝的请求不会调用插件或 OpenList。
- GeoIP、访问记录、审计和会话的客户端 IP 均使用同一 `client_ip_source` 配置（默认 `auto` 优先读取 `CF-Connecting-IP`、`X-Real-IP`、`X-Forwarded-For`，再回退到 `RemoteAddr`；可切换为仅直连地址、指定代理头或 `client_ip_header` 自定义请求头）。只有服务位于可信反向代理之后时才应信任代理头。
- 未加载 GeoIP 数据库时，geo 规则不会命中，但服务仍可正常运行。

GeoIP 数据格式与合并：

- [`internal/geo`](../internal/geo/geo.go) 的 `Lookup` 返回 `Location{CountryCode, CountryName, Province, City, County, ASN, ASNOrganization, ISP}`。它同时兼容 `ShortURL-GeoIP` 精简合并库和传统 `GeoLite2-City` / `GeoLite2-Country` / `GeoLite2-ASN` 数据库；传统库读取嵌套 `country`、`subdivisions`、`city` 与顶层 `autonomous_system_number` / `autonomous_system_organization`，国家名优先 `zh-CN` 再回退 `en`，缺少 `country` 时回退 `registered_country`，`subdivisions[0]` 映射为省级、`subdivisions[1]` 映射为区县。
- [`cmd/geomerge`](../cmd/geomerge/main.go) 是构建期工具：按 SHA-256 校验后下载/读取 `GeoLite2-City.mmdb`（默认 P3TERX `2026.12.16`）、`GeoLite2-ASN.mmdb`（同版本）、`GeoCN.mmdb`（默认 `v26.4.19`）和 GeoCN 的 `full.txt` 行政区划名称。先遍历 GeoLite2-City（跳过 IPv4 aliases）写入 `country_code`、`country_name`、`province`、`city`、`county`，再遍历 GeoCN 网络按 `division_code` 解析省/市/区县并写入 `isp`、覆盖对应网络，实现中国大陆优先；最后遍历 GeoLite2-ASN 网络，用顶层合并把 `asn`、`asn_organization` 叠加到已有记录，不覆盖此前的地域和 ISP 字段。
- GeoCN 的 6 位行政区划编码按省级前两位 + 地市前四位 + 区县完整编码解析；直辖市保留省/市同名（如 `北京市 / 北京市 / 朝阳区`），省直辖县级行政区如济源市写入 `county`，港澳台按 `HK`/`MO`/`TW` 国家地区代码写入。GeoCN 仅提供到地市时区县留空，不伪造县级数据。
- 合并库只打包进 Docker 镜像，不提交 `.mmdb`、下载的 `full.txt` 或临时数据库到 Git；GitHub Release 压缩包也不包含合并库。

IP 归属查询：

- `GET /api/geo/lookup` 需要登录，只接受单个 `ip` 查询参数（最长 64 字节，必须能被 `net.ParseIP` 解析），重复、缺失或非法值返回 400。
- 未加载 GeoIP 数据库时返回 503；查询成功返回 `{ip, country_code, country_name, province, city, county, asn, asn_organization, isp}`，私有、保留或未覆盖地址允许返回 200 且归属字段为空。
- 该接口只读取当前加载的只读 `.mmdb` 并规范化 IP 文本，不写数据库、不写访问记录、不要求管理员权限；访问记录、操作审计和登录会话中的 IP 表格链接均复用它。

### 6.4 多目标分发与健康探测

入口见 [`internal/httpapi/targets.go`](../internal/httpapi/targets.go) 与 [`internal/balancer/balancer.go`](../internal/balancer/balancer.go)。

常量与校验：

- 最多 20 个目标，权重 1–1000，`single` 仅 1 个目标，`round_robin` / `failover` 至少 2 个。
- 静态 URL 与插件目标可以混合；静态目标按 URL 去重，插件目标按 `plugin_id` + 规范化配置去重。
- 探测间隔 1–3600 秒；单链未填时使用 `default_probe_interval_seconds`（默认 30 秒）。
- 最多配置 30 个正常状态码，范围 100–599；单链留空时使用系统设置 `default_probe_status_codes`，该设置也为空时默认 `200–399`。
- `single`：恰好 1 个目标，不探测。
- `round_robin`：可选开启 `probe_enabled` 存活探测。
- `failover`：始终启用探测，权重视为 1；按目标顺序选择第一个健康目标。

探测行为：

- 先发 `HEAD`；网络错误或状态为 403/405/501 时，再发带 `Range: bytes=0-0` 的 `GET`。
- 单个探测请求超时由 `probe_timeout_ms` 控制（默认 2000 毫秒，范围 500–10000），不跟随重定向。
- 探测插件目标时先调用插件解析（复用插件解析缓存和 singleflight），再探测解析得到的最终地址；因此探测不会每次重新登录 OpenList。
- 健康结果按“短码 + 目标身份（静态 URL 或插件 ID + 配置摘要）+ 排序后的状态码列表”缓存 `probe_interval_seconds`。
- 轮询时并发探测所有目标；只从健康目标中按权重选择，全部不健康时回退到原始加权轮询。
- 主备模式选择第一个健康目标；全部不健康时回退到第一个目标，并在最终插件解析失败时返回 503。
- 目标权重、配置、探测状态码、插件配置/版本/启停变化后，相关短码或全局探测状态会重置。
- 保存系统设置中的探测超时、默认探测间隔或默认状态码后，会重置全部目标健康状态以按新配置重新探测。

### 6.5 缓存

[`internal/cache/cache.go`](../internal/cache/cache.go) 提供基于 `container/list` + map 的进程内 TTL + LRU 缓存：

- `Get` / `Set` / `SetTTL` / `Delete` / `DeletePrefix` / `Clear` / `Status` / `SetDefaultTTL` / `SetMaxEntries`
- 过期条目自动清理并计入统计
- 每次命中会把条目移动到 LRU 队首；写入超出 `cache_max_entries` 时先清理过期条目，再逐个淘汰队尾最久未使用条目并累计 `evictions`
- `Status` 返回 TTL、最大条目数（`max_entries`）、条目数、命中、未命中、写入、删除、过期、LRU 淘汰（`evictions`）、命中率及剩余时间列表
- `Clear` 清空所有条目并重置统计

应用侧缓存键：

- `link:<code>`：通用短链记录缓存；`link:<domain>:<code>`：域名短链记录缓存。TTL 使用单链 `cache_ttl_seconds`（大于 0 时），否则使用系统默认 `cache_ttl_seconds`（默认 300 秒）。
- `linkmiss:<domain>:<code>`：域名短链不存在负缓存，避免通用短链访问时每次回退查询数据库；TTL 使用系统默认短链缓存 TTL。
- `target:resolve:<plugin_id>:<plugin_version>:<config_revision>:<sha256>`：插件解析结果，TTL 由插件返回值决定，范围 0–3600 秒，默认 60 秒；仅成功且通过 URL 校验的结果进入缓存。
- 解析缓存摘要包含目标配置；仅当插件声明 `request.read` 权限时，才把 `link_code`、`country_code`、`client_ip` 等请求上下文纳入摘要和插件输入。没有该权限的插件（包括 OpenList）跨访客复用缓存。

缓存失效：

- 短链创建/更新/删除、插件建链完成、用户删除（带短链时）清理对应 `link:<domain>:<code>` / `link:<code>`、`linkmiss:<domain>:<code>`、`(domain, code)` 对应的 balancer 状态与插件解析缓存。
- 域名短链创建/更新/删除必须清除目标域名上的 `linkmiss` 负缓存，防止新增的域名短链被先前的通用回退负缓存遮蔽；删除域名短链后立即回退通用短链。
- 插件配置、升级、启停、删除、手动清缓存会关闭对应插件运行时（清空 token 等实例变量）并删除该插件的解析缓存。
- 宿主的全局缓存清除同时清空短链缓存、插件解析缓存、插件运行时和 balancer 健康状态。
- 修改系统设置的缓存默认 TTL/容量会立即更新缓存配置；容量变小时会立即按过期优先、LRU 次之的规则淘汰多余条目。
- 插件运行时按 `plugin_id` 缓存，键包含版本、配置修订号和 WASM SHA-256，配置/升级后重新加载。

### 6.6 插件宿主与生命周期

实现位于 [`internal/plugin`](../internal/plugin)。

Manifest 与插件包：

- 当前 `manifest_version = 1`、`api_version = "1"`、`runtime = "wasm"`。
- 插件 ID 为 3–64 位小写字母、数字、点、下划线或连字符；版本必须为 SemVer；入口必须是顶层 `.wasm` 文件名。
- 支持的扩展点：`target.resolve`、`rule.evaluate`、`page.render`、`request.guard`、`challenge.verify`、`resource.browse`、`http.handle`、`domain.registry`，至少声明一个。`challenge.verify` 依赖 `request.guard` 或 `rule.evaluate`；`request.guard` 与 `rule.evaluate` 依赖 `request.read`；`admin_pages` 依赖 `http.handle`。
- 支持权限：`http.request`、`secrets.read`、`kv.readwrite`、`request.read`、`links.write`；`links.write` 允许插件通过宿主函数创建短链。
- 配置字段、目标字段与规则字段（`config_fields` / `target_fields` / `rule_fields`）支持 `string`、`number`、`integer`、`boolean`、`select` 和 `list`，可带默认值、URI 格式、正则、上下限和选项；`secret` 仅允许用于配置字段中的字符串字段，目标字段与规则字段不允许密钥。
- `list` 字段必须声明 `item_fields`、`item_key_field`、可选的 `min_items` / `max_items` 和 `min_items` 校验；条目键在列表内唯一；不能嵌套 `list`。列表条目内允许 `secret` 字段，密钥路径规范化为 `列表字段.条目标识.子字段`。
- `secret_fields` 由宿主从顶层及列表条目中的 `secret: true` 字段规范化生成，并要求 `secrets.read`。
- `http.request` 必须声明 `allowed_hosts` 或 `allowed_host_fields`；`allowed_host_fields` 支持引用字符串字段或 `列表字段.子字段`；`allow_private_network_field` 必须指向布尔配置字段。
- `domain.registry` 要求声明一个名为 `domains` 的 `list` 配置字段，其条目包含必填、非密钥的字符串字段 `domain`；启用后短链绑定域名只能取该列表。
- `admin_pages` 最多 8 项，字段为 `key`、`title`、`route`（以 `/` 开头，不含查询/锚点/路径穿越）、`menu`、`description`；声明后插件可通过 `GET /api/plugins/pages` 暴露管理页并在后台侧栏注册菜单。
- 每组字段最多 64 个，下拉选项最多 64 个，允许主机条目最多 64 个，扩展/权限最多各 16 个，描述最多 2000 字符，占位符最多 200 字符，正则最多 512 字符。
- 资源限制：`timeout_ms` 100–10000（默认 2000）、`memory_mb` 16–256（默认 64）、`max_http_response_bytes` 64 KiB–8 MiB（默认 1 MiB）、`max_var_bytes` 16 KiB–4 MiB（默认 1 MiB）。
- 插件包必须是 ZIP，最大 32 MiB、最多 32 个文件；不允许子目录、`..` 和重复文件；Manifest 最大 512 KiB，WASM 最大 24 MiB；入口必须以 `\x00asm` 开头；可选 `entrypoint_sha256` 必须与 WASM SHA-256 一致，宿主会计算并保存实际摘要。

运行时与宿主能力：

- 使用 Extism Go SDK/Wazero，开启 WASI，禁用插件日志输出。
- 按 Manifest 扩展导出：`target_resolve`、`rule_evaluate`、`page_render`、`request_guard`、`challenge_verify`、`browse_list`、`http_handle`，以及所有插件均可实现的 `test_connection`；输入/输出为 JSON；`pdk.GetConfig` 读取 Manifest 声明的配置字段（含已合并的嵌套密钥）。
- `secrets.read` 未授权时，宿主导出配置前删除所有密钥字段。
- `request.read` 未授权时，宿主不传入请求上下文；授权时通过白名单提供 `link_code`、`code`、`target_url`、`country_code`、`client_ip`、`user_agent`、`referer`、`path`、`method`、`host`、`base_url`。
- `page.render` 输入 `{page, context}`，支持 `home`、`forbidden`、`not_found`、`error`（503）；页面上下文包含 `page`、`status`、`code`、`path`、`host`、`base_url`、`message`，声明 `request.read` 时再附加白名单请求字段。返回 HTML 最大 512 KiB，必须为 UTF-8 且非空；宿主会对已知密钥脱敏。
- `request.guard` 输入 `{context}`，上下文额外包含 `plugin_id`、`clearance`、`challenge_endpoint`、`plugin_base_path`；返回 `action` 为 `allow`、`page`（自定义 HTML）、`deny`（消息）或 `error`。
- `rule.evaluate` 输入 `{rule_config, context}`；上下文按 `request.read` 白名单过滤，并额外提供 `plugin_id`、`clearance`（验证通过 Cookie 是否有效）、`challenge_endpoint` 与 `plugin_base_path`。输出 `{action: "allow"|"deny"|"page"|"error", matched, html, message}`：`page` 返回 200 HTML，`deny` 返回 403，`error` 或插件异常返回 503；`matched: true` 且动作为 `allow`/`page` 时应用规则的静态 `target_url`（`allow` 覆盖跳转目标，`page` 写入访问记录）。返回 HTML 与消息会校验 UTF-8、大小上限并对已知密钥脱敏。
- `challenge.verify` 输入 `{token, context}`，返回 `{ok, clearance_ttl_seconds, error_code, message}`；宿主将有效期限制在 60 秒–24 小时，并签发绑定插件 ID 与配置修订号的 HMAC Cookie；配置修订变化后旧 Cookie 自动失效。
- `resource.browse` 输入 `{source, path, page, page_size}`，返回 `{ok, sources, source, path, parent, entries, total, page, page_size}`；宿主限制来源最多 32 个、路径 4096 字节、单页最多 100 条、单次响应条目最多 200 条，并将目录设置为不可选、文件设置为可选。
- `http.handle` 输入 `{method, path, query, body, content_type, context}`，上下文只含 `plugin_id`、`plugin_base_path`、`admin`、`host`、`request_host`、`base_url` 以及声明 `request.read` 时的白名单请求字段，不传递用户 ID、用户名或角色。返回状态码 200–499、Content-Type 仅允许 `text/html`、`application/json`、`text/plain`，响应体最大 512 KiB；插件应自行检查 `context.admin` 以区分管理员与公开接口。
- `links.write` 提供宿主函数 `shorturl_create_link`，插件传入 `{code, code_length, destination_url, domain, active, expires_at, cache_ttl_seconds}`；宿主重新校验权限、配置、URL、短码、域名、TTL 和唯一冲突，并由管理路由上下文写入带真实操作者的审计日志。
- `http.request` 由宿主函数 `shorturl_http` 提供：只支持 `GET`、`POST`、`HEAD`；请求体最多 256 KiB、请求头最多 32 个；禁止 `Host`、`Cookie`、`Proxy-Authorization`、连接相关头等；只允许 Manifest 声明的固定主机或配置字段给出的 origin。
- 出站请求在连接前解析并校验目标 IP：默认拒绝 loopback、私网、CGNAT、组播、未指定地址和特殊用途地址；`allow_private_networks` 开启后允许受信的私网/loopback，但 `169.254.0.0/16`、`fe80::/10`、云元数据地址（含 `169.254.169.254`、`100.100.100.200`、`fd00:ec2::254`）始终拒绝；不跟随重定向、不转发 Cookie、不读取 `Set-Cookie`，限制响应体大小。
- `kv.readwrite` 对应 Extism 插件实例变量（`pdk.GetVar` / `SetVar`），受 `max_var_bytes` 限制；当前只保存在运行时内存中，重启或清缓存后清空，不提供跨重启持久 KV。
- 同一插件运行时的 WASM 调用通过互斥锁串行化；相同解析缓存键的并发未命中用 singleflight 合并。
- 每次解析都会再次校验：插件启用、配置完整、目标参数符合 Schema、解析结果 URL 合法。失败时错误码映射为 `invalid`、`not_configured`、`disabled`、`unavailable` 等，公开跳转统一返回 503 通用文案。
- 插件管理页面与公开 HTTP 都经 `internal/httpapi/plugin_runtime.go` 转发：管理路由强制登录并校验管理员角色；响应统一设置 `Cache-Control: no-store` 与 `X-Content-Type-Options: nosniff`；查询串最大 2 KiB，转发请求体最大 64 KiB。

生命周期：

1. 安装：校验 ZIP 与 Manifest，写入包目录，保存为禁用状态；重复 ID 返回 409。
2. 配置：只保存非敏感字段与密钥；密钥字段留空保持原值，显式清除非必需密钥；保存后配置修订号递增并使缓存/运行时失效。
3. 测试：调用 `test_connection`，记录测试时间、状态和脱敏后的步骤结果；可在请求体传入 `target_config` 以测试指定目标参数。
4. 启用：要求配置完整、WASM 文件存在且能加载；成功后状态为 `ready`。启用前界面展示权限确认。
5. 升级：校验同 ID 新包，保留仍存在的非敏感配置和密钥字段；若权限、主机限制、密钥字段或内网开关定义发生变化，升级后自动禁用，等待管理员重新确认。
6. 停用/删除：停用关闭运行时并清理解析缓存；删除要求插件已禁用且未被任何短链目标或规则引用，同时删除密钥记录和包目录。
7. 手动清缓存：关闭该插件运行时、清空 token 等运行时变量，并删除该插件的解析缓存。

### 6.7 操作审计、访问记录与统计

- 写操作通过 `Server.audit` 记录 `user_id`、`action`、`resource_type`、`resource_id`、`ip`、`detail_json`。
- 插件安装、升级、配置、启停、测试、清缓存、删除均记录操作者与资源 ID；配置变更只记录字段名，不记录值；测试只记录脱敏后的步骤结果。
- 审计列表按 `id DESC` 服务端分页返回，`page` 默认 1、`page_size` 默认 20（最大 100）；响应为 `{items, total, page, page_size}`，并只对当前页记录批量补充当前用户名。
- 前端显示规则：
  - 用户仍存在：显示用户名。
  - 用户已删除：显示 `已删除用户 #<id>`。
  - 无用户信息：显示“系统”。
- 访问记录按 `id DESC` 服务端分页并返回相同结构；插件解析成功后写入脱敏目标（query 值替换为 `***`），插件解析失败写入 503 且不写目标地址。
- `GET /api/access-logs` 支持可选筛选参数并按 AND 组合：`code`（完整短码，2–64 位，区分大小写）、`status`（100–599）、`ip`（包含匹配）、`country_code`（两位 ISO 国家地区代码，输入不区分大小写）、`province` / `city` / `county`（包含匹配，最长 128 字节）、`user_agent` / `referer`（包含匹配）、`start_time` / `end_time`（RFC3339，包含起止边界）。重复、空值或超长参数返回 400；`start_time` 晚于 `end_time` 返回 400；文本包含匹配会转义 SQLite `LIKE` 的 `%`、`_`、`\`。
- `GET /api/audit-logs` 仅管理员可用，支持可选筛选参数并按 AND 组合：`user_id`（正整数，可筛选已删除用户的历史记录）、`action` / `resource_type`（精确匹配，最长 64 字节）、`resource_id`（包含匹配，最长 128 字节）、`ip`（包含匹配，最长 64 字节）、`start_time` / `end_time`（RFC3339，包含起止边界）。重复、空值、非法值、超长参数或起止时间倒置返回 400；包含匹配复用同一套 SQLite `LIKE` 通配符转义逻辑。
- 访问记录、操作审计和登录会话表格中的 IP 使用 `el-button link type="primary"` 展示，点击后打开 `IPLookupDialog.vue`；弹窗通过 `el-descriptions` 展示 IP、国家地区、省/直辖市、城市、区县、ASN、运营商与网络组织，加载失败可重试，空归属使用 `el-text` 说明，不展示原始 JSON。
- 成员访问记录和统计通过 `link_id IN (SELECT id FROM links WHERE owner_id = ?)` 子查询限制范围，不把全部短链 ID 拉入 Go 内存；`access_logs` 建立 `(link_id, id)` 复合索引，审计列表按主键倒序分页。
- 筛选条件始终叠加成员范围；访问记录短码、状态、国家地区代码和审计日志 `user_id` 等精确条件优先利用既有索引（`country_code` 建立索引），时间范围利用 `created_at` 索引，包含匹配只扫描已缩小后的候选集，不为 IP、省市区县名称、UA、Referer、资源 ID 模糊查询新增写放大索引。
- 页码范围超出总页数时夹紧到最后一页，总数为 0 时返回 `page=1`；非法 `page` / `page_size` 返回 400；无数据时 `items` 必须是 `[]` 而不是 `null`。
- `LogsView.vue` 按页懒加载访问记录/审计日志，不再预取最近 500 条；切换访问记录/操作审计、页码或每页条数都会重新请求，并丢弃过期响应，避免旧请求覆盖新结果。两类日志筛选区均放在卡片内容顶部、表格上方，使用 `el-form` + `FormInstance` + `:rules`，可通过卡片头部按钮配合 `ElCollapseTransition` 折叠/展开，折叠时显示已应用筛选条件数量，收起不会清空已应用条件，表格高度随展开状态调整：
  - 访问记录：短码为 `el-select`（`filterable`、`clearable`、`allow-create`，选项来自当前短链接并用 `allow-create` 兼容历史已删除短码），状态为 `el-select`，IP、国家地区、省/直辖市、城市、区县、User-Agent、Referer 为 `el-input`，访问时间为 `el-date-picker` 的 `datetimerange`；表格“国家地区”列展示 `国家名称 · 省 / 市 / 区县`，国家名称缺失时回退国家代码，历史记录仍兼容展示。
  - 操作审计：操作用户为 `el-select`（`filterable`、`clearable`，选项来自用户列表并补充当前页已删除用户），动作和资源类型为 `el-select`（`filterable`、`clearable`、`allow-create`，支持输入精确值），资源 ID 和 IP 为 `el-input`，操作时间为 `el-date-picker` 的 `datetimerange`。
  - 两类筛选各自保留表单与已应用条件；点击查询或重置后回到第 1 页，分页仍由服务端执行。
- 统计接口返回总访问量、按 IP 去重访客数和访问量最高的短码列表。
- 统计接口热门短链数量由 `stats_top_links_limit` 控制（默认 10，范围 5–50）。
- 访问记录写入开关、采样率和客户端 IP 来源由系统设置控制；关闭访问记录不会影响跳转。
- 用户创建与密码修改的最小长度由 `password_min_length` 控制（默认 8，范围 8–64）。
- 管理员可通过 `DELETE /api/access-logs` 与 `DELETE /api/audit-logs` 手动清空日志；两个接口均返回删除条数，清理访问记录写入 `resource_type = "access_log"` 审计，清理操作审计先清空旧记录再写入本次 `resource_type = "audit_log"` 审计。

### 6.8 用户删除的级联规则

删除用户时在一个 GORM 事务中：

1. 查询该用户的短链。
2. 删除这些短链关联的访问记录。
3. 删除短链。
4. 删除该用户的 API Key。
5. 删除该用户的会话。
6. 删除该用户的 Passkey 凭据与 Passkey 挑战。
7. 删除用户本身。

事务成功后清理对应短链缓存和负载均衡状态；若删除了短链，同时清理插件解析缓存。审计日志保留，用于追溯历史操作。

## 7. 官方插件

官方插件仓库：[lyimoexiao/shorturl-plugins](https://github.com/lyimoexiao/shorturl-plugins)。插件均为独立实现，与任何上游服务方无隶属关系；每个插件源码位于仓库 `plugins/<name>/`，包含 `manifest.json`、Go 逻辑、单测和 `scripts/build.sh` / `package.sh`。插件模块使用 Go 1.24 与 `github.com/extism/go-pdk`，通过 `//go:wasmexport` 导出。

### 7.1 OpenList（`official.openlist` 0.2.0）

- 扩展：`target.resolve`、`resource.browse`；权限：`http.request`、`secrets.read`、`kv.readwrite`。
- 配置 `instances` 为 `list` 字段（`item_key_field = "id"`，1–8 项），每项包含 `id`、`name`、`base_url`（支持路径前缀）、`username`、`password`（secret）；顶层另有 `request_timeout_ms`、`cache_ttl_seconds`、`allow_private_networks`。`allowed_host_fields` 引用 `instances.base_url`，每个实例单独保存凭据，密钥路径形如 `instances.<id>.password`。
- 目标字段：`instance`（可选，留空使用第一个实例）与 `path`（必填，以 `/` 开头）；短链可配置多个插件目标，分别指向不同实例或不同文件。
- 连接测试与解析：`GET /ping` → `POST /api/auth/login` → `GET /api/fs/get?path=...` 读取 `data.raw_url`；遇到 401/403 清除 token 并重登重试一次；拒绝目录、空地址、非 `http(s)` 或带凭据地址。
- `browse_list` 导出支持 Explorer：返回实例列表与目录条目，支持分页，供前端 `PluginExplorerDialog` 浏览并选择单文件或多文件。
- token 只保存在插件运行时变量中；宿主日志、审计、测试结果与访问记录均不泄露密码、token 或签名原文。

### 7.2 自定义页面（`official.custom-pages` 0.1.0）

- 扩展：`page.render`；无额外权限。
- 可分别配置并开启默认页 `home`、403、404 与 503（`error`）页面；每个页面支持开关、标题与自定义 HTML，内置响应式模板在留空时使用。
- 模板支持 `{{status}}`、`{{title}}`、`{{code}}`、`{{path}}`、`{{message}}` 占位符并转义输出；内置模板跟随 `prefers-color-scheme` 并支持宿主传入的 `theme`。
- 与公共短链插件同时接管 `/` 时，前一个启用的 `home` 页面生效；默认页未启用时 `/` 返回 404，绝不跳转 `/admin/`。

### 7.3 验证挑战（`official.challenge` 0.2.0）

- 扩展：`request.guard`、`challenge.verify`、`rule.evaluate`；权限：`http.request`、`secrets.read`、`request.read`；`allowed_hosts` 为 Cloudflare Turnstile 与 Google reCAPTCHA 校验端点。
- 支持 `provider`（`turnstile` / `recaptcha`）、`site_key`、`secret_key`（secret）、页面标题/说明、`clearance_minutes`（1–1440）。
- 全局守卫模式的触发条件：`link_codes`、`ua_contains`、`exclude_ua_contains`、`referer_contains`、`country_codes`；命中后返回挑战页，用户完成验证后由 `POST /__shorturl/challenge/verify` 校验并签发带配置修订号的宿主 Cookie。
- 规则模式通过 `rule_fields` 单独配置 `ua_contains`、`exclude_ua_contains`、`referer_contains`、`country_codes`，不继承全局守卫的触发条件；`provider`、密钥、页面文案与有效期仍使用插件配置。条件命中且未持有清除 Cookie 时返回 `page`，已清除或条件不命中返回 `allow`（命中状态分别通过 `matched` 标识），配置异常返回 `error`。
- 条件不命中直接放行；验证服务不可用时返回 `error` 导致跳转 503（安全失败）。同一短链配置挑战规则后不再执行本插件的全局守卫。

### 7.4 中间页（`official.interstitial` 0.1.0）

- 扩展：`request.guard`；权限：`request.read`。
- 触发条件：`link_codes`、`ua_contains`、`exclude_ua_contains`、`referer_contains`、`country_codes`。
- 可配置倒计时 `delay_seconds`（0–60，0 表示仅手动点击）、标题、说明、按钮文案与是否显示完整目标地址；展示目标主机与目标 URL（转义输出）后进行跳转。

### 7.5 公共短链（`official.public-links` 0.1.0）

- 扩展：`page.render` + `http.handle`；权限：`links.write`。
- 默认页 `/` 展示公共短链创建表单；表单提交到插件专属接口 `/__shorturl/plugins/official.public-links/api/links`，由宿主 `shorturl_create_link` 创建短链并返回 `short_url`。
- 配置：`title`、`description`、`scope_to_host`（按当前访问域名创建，默认开启）、`allow_custom_code`、`code_length`。
- 当 `scope_to_host` 开启且启用多域名插件 `domain.registry` 时，宿主只允许创建当前已注册域名下的短链；两者兼容，公共插件创建的域名短链可被多域名插件管理页直接管理。
- 默认页是一张独立公共页面，标题来自 `title` 配置；支持 `prefers-color-scheme` 与 `?theme` 亮暗主题。

### 7.6 多域名短链（`official.multidomain` 0.1.0）

- 扩展：`http.handle` + `domain.registry`；权限：`links.write`；声明 `admin_pages`（菜单标题“多域名短链”，路由 `/`）供后台侧栏和 iframe 页面使用。
- 配置 `domains` 为 `list` 字段（`domain`、`label`，1–32 项），另含 `allow_custom_code`、`code_length`、`page_title`、`page_description`。
- 后台页面按域名筛选并创建短链；相同短码可在不同域名下指向不同目标，互不冲突；管理接口仅接受 `context.admin = true` 的请求，公开路由调用会返回 403。
- 页面内不重复宿主 `.page-heading` 已显示的标题，跟随宿主亮暗主题。

### 7.7 构建与打包

- 每个插件的 `scripts/build.sh` 先运行 `go test ./internal/<pkg>`，再以 `CGO_ENABLED=0 GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared` 生成 `plugin.wasm`。
- `scripts/package.sh` 生成 `dist/<plugin-id>-<version>.zip` 与 `.sha256` 校验文件；`plugin.wasm`、`dist/` 和 ZIP 不提交 Git。
- 管理后台“插件管理”上传 ZIP 安装或升级，无需手工改文件。
- 插件仓库 `.github/workflows/ci.yml` 对六个插件分别执行 `gofmt` 检查、`go vet`、`go test`、WASM 构建与 ZIP 打包；`.github/workflows/release.yml` 在推送 `v*` tag 时重新打包全部插件，并把所有 ZIP、各自的 `.sha256` 与汇总 `checksums.txt` 发布到 GitHub Release。构建插件需要 Go 1.24 或更高版本。

## 8. HTTP 接口清单

所有 `/api` 接口（除登录外）都需要有效会话、API Key 或 Bearer key。错误响应格式为 `{"error":"..."}`。

| 方法与路径 | 权限 | 说明 |
| --- | --- | --- |
| `GET /health` | 公开 | 健康检查 |
| `GET /` | 公开 | 调用 `page.render` 的 `home` 页面；未命中返回 404，不跳转后台 |
| `POST /__shorturl/challenge/verify` | 公开 | 校验验证挑战 token 并签发宿主清理 Cookie |
| `GET/HEAD/POST /__shorturl/plugins/{id}/*` | 公开 | 转发到插件公开 `http_handle`（`admin=false`） |
| `/__shorturl/admin/plugins/{id}/*` | 已登录管理员 | `requireAuth` 后转发到插件管理 `http_handle`（`admin=true`，携带审计操作者） |
| `POST /api/auth/login` | 公开 | 登录并写 Cookie |
| `POST /api/auth/passkey/login/options` | 公开 | 生成 Passkey 免密登录选项与一次性挑战 |
| `POST /api/auth/passkey/login/verify` | 公开 | 校验 Passkey 断言、创建会话并写 Cookie（`challenge_id` 查询参数） |
| `POST /api/auth/logout` | 已登录 | 注销当前会话 |
| `GET /api/auth/me` | 已登录 | 当前用户 |
| `GET /api/auth/passkeys` | 已登录 | 当前用户的 Passkey 列表 |
| `POST /api/auth/passkeys/register/options` | 已登录 | 生成当前用户的 Passkey 注册选项与一次性挑战 |
| `POST /api/auth/passkeys/register/verify` | 已登录 | 校验并保存 Passkey（`challenge_id` 查询参数，请求体含 `name` 与 `credential`） |
| `DELETE /api/auth/passkeys/{id}` | 已登录 | 删除当前用户自己的 Passkey |
| `GET /api/links` | 已登录 | 管理员全部，成员仅自己 |
| `POST /api/links` | 已登录 | 新建短链（静态/插件目标） |
| `PUT /api/links/{id}` | 已登录 | 更新短链（含启停） |
| `DELETE /api/links/{id}` | 已登录 | 删除短链 |
| `GET /api/users` | 管理员 | 用户列表 |
| `POST /api/users` | 管理员 | 新增用户 |
| `PUT /api/users/{id}` | 管理员 | 更新角色、状态、密码 |
| `DELETE /api/users/{id}` | 管理员 | 删除用户并级联清理 |
| `GET /api/sessions` | 已登录 | 管理员全部，成员仅自己 |
| `DELETE /api/sessions/{id}` | 已登录 | 强制注销会话 |
| `GET /api/api-keys` | 已登录 | 管理员全部，成员仅自己 |
| `POST /api/api-keys` | 已登录 | 创建密钥，原始值只返回一次 |
| `POST /api/api-keys/{id}/revoke` | 已登录 | 撤销密钥 |
| `DELETE /api/api-keys/{id}` | 已登录 | 仅允许删除已撤销密钥 |
| `GET /api/access-logs` | 已登录 | 管理员全部，成员仅自己的短链；支持 `page` / `page_size` 服务端分页，以及 `code`、`status`、`ip`、`country_code`、`province`、`city`、`county`、`user_agent`、`referer`、`start_time`、`end_time` 组合筛选 |
| `DELETE /api/access-logs` | 管理员 | 清理全部访问记录，返回删除条数并写入审计 |
| `GET /api/audit-logs` | 管理员 | 支持 `page` / `page_size` 服务端分页，以及 `user_id`、`action`、`resource_type`、`resource_id`、`ip`、`start_time`、`end_time` 组合筛选 |
| `DELETE /api/audit-logs` | 管理员 | 清理全部操作审计，返回删除条数并保留本次清理审计 |
| `GET /api/geo/lookup` | 已登录 | 单个 `ip` 查询参数；返回国家地区、省市区县、ASN、网络组织与运营商；未配置 GeoIP 时返回 503 |
| `GET /api/stats` | 已登录 | 管理员全部，成员仅自己短链 |
| `GET /api/settings` | 管理员 | 返回全部运行时设置（字符串键值 map） |
| `PUT /api/settings` | 管理员 | 校验并更新设置，立即刷新缓存、探测、清理周期和访问/会话策略 |
| `GET /api/cache` | 管理员 | 缓存状态和明细（含 TTL、最大条目数、淘汰数及插件解析键） |
| `DELETE /api/cache` | 管理员 | 清除全部缓存、插件运行时和探测状态 |
| `GET /api/plugins/available` | 已登录 | 已启用且当前用户可用的插件目标与规则 Schema |
| `GET /api/plugins/pages` | 管理员 | 已启用插件声明的管理页面列表（含 `frame_url`、菜单标题与说明） |
| `GET /api/plugins` | 管理员 | 已安装插件、配置状态、密钥配置状态和权限 |
| `POST /api/plugins/install` | 管理员 | 上传插件 ZIP（multipart 字段 `package`） |
| `POST /api/plugins/{id}/upgrade` | 管理员 | 上传升级包（multipart 字段 `package`） |
| `PUT /api/plugins/{id}/config` | 管理员 | 保存配置、`member_usable`、`clear_secret_fields` |
| `POST /api/plugins/{id}/enable` | 管理员 | 校验配置并加载运行时后启用 |
| `POST /api/plugins/{id}/disable` | 管理员 | 停用并清理运行时/解析缓存 |
| `POST /api/plugins/{id}/test` | 管理员 | 运行 `test_connection`，可带 `target_config` |
| `POST /api/plugins/{id}/browse` | 已登录（非管理员需 `member_usable`） | 调用 `resource.browse` 插件的 `browse_list` 浏览实例与目录 |
| `POST /api/plugins/{id}/cache/clear` | 管理员 | 清除该插件运行时和解析缓存 |
| `DELETE /api/plugins/{id}` | 管理员 | 仅允许删除已禁用且无短链目标或规则引用的插件 |
| `GET /admin/*` | 公开静态资源 | 管理后台 SPA |
| `GET /{code}` | 公开 | 按请求域名解析域名短链并回退通用短链；执行规则、守卫后 302 跳转 |

## 9. 前端架构

### 9.1 路由

路由定义见 [`web/src/router/index.ts`](../web/src/router/index.ts)，history base 为 `/admin/`。

| 路径 | 路由名 | 组件 | 权限 |
| --- | --- | --- | --- |
| `/login` | `login` | `LoginView` | 公开；已登录会跳转总览 |
| `/` | `overview` | `DashboardView` | 需登录 |
| `/links` | `links` | `LinksView` | 需登录 |
| `/keys` | `keys` | `ApiKeysView` | 需登录 |
| `/access` | `access` | `LogsView` (`kind=access`) | 需登录 |
| `/sessions` | `sessions` | `SessionsView` | 需登录 |
| `/passkeys` | `passkeys` | `PasskeysView` | 需登录 |
| `/users` | `users` | `UsersView` | 管理员 |
| `/plugins` | `plugins` | `PluginsView` | 管理员 |
| `/audit` | `audit` | `LogsView` (`kind=audit`) | 管理员 |
| `/cache` | `cache` | `CacheView` | 管理员 |
| `/settings` | `settings` | `SettingsView` | 管理员 |
| `/plugin-pages/:pluginId/:pageKey` | `plugin-page` | `PluginPageView` | 管理员 |

所有页面组件使用动态 `import()` 懒加载。守卫会先恢复会话，再根据 `requiresAuth`、`admin` 和当前用户角色重定向。

### 9.2 布局与导航

[`web/src/components/AdminLayout.vue`](../web/src/components/AdminLayout.vue) 负责：

- 固定左侧 Sider，宽度 232px（1200px 以下为 200px）。
- 品牌区与底部用户区固定，中间 `el-menu` 导航（管理员额外显示用户、插件、审计、缓存、设置，以及 `/api/plugins/pages` 返回的插件管理页面菜单）包裹在 `el-scrollbar` 中，仅菜单滚动。
- 所有已登录用户都显示“Passkey”菜单，用于管理自己的免密登录凭据。
- 底部用户下拉提供退出登录；右侧放主题切换圆形 `el-button`，带 Tooltip 和 `aria-label`。
- 主内容区 `.admin-main` 内使用 `el-scrollbar`，依次渲染 `.page-heading` 标题与 `RouterView`。

没有顶部 Header。页面标题由 `menuTitle` 映射到当前路由；插件页面路由使用插件在 `admin_pages` 中声明的 `title`。点击插件菜单后进入 `/admin/plugin-pages/:pluginId/:pageKey`，由 `PluginPageView.vue` 在主内容区 iframe 渲染插件页面；宿主标题仍在 `.page-heading` 显示一次。

### 9.3 Pinia stores

| Store | 文件 | 职责 |
| --- | --- | --- |
| `session` | `web/src/stores/session.ts` | 恢复、密码登录、Passkey 登录、退出、当前用户与加载状态 |
| `admin` | `web/src/stores/admin.ts` | 短链、用户、API Key、统计、设置；`loadSettings` 解析 `/api/settings` 字符串 map 为带类型的 `SystemSettings` |
| `theme` | `web/src/stores/theme.ts` | 亮暗主题、系统偏好、`localStorage` 持久化、`html.dark` 切换 |

主题细节：

- 存储键：`shorturl-theme`，值为 `light` 或 `dark`。
- 首次无存储值时根据 `prefers-color-scheme: dark` 初始化。
- `main.ts` 在挂载前调用 `applyThemeMode(resolveThemeMode())`。
- 切换时更新根节点 `dark` class 和 `color-scheme`。
- [`DashboardView.vue`](../web/src/components/DashboardView.vue) 从 `--el-*` CSS 变量读取图表颜色，主题切换后重绘 ECharts。

### 9.4 主要页面组件

| 组件 | 职责 |
| --- | --- |
| `LoginView.vue` | Element Plus 登录卡片、用户名密码表单、Passkey 登录入口、表单校验、右上角主题切换 |
| `DashboardView.vue` | 统计卡片、热门短链 ECharts、最近短链表格 |
| `LinksView.vue` | 短链列表、开关启停、分页、目标摘要、打开新建/编辑抽屉 |
| `LinkFormDialog.vue` | 右侧 `el-drawer`，编辑路由模式、静态/插件目标、探测、单链缓存 TTL、规则、过期时间 |
| `PluginFieldControl.vue` | 根据插件 Schema 映射 Element Plus 输入控件 |
| `PluginScalarControl.vue` | 标量字段控件（输入、数字、开关、下拉、密钥） |
| `PluginListField.vue` | `list` 字段可视化列表编辑器，支持条目增删、上下移动与嵌套密钥已配置状态 |
| `PluginExplorerDialog.vue` | `resource.browse` 资源浏览 Dialog，支持实例切换、目录导航、分页与多选追加文件 |
| `PluginPageView.vue` | 插件管理页面 iframe 容器，加载 `/api/plugins/pages` 并同步亮暗主题 |
| `PluginsView.vue` | 插件列表、安装/升级、配置 Drawer、测试、启停、清缓存、删除 |
| `RuleEditor.vue` | GeoIP / UA / Referer 可视化规则编辑器 |
| `ApiKeysView.vue` | API Key 列表、创建弹窗、一次性展示、撤销与删除 |
| `LogsView.vue` | 访问记录与操作审计共用视图；服务端分页、倒序序号、审计详情弹窗、可折叠的多维组合筛选（访问记录支持国家地区、省、市、区县组合查询） |
| `IPLookupDialog.vue` | 可复用的 IP 归属信息弹窗；访问记录、操作审计和会话表格的 IP 点击后调用 `/api/geo/lookup`，以 `el-descriptions` 展示地域、ASN、运营商和网络组织 |
| `SessionsView.vue` | 查看有效会话和强制注销；IP 可点击查看归属信息 |
| `PasskeysView.vue` | 管理当前账号的 Passkey：列表、同步状态、添加 Dialog、删除确认 |
| `UsersView.vue` | 用户列表、新增/编辑弹窗、修改密码、删除 |
| `CacheView.vue` | 缓存指标（含容量上限与 LRU 淘汰）、短链/插件解析条目表、刷新与清除 |
| `SettingsView.vue` | 分区配置基础短链、缓存清理、探测默认值、访问会话安全与日志保留等全部运行时设置；“缓存与清理”提供清理访问记录和清理操作审计按钮 |
| `TablePagination.vue` | 统一 `el-pagination` 封装 |

### 9.5 短链表单与目标编辑

[`LinkFormDialog.vue`](../web/src/components/LinkFormDialog.vue) 使用 `el-drawer`：

- `direction="rtl"`、宽度 `760px`、关闭前不点击遮罩关闭。
- `el-form` + `:rules` 校验路由模式、探测间隔、单链缓存 TTL、目标 URL/插件选择及动态目标字段。
- 单目标 / 负载均衡 / 主备探测使用 `el-radio-group` + `el-radio-button`。
- 每条目标通过 `el-select` 选择“静态 URL”或“插件目标”；插件目标从 `/api/plugins/available` 中按 `target.resolve` 过滤已启用插件，并按 `target_fields` 自动生成 Element Plus 控件。
- 支持绑定域名（`domain`，留空表示任意域名）；启用 `domain.registry` 插件时服务端限制为已注册域名。
- `resource.browse` 插件目标显示“浏览选择”按钮，打开 `PluginExplorerDialog`；负载均衡或主备模式下选择多个文件会自动追加为多个插件目标，最多 20 个。
- 多目标通过 `el-row` / `el-col` 可视化编辑 URL、插件、权重，支持上移、下移、添加和删除。
- 负载均衡模式显示“存活探测” `el-switch`；主备模式总是显示探测参数。
- 正常状态码使用 `el-select` 多选、`filterable`、`allow-create`，最终转为去重排序整数。
- 单链缓存 TTL 使用 `el-input-number`（0–86400 秒），0 表示跟随系统默认缓存 TTL；列表快速开关启停时会保持该字段不被重置。
- 插件目标配置禁止手写 JSON，字段默认值、必填、URI、正则、数值上下限由 `pluginFields.ts` 统一生成与校验。

[`RuleEditor.vue`](../web/src/components/RuleEditor.vue) 不使用 JSON 文本域：

- 每条规则是独立 `el-card`。
- 可用 `el-dropdown` 添加 GeoIP、UA、Referer 与支持 `rule.evaluate` 的插件规则。
- 规则类型、匹配动作、优先级、国家地区、匹配内容、规则插件与动态 `rule_fields` 全部使用 Element Plus 表单控件；插件规则字段由 `pluginFields.ts` 生成校验与提交 payload。
- 规则字段通过 `prop` 路径挂载到外层短链 `el-form`，由 `FormInstance.validate()` 统一校验；不得回退为 JSON 文本域。
- 支持调整顺序和删除，请求时再序列化为 `rules`。

### 9.6 插件管理页

[`PluginsView.vue`](../web/src/components/PluginsView.vue) 遵循统一 Element Plus 规范：

- `el-table` + `TablePagination` + `v-loading` + `el-empty`，操作列固定右侧。
- 启用状态使用 `el-switch`；启用前通过 `ElMessageBox.confirm` 展示权限清单。
- 安装与升级使用 `el-dialog` + `el-upload` 上传 ZIP。
- 配置使用右侧 `el-drawer`，根据 `config_fields` 由 `PluginFieldControl` 生成 `el-form`；支持 `list` 字段卡片列表（增删、上移、下移、唯一键校验）和嵌套密钥路径的“已配置/未配置”状态，留空保持原值，已配置的非必需密钥可勾选清除。
- 测试结果使用 `el-dialog`，展示 `test_connection` 返回的步骤表格；当前页面默认测试 ping/登录，测试 API 支持携带 `target_config` 以测试目标路径。
- 删除、清缓存使用 `ElMessageBox.confirm`；已启用插件不能直接删除，服务端同时校验短链目标与规则引用。
- 所有错误提示使用 `ElMessage`，不使用手写 JSON 配置或 JSON 表格单元格。

### 9.7 构建与分包

[`web/vite.config.ts`](../web/vite.config.ts)：

- 路由组件全部懒加载。
- `manualChunks` 将依赖拆成 `vendor-vue`、`vendor-element-plus`、`vendor-echarts`、`vendor-axios` 和其他 `vendor`。
- 不要把 Element Plus、ECharts、Vue 家族重新合并进单个巨大 chunk。
- 不要提交 `web/dist`。

## 10. 本地开发与验证

### 10.1 运行

前端包管理使用 pnpm 10.34.10，版本由 `web/package.json` 的 `packageManager` 声明。

```bash
cd web
pnpm install
pnpm run dev
```

另开终端：

```bash
go run ./cmd/server
```

如需本地区县查询，可先生成合并库；`internal/config` 会按 `shorturl-geo.mmdb` → `GeoLite2-City.mmdb` → `GeoLite2-Country.mmdb` 顺序自动发现 `DATA_DIR` 下的数据库：

```bash
go run ./cmd/geomerge -out data/shorturl-geo.mmdb
```

注意：当前 `vite.config.ts` 同时把 `/admin` 代理到了 `8080`。在已经存在 `web/dist` 时，访问 `http://localhost:5173/admin/` 会返回 Go 提供的构建产物，而不是 Vite 的实时源码页面。验证前端改动时请先重新执行 `pnpm run build`，不要误以为 HMR 已更新页面；如果要调试 Vite 源码页面，应先确认请求实际命中哪一侧。

官方插件在独立仓库构建（以 OpenList 为例，其他插件替换目录名）：

```bash
git clone https://github.com/lyimoexiao/shorturl-plugins.git
cd shorturl-plugins/plugins/openlist
./scripts/build.sh
./scripts/package.sh
```

### 10.2 静态检查与测试

```bash
cd web
pnpm install --frozen-lockfile
pnpm run lint
pnpm run build
```

`pnpm run build` 会先执行 `vue-tsc --noEmit`，再执行 Vite 构建。

```bash
gofmt -w cmd internal
go vet ./...
go test ./...
go test -race ./...
```

当前主仓库已覆盖 GeoIP 合并与查询（含区县、ASN、网络组织、ISP）、IP 归属接口鉴权与校验、访问记录地域筛选、域名规范化与多域名回退缓存、插件 Manifest/列表字段/规则字段/包校验、密钥加密（含嵌套路径）、URL 校验、出站安全、页面/守卫/规则求值/挑战/浏览/建链宿主能力、插件生命周期、缓存 TTL/前缀删除、负载均衡/插件探测、规则匹配以及 Passkey 注册/登录/挑战重放/Origin 校验/用户级联删除的单元测试；官方插件仓库包含各插件逻辑单测（含验证挑战插件规则模式）。涉及插件运行时、HTTP、探测或缓存的改动还应结合官方插件 ZIP 做端到端验证。

### 10.3 浏览器验证清单

涉及管理后台的改动至少验证：

1. 登录页使用 Element Plus 表单，中文文案生效，主题切换可用。
2. 登录后固定左侧栏、主内容标题和导航高亮正确。
3. 新增/编辑短链打开右侧抽屉，静态/插件目标、规则可增删改，保存后列表刷新。
4. 插件管理页安装/升级弹窗、配置 Drawer、密钥不回显、测试弹窗、启停确认和删除保护正常。
5. 插件管理页的 `list` 字段可增删/排序，嵌套密钥显示“已配置”，OpenList Explorer 可浏览目录、多选并追加为多目标。
6. 短链开关切换成功并持久化；可绑定域名并创建同名不同域名的短链。
7. 列表分页、空状态、操作列和 `el-dialog` 弹窗正常。
8. 操作审计显示操作用户，序号倒序，“查看详情”打开详情弹窗。
9. API Key 撤销后出现删除操作，未撤销时不能删除。
10. 缓存页区分短链缓存与插件解析缓存，清除缓存确认与反馈正常。
11. 插件菜单进入 iframe 页面，亮色/暗色切换时 iframe 同步变化且不重复页面主标题。
12. 亮色和暗色下页面背景、卡片、表格、表单、抽屉、图表、侧栏均有足够对比度。
13. 1200px 以下侧栏缩窄且主内容不被遮挡。
14. 登录页“使用 Passkey 登录”按钮在亮暗主题下排版正常，可通过虚拟认证器或真实设备完成 Passkey 登录。
15. “Passkey”页面列表、分页、空状态、添加 Passkey 弹窗和删除确认正常；删除后凭据不再可用。

### 10.4 测试数据

- 不要使用或修改开发者的真实 `data/shorturl.db` 做破坏性测试。
- 后端验证使用临时目录：

```bash
DATA_DIR=$(mktemp -d) go run ./cmd/server
```

- 插件端到端测试可使用本地假服务；不要把真实凭据、会话 Cookie、API Key 或签名下载地址写入测试快照、日志或提交。
- 测试完成后清理临时目录、临时插件运行进程和临时浏览器配置。

### 10.5 Docker、CI 与发布

- [`Dockerfile`](../Dockerfile) 使用多阶段构建：`geo-builder` 编译并运行 `cmd/geomerge`，按 SHA-256 校验并下载合并 GeoLite2-City（P3TERX `2026.12.16`）、GeoLite2-ASN（同版本）与 GeoCN（`v26.4.19` + `full.txt`），输出 `/out/geo/shorturl-geo.mmdb`；`web-builder` 启用 pnpm 10.34.10 并执行 `pnpm install --frozen-lockfile && pnpm run build`；`server-builder` 交叉编译 Go 服务；运行镜像基于 Alpine，以非 root 用户运行，内置 `/app/geo/shorturl-geo.mmdb`、`/app/web/dist` 与 `/app/data`。
- 运行时默认环境：`DATA_DIR=/app/data`、`GEOIP_DB=/app/geo/shorturl-geo.mmdb`、`LISTEN_ADDR=:8080`。镜像提供 `/health` 健康检查；持久化 SQLite、插件与密钥请挂载 `/app/data`。
- 合并数据只存在 Docker 镜像中，不提交 Git，也不打进 Release 压缩包。更新 GeoIP 数据时可在构建时覆盖 `GEOLITE_CITY_URL` / `GEOLITE_CITY_SHA256`、`GEOLITE_ASN_URL` / `GEOLITE_ASN_SHA256`、`GEOCN_URL` / `GEOCN_SHA256`、`GEOCN_DIVISIONS_URL` / `GEOCN_DIVISIONS_SHA256` 构建参数。
- [`.github/workflows/ci.yml`](../.github/workflows/ci.yml) 在推送 `main` 和 Pull Request 时运行：Go 格式检查、`go vet ./...`、`go test -race ./...`；前端 `pnpm install --frozen-lockfile`、`pnpm run lint`、`pnpm run build`；Docker 构建（单平台无推送）并启动容器验证 `/health`、`/admin/` 与 `ShortURL-GeoIP` 合并库加载日志。
- [`.github/workflows/release.yml`](../.github/workflows/release.yml) 由 `v*` tag 触发：为 `linux/amd64`、`linux/arm64`、`darwin/amd64`、`darwin/arm64` 生成 `shorturl_<version>_<os>_<arch>.tar.gz`，为 `windows/amd64`、`windows/arm64` 生成包含 `shorturl.exe` 的 `shorturl_<version>_windows_<arch>.zip`，统一写入 `checksums.txt` 并发布 GitHub Release；同时构建并推送多架构镜像到 `ghcr.io/<owner>/<repo>`，标签包含 `v<tag>`、`<version>`、`<major>.<minor>` 和 `latest`。当前发布版本为 `v0.0.2`。

## 11. 修改不同类型功能时的检查点

### 新增后端接口

1. 判断权限：公开、已登录、资源所有者、管理员；插件公开与管理 HTTP 路由必须分离。
2. 在 `internal/httpapi` 实现处理器并注册到 `Routes()`。
3. 校验输入并返回统一 JSON 错误。
4. 写操作记录审计。
5. 涉及短链时同步失效缓存、重置 balancer 状态并清理相关插件解析缓存。
6. 更新 API 文档与前端的 `web/src/api.ts` 类型。

### 新增短链规则或路由能力

1. 更新 `internal/model`、`internal/httpapi/targets.go` 或 `links.go`。
2. 同步 `LinkFormDialog.vue` / `RuleEditor.vue` 的可视化编辑与校验。
3. 兼容历史 `rules_json` / `targets_json` 数据。
4. 更新 README、规则示例与本文对应章节。
5. 为边界条件补充测试。

### 新增插件能力或扩展点

1. 明确 ABI、Manifest 字段、权限、资源限制和兼容策略。
2. 宿主能力只通过 `internal/plugin` 暴露；不要把 OpenList 或其他具体插件逻辑写进 HTTP 处理器。
3. 密钥字段必须加密保存、不可回显、不可进入日志/审计/访问记录；出站请求必须经过 SSRF 和域名白名单校验。
4. 配置与目标字段继续使用 Schema 驱动前端表单，禁止手写 JSON。
5. 插件变更必须清理运行时、解析缓存、balancer 状态并写入审计；插件页面能力需要同步 iframe 主题与菜单。
6. 同步更新 [插件生态说明](plugin-roadmap.md)、本文和 README。

### 新增管理页面

1. 在 `web/src/components` 创建页面组件。
2. 在 `web/src/router` 懒加载注册路由，并标注权限。
3. 在 `AdminLayout.vue` 的菜单和 `menuTitle` 增加入口（管理员页面放在 `isAdmin` 分支）。
4. 复用现有 `el-card`、`el-table`、`TablePagination`、`el-dialog`、`el-drawer` 模式。
5. 检查亮暗主题和中文 locale。
6. 更新本文页面列表。

### 修改视觉与交互

1. 先看 [项目规范](code-standards.md) 的 Element Plus 约束。
2. 不改变固定布局、标题位置、抽屉/弹窗类型和主题入口位置。
3. 优先复用 `--el-*` 变量和已建立的 `.page-container`、`.page-heading`、`.card-header` 等结构。
4. 在浏览器中实际打开亮色、暗色和对应交互后再提交。

## 12. 当前实现边界

- 单实例 SQLite，不是多节点共享数据库。
- 运行时设置以 SQLite `settings` 表为准；环境变量除 `SERVER_URL` 空值回退外仅作为首次初始化默认值，保存设置会重置全部探测健康状态。
- 缓存、轮询计数、插件运行时、插件实例变量和探测健康状态均为进程内状态，重启后丢失。
- 进程内缓存同时受 TTL 与 `cache_max_entries` 容量限制（0 表示不限），容量不足时先清理过期条目，再按 LRU 淘汰最久未使用条目。
- 访问记录支持关闭和按百分比采样；关闭后跳转仍正常执行。客户端 IP 来源可通过 `client_ip_source` 调整，可信代理头只应在可信反向代理之后启用。
- 插件解析失败目前不写负缓存，也没有实例级熔断或半开探测；`failover` 全部目标不健康时按设计回退到第一个目标，该目标解析失败仍返回 503。
- 规则的 `target_url` 覆盖仅支持静态 URL，暂不支持引用多目标中的某个插件目标 ID。
- 当前 ABI 支持 `target.resolve`、`rule.evaluate`、`page.render`、`request.guard`、`challenge.verify`、`resource.browse`、`http.handle`、`domain.registry`（以及所有插件可实现的 `test_connection`）；`link.validate`、`route.select`、`probe.check`、`access.observe` 等扩展点尚未实现。
- 当前 `kv.readwrite` 使用 Extism 运行时变量，不提供跨重启持久化 KV。
- 尚未实现插件签名校验、插件市场、自动更新、Go SDK、第三方插件开发者工具或 SQLite Outbox/Webhook。
- OpenList 插件当前不支持 `/@s` 分享路径、受保护路径密码或 `forward_client_ip`；不含人工 OTP 的交互式 2FA 流程。多域名短链的域名配置变更不会自动清理已存在短链；插件页面通过 iframe 渲染，跨域脚本依赖浏览器隔离与本机 HTML 白名单校验。
- 插件密钥加密主密钥暂不支持在线轮换；更换 `SHORTURL_SECRET_KEY` 或 `secret.key` 会使既有密文无法解密，需要重新录入密钥。
- 日志接口使用 `page` / `page_size` 服务端分页（`page_size` 最大 100），非常深的分页仍依赖 SQLite `OFFSET`，未提供游标分页；访问记录筛选中的 IP、省/直辖市、城市、区县、User-Agent、Referer，以及操作审计筛选中的资源 ID、IP 为包含匹配，不做全文索引。
- GeoIP 是可选的；没有 `.mmdb` 文件时，地域规则不会匹配，IP 归属接口返回 503。合并库中中国大陆 IP 由 GeoCN 覆盖，精度取决于 GeoCN 是否提供区县；非中国大陆 IP 来自 GeoLite2-City，通常到国家、省级和城市，不保证有区县；ASN 与网络组织来自 GeoLite2-ASN，运营商 `isp` 仅在 GeoCN 有值时返回。默认合并库只随 Docker 镜像发布，Release 二进制压缩包不包含 GeoIP 数据。
- 管理后台目前为简体中文界面，Element Plus 使用 `zhCn` locale。
- 主题偏好保存在浏览器本地，不随账号跨设备同步。
- Passkey 登录需要 HTTPS 或 `localhost`，不支持 IP 地址；账号仍需先以密码方式创建。Passkey 凭据 JSON 随 SQLite 数据库保存，未额外做字段级加密，数据库文件应按敏感数据保护。管理员不能查看或管理其他用户的 Passkey，只能通过删除用户级联清理。
