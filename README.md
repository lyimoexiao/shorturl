# ShortURL

ShortURL 是一个基于 Go 和 Vue 3 的短链管理系统，默认使用 SQLite 和进程内 TTL 缓存，并支持受控 WASM 插件作为动态跳转目标。

## 功能

- 支持随机短码和自定义短码
- 支持静态 URL、插件目标及两者混合的多目标分发
- 支持加权轮询负载均衡、可选的负载均衡存活探测和主备健康探测切换
- 支持配置探测正常状态码；插件目标探测会先解析直链再复用统一探测逻辑
- 支持按国家 GeoIP 选择目标地址
- 支持 UA 和 Referer 的 allow、deny 规则
- 支持多用户、管理员和成员角色
- 支持 Cookie 会话和 API Key 认证
- 支持查看已登录会话和强制注销
- 支持查看缓存命中状态并清除短链缓存、插件解析缓存和探测状态
- 支持进程内 TTL + LRU 缓存，可配置默认缓存 TTL、最大条目数和单链缓存 TTL
- 支持受控 WASM 插件安装、升级、配置、测试、启停、缓存清理和卸载
- 插件密码等项目使用 AES-256-GCM 加密保存，管理接口不回显密钥
- 首个官方插件 OpenList 支持将文件路径解析为下载直链
- 支持亮色 / 暗色主题切换并保存偏好
- 支持操作审计、访问记录和基础统计
- 支持访问记录按短码、状态码、IP、国家/地区、User-Agent、Referer 和时间范围组合筛选
- 支持操作审计按操作用户、动作、资源类型、资源 ID、IP 和时间范围组合筛选；两类日志筛选表单均可折叠
- 支持在“系统设置”中运行时配置短链、缓存、探测、访问日志、客户端 IP 来源（含自定义请求头）、会话、密码策略和日志保留时间
- 支持 MaxMind `.mmdb` 国家库

## 目录

```text
cmd/server              Go 服务入口
internal/balancer       多目标负载均衡和主备健康探测
internal/cache          进程内 TTL 缓存
internal/config         环境配置
internal/geo            GeoIP 查询
internal/httpapi        HTTP 路由和处理器
internal/model          GORM 数据模型
internal/plugin         插件 Manifest、包校验、密钥加密、宿主能力、WASM 运行时与生命周期
internal/store          SQLite、迁移和清理任务
web/src/components      Element Plus 页面组件
web/src/router          Vue Router 路由与权限守卫
web/src/stores          Pinia 状态层
docs                    面向 Agent 与开发者的架构规范
AGENTS.md               Coding Agent 开发入口
```

## 开发文档

- [AGENTS.md](AGENTS.md)：Agent 必读入口与工作流程
- [开发文档](docs/development.md)：架构、数据模型、运行流程与当前边界
- [项目规范](docs/code-standards.md)：Element Plus、界面交互、分包、Git 与验证规范
- [插件生态说明](docs/plugin-roadmap.md)：当前插件 ABI、宿主能力、OpenList 插件与后续路线

官方插件仓库：[lyimoexiao/shorturl-plugins](https://github.com/lyimoexiao/shorturl-plugins)，首个官方插件为 OpenList 动态下载直链插件（`official.openlist`）。

## 插件目标与 OpenList

插件运行在 Extism WASM 沙箱中，当前 ABI 为 `api_version = "1"`，同步目标解析导出 `target_resolve`，连接测试导出 `test_connection`。插件通过宿主提供的 `shorturl_http` 能力访问 Manifest 声明的受控域名，不直接获得数据库、文件系统、进程环境变量或浏览器 Cookie。

OpenList 插件由 `shorturl-plugins` 仓库构建：

```bash
git clone https://github.com/lyimoexiao/shorturl-plugins.git
cd shorturl-plugins/plugins/openlist
./scripts/package.sh
```

生成 `dist/official.openlist-<version>.zip` 后，在管理后台 `/admin/plugins` 上传安装，然后：

1. 在“插件管理”中配置 OpenList 地址、服务账号、密码、请求超时和解析缓存 TTL。
2. 若 OpenList 部署在本机或受信内网，显式开启“允许访问内网地址”；云元数据与 link-local 地址始终被拒绝。
3. 运行连接测试并启用插件；默认仅管理员可使用，可按插件开启“成员可用”。
4. 在短链右侧 Drawer 中将目标类型切换为“插件目标”，选择 `official.openlist` 并填写以 `/` 开头的文件路径。

访问短链时，ShortURL 先执行启停、过期、GeoIP、UA 和 Referer 规则，再解析插件目标，把 OpenList `data.raw_url` 经协议和主机校验后作为 302 跳转地址。访问记录只保存脱敏后的目标地址（query 值替换为 `***`），不记录 OpenList 密码、token 或签名原文；上游失败时访问者只收到通用 `503`。

插件密钥由宿主加密保存。主密钥优先读取 `SHORTURL_SECRET_KEY`（32 字节，支持十六进制或 Base64），未配置时首次启动在 `DATA_DIR/secret.key` 生成 32 字节随机密钥（文件权限 `0600`）。备份或迁移数据目录时需同时保留该密钥，否则已保存的插件密码无法解密。

## 开发运行

先安装前端依赖并启动 Vite。

```bash
cd web
npm install
npm run dev
```

另开终端启动 Go 服务。

```bash
go run ./cmd/server
```

管理后台通过 `http://localhost:5173/admin/` 访问。短链接口运行在 `http://localhost:8080`。

开发环境通过 Vite 代理访问时，`/api` 代理会把 Host 指向 `http://localhost:8080`，短链地址默认使用该地址。生产环境或反向代理环境下，未设置 `SERVER_URL` 时会根据当前请求的协议与 Host 生成，并识别 `X-Forwarded-Proto` 与 `X-Forwarded-Host`；如需固定公网域名，可显式配置 `SERVER_URL`。

运行时的“外部访问地址”在管理后台“系统设置”中配置后优先于环境变量；该设置为空时回退到 `SERVER_URL` 环境变量，仍为空时按当前请求推导。其余环境变量中的会话时长、日志保留天数等仅作为首次初始化的数据库默认值，之后以管理后台“系统设置”保存的值为准。

首次启动会创建管理员账户。默认用户名为 `admin`，默认密码由 `ADMIN_PASSWORD` 提供。生产环境应显式设置该变量。

## 生产构建

```bash
cd web
npm run lint
npm run build
cd ..
go run ./cmd/server
```

构建后的前端由 Go 服务从 `/admin/` 提供，短链地址使用 `/{code}`。插件包通过管理后台“插件管理”上传，存放于 `PLUGIN_DIR`。

## 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `LISTEN_ADDR` | `:8080` | Go 服务监听地址 |
| `DATA_DIR` | `./data` | SQLite、默认插件目录和自动密钥文件目录 |
| `SERVER_URL` | 空（按当前请求的协议与 Host 生成） | 生成短链时使用的外部地址回退值；管理后台“外部访问地址”为空时使用，仍为空则按当前请求的 Host 以及 `X-Forwarded-Proto` / `X-Forwarded-Host` 推导 |
| `ADMIN_USERNAME` | `admin` | 首次启动创建的管理员用户名 |
| `ADMIN_PASSWORD` | 内置初始值 | 首次启动创建的管理员密码 |
| `GEOIP_DB` | `DATA_DIR/GeoLite2-Country.mmdb` | MaxMind 国家数据库路径 |
| `PLUGIN_DIR` | `DATA_DIR/plugins` | 已安装插件包存放目录 |
| `SHORTURL_SECRET_KEY` | 空（使用 `DATA_DIR/secret.key`） | 插件密钥加密主密钥，32 字节十六进制或 Base64 |
| `SESSION_TTL_HOURS` | `24` | 首次初始化写入数据库的登录会话默认时长；之后由“系统设置”覆盖 |
| `ACCESS_RETENTION_DAYS` | `90` | 首次初始化写入数据库的访问记录默认保留天数；之后由“系统设置”覆盖 |
| `AUDIT_RETENTION_DAYS` | `365` | 首次初始化写入数据库的审计日志默认保留天数；之后由“系统设置”覆盖 |

主仓库 Go 模块基线为 Go 1.23。官方 OpenList 插件使用 Go 1.24 构建 WASM，以便使用 `//go:wasmexport` 导出 Extism 入口；构建插件需要 Go 1.24 或更高版本。

## 规则示例

短链的 `rules` 字段使用 JSON 数组。

```json
[
  {
    "type": "geo",
    "country_code": "US",
    "target_url": "https://us.example.com",
    "priority": 20
  },
  {
    "type": "ua",
    "mode": "deny",
    "pattern": "BadBot",
    "priority": 100
  },
  {
    "type": "ref",
    "mode": "allow",
    "pattern": "google.com",
    "priority": 10
  }
]
```

规则按 `priority` 从高到低处理。正则模式可以写成 `/pattern/`，普通模式按大小写不敏感的包含关系匹配。规则中的 `target_url` 覆盖值为静态 `http` / `https` 地址；规则拒绝判断先于插件目标解析执行。

## 多目标分发

短链支持 `routing_mode` 配置：

- `single`：单目标模式，使用 `targets` 中的第一个目标
- `round_robin`：按 `weight` 加权轮询多个目标；设置 `probe_enabled: true` 后开启存活探测，仅向健康目标分发，全部异常时回退到正常轮询
- `failover`：按目标顺序做 HTTP 健康探测，优先使用第一个可用目标；探测默认开启

静态目标与插件目标可以混合使用。负载均衡存活探测和主备探测均使用 `probe_interval_seconds` 控制探测间隔，使用 `probe_status_codes` 配置正常状态码（留空时回退到“系统设置”的默认正常状态码，默认 200-399）。探测插件目标时先通过解析缓存取得最终 URL，再复用 `HEAD` / 带 `Range` 的 `GET` 探测流程。正常状态码、探测间隔和探测超时的全局默认值可在“系统设置”中调整。

`targets` 示例：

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
    "url": "https://backup.example.com/downloads/demo.zip",
    "weight": 1
  }
]
```

未命中 GeoIP、UA 或 Referer 规则时使用多目标分发结果，命中带 `target_url` 的规则时以规则指定的目标为准。

## 系统设置

管理员可在 `/admin/settings` 中调整以下配置，保存后立即应用到运行时并记录操作审计：

- 基础与短链：`server_url`、`default_code_length`（4-16，默认 7）、`stats_top_links_limit`（5-50，默认 10）
- 缓存与清理：`cache_ttl_seconds`（30-86400，默认 300）、`cache_max_entries`（0-1000000，默认 10000，0 表示不限）、`cleanup_interval_hours`（1-168，默认 6）
- 健康探测：`default_probe_interval_seconds`（1-3600，默认 30）、`probe_timeout_ms`（500-10000，默认 2000）、`default_probe_status_codes`（留空默认 200-399）
- 访问、会话与安全：`access_log_enabled`、`access_log_sample_rate`（1-100，默认 100）、`client_ip_source`（`auto` / `remote` / `cf_connecting_ip` / `x_real_ip` / `x_forwarded_for` / `custom`）、`client_ip_header`（选择 `custom` 时必填的合法 HTTP 请求头名称，最长 64 字符）、`session_ttl_hours`（1-720，默认 24）、`session_sliding_ttl`、密码最小长度（8-64，默认 8）、`access_retention_days`（1-3650，默认 90）、`audit_retention_days`（1-3650，默认 365）

缓存容量不足时优先清理过期条目，再按 LRU 淘汰最久未使用的条目；缓存页显示当前上限与淘汰次数。每个短链可在新建/编辑 Drawer 中单独设置缓存 TTL（0 表示跟随全局默认，范围 0-86400 秒），在跳转时会覆盖全局默认 TTL。

## API

- `POST /api/auth/login`
- `POST /api/auth/logout`
- `GET /api/auth/me`
- `GET /api/links`
- `POST /api/links`
- `PUT /api/links/{id}`
- `DELETE /api/links/{id}`
- `GET /api/users`
- `POST /api/users`
- `PUT /api/users/{id}`
- `DELETE /api/users/{id}`
- `GET /api/sessions`
- `DELETE /api/sessions/{id}`
- `GET /api/api-keys`
- `POST /api/api-keys`
- `POST /api/api-keys/{id}/revoke`
- `DELETE /api/api-keys/{id}`
- `GET /api/access-logs`
- `GET /api/audit-logs`
- `GET /api/stats`
- `GET /api/settings`（管理员，返回全部运行时设置）
- `PUT /api/settings`（管理员，校验并保存设置，立即刷新运行时缓存、探测和清理任务）
- `GET /api/cache`
- `DELETE /api/cache`
- `GET /api/plugins/available`
- `GET /api/plugins`
- `POST /api/plugins/install`（`multipart/form-data`，字段名 `package`）
- `POST /api/plugins/{id}/upgrade`（`multipart/form-data`，字段名 `package`）
- `PUT /api/plugins/{id}/config`
- `POST /api/plugins/{id}/enable`
- `POST /api/plugins/{id}/disable`
- `POST /api/plugins/{id}/test`
- `POST /api/plugins/{id}/cache/clear`
- `DELETE /api/plugins/{id}`

API Key 可以通过 `X-API-Key` 或 `Authorization: Bearer <key>` 传递。
API Key 需先撤销再删除，未撤销的密钥调用删除接口会被拒绝。
插件管理接口（安装、升级、配置、启停、测试、清缓存、删除）仅管理员可用；`/api/plugins/available` 对已登录用户返回已启用且对其可用的插件目标 Schema。插件必须禁用且不再被短链引用后才能删除。

## 许可证

本项目采用 MIT 许可证，见 [LICENSE](LICENSE)。
