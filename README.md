# ShortURL

ShortURL 是一个基于 Go 和 Vue 3 的短链管理系统，默认使用 SQLite 和进程内 TTL 缓存，并支持受控 WASM 插件作为动态跳转目标。

## 功能

- 支持随机短码和自定义短码
- 支持静态 URL、插件目标及两者混合的多目标分发
- 支持加权轮询负载均衡、可选的负载均衡存活探测和主备健康探测切换
- 支持配置探测正常状态码；插件目标探测会先解析直链再复用统一探测逻辑
- 支持按国家/地区 GeoIP 选择目标地址，中国大陆优先使用 GeoCN，可精确到区县
- 支持点击访问记录、操作审计和会话列表中的 IP，弹窗查看国家地区、省市区县、ASN、运营商和网络组织
- 支持 UA 和 Referer 的 allow、deny 规则
- 支持多用户、管理员和成员角色
- 支持 Cookie 会话和 API Key 认证
- 支持查看已登录会话和强制注销
- 支持查看缓存命中状态并清除短链缓存、插件解析缓存和探测状态
- 支持进程内 TTL + LRU 缓存，可配置默认缓存 TTL、最大条目数和单链缓存 TTL
- 支持受控 WASM 插件安装、升级、配置、测试、启停、缓存清理和卸载
- 插件密码等项目使用 AES-256-GCM 加密保存，管理接口不回显密钥
- 支持基于插件的动态跳转目标，将上游解析结果作为跳转地址
- 支持插件提供的首页 `/`、403、404、503 页面，人机验证挑战，跳转中间页与公共短链创建
- 支持绑定域名的多域名短链：同一短码在不同域名下可指向不同目标，未命中时回退通用短链
- 支持插件注册后台管理页面，左侧动态菜单点击后在主内容区以 iframe 渲染并跟随亮暗主题
- 支持 `list` 配置字段、嵌套密钥与资源浏览 Explorer（浏览上游目录并选择单文件或多文件目标）
- 支持亮色 / 暗色主题切换并保存偏好
- 支持操作审计、访问记录和基础统计
- 支持访问记录按短码、状态码、IP、国家地区、省/直辖市、城市、区县、User-Agent、Referer 和时间范围组合筛选
- 支持操作审计按操作用户、动作、资源类型、资源 ID、IP 和时间范围组合筛选；两类日志筛选表单均可折叠
- 支持在“系统设置”中运行时配置短链、缓存、探测、访问日志、客户端 IP 来源（含自定义请求头）、会话、密码策略和日志保留时间
- 支持在“系统设置 → 缓存与清理”中手动清理全部访问记录或操作审计
- 支持 MaxMind `.mmdb` 数据，以及 GeoLite2-City、GeoCN 与 GeoLite2-ASN 合并后的单库查询
- 提供 GitHub Actions CI，并在 `v*` tag 发布时生成跨平台压缩包和推送 `ghcr.io` 多架构 Docker 镜像

## 目录

```text
cmd/server              Go 服务入口
cmd/geomerge            GeoLite2-City、GeoCN 与 GeoLite2-ASN 合并工具（构建期使用）
internal/balancer       多目标负载均衡和主备健康探测
internal/cache          进程内 TTL 缓存
internal/config         环境配置
internal/geo            合并库与 MaxMind GeoLite2 国家地区、ASN 和运营商查询
internal/httpapi        HTTP 路由和处理器
internal/linkutil       短码校验、域名/Host 规范化与缓存键
internal/model          GORM 数据模型
internal/plugin         插件 Manifest、包校验、密钥加密、页面/守卫/挑战/浏览/建链宿主能力、WASM 运行时与生命周期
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
- [插件生态说明](docs/plugin-roadmap.md)：当前插件 ABI、宿主能力与后续路线

## 插件目标

插件运行在 Extism WASM 沙箱中，当前 ABI 为 `api_version = "1"`，按 Manifest 声明导出 `target_resolve`、`page_render`、`request_guard`、`challenge_verify`、`browse_list`、`http_handle` 与 `test_connection`。插件通过宿主提供的 `shorturl_http` 能力访问 Manifest 声明的受控域名，通过 `shorturl_create_link` 在获得 `links.write` 权限后创建短链，不直接获得数据库、文件系统、进程环境变量或浏览器 Cookie。

在管理后台 `/admin/plugins` 上传兼容 ABI 的插件 ZIP 后：

1. 在“插件管理”中按插件 Manifest 配置连接参数、密钥、请求超时和解析缓存 TTL。
2. 如果上游服务部署在本机或受信内网，仅对明确受信的插件开启“允许访问内网地址”；云元数据与 link-local 地址始终被拒绝。
3. 运行连接测试并启用插件；默认仅管理员可使用，可按插件开启“成员可用”。
4. 在短链右侧 Drawer 中将目标类型切换为“插件目标”，选择插件并填写插件声明的目标字段；支持资源浏览的插件可通过 Explorer 选择文件并追加多个目标。
5. 插件声明 `admin_pages` 时会自动出现在管理员侧栏，点击后在主内容区 iframe 中打开插件的管理页面。

访问短链时，ShortURL 先按当前域名查找短链（未命中回退通用短链），执行启停、过期、GeoIP、UA 和 Referer 规则，再解析插件目标，并通过 `request.guard` 插件链（验证挑战、中间页等）后返回最终地址。访问记录只保存脱敏后的目标地址（query 值替换为 `***`），不记录插件密码、token 或签名原文；上游失败时访问者只收到通用 `503` 或插件配置的错误页面。

插件密钥由宿主加密保存。主密钥优先读取 `SHORTURL_SECRET_KEY`（32 字节，支持十六进制或 Base64），未配置时首次启动在 `DATA_DIR/secret.key` 生成 32 字节随机密钥（文件权限 `0600`）。备份或迁移数据目录时需同时保留该密钥，否则已保存的插件密码无法解密。

## 开发运行

前端使用 pnpm 10.34.10（版本由 `web/package.json` 的 `packageManager` 声明，可通过 `corepack enable` 自动启用）。先安装前端依赖并启动 Vite。

```bash
cd web
pnpm install
pnpm run dev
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
pnpm install --frozen-lockfile
pnpm run lint
pnpm run build
cd ..
go run ./cmd/server
```

构建后的前端由 Go 服务从 `/admin/` 提供，短链地址使用 `/{code}`；根路径 `/` 可由 `page.render` 插件的 `home` 页面接管，未配置时返回 404，不会跳转后台。插件包通过管理后台“插件管理”上传，存放于 `PLUGIN_DIR`。

## Docker 与 GeoIP 数据

Docker 镜像采用多阶段构建，构建阶段会自动下载、校验并合并以下数据：

- [P3TERX/GeoLite.mmdb `2026.12.16`](https://github.com/P3TERX/GeoLite.mmdb/releases/tag/2026.12.16) 的 `GeoLite2-City.mmdb`，提供全球国家、省级和城市数据。
- [P3TERX/GeoLite.mmdb `2026.12.16`](https://github.com/P3TERX/GeoLite.mmdb/releases/tag/2026.12.16) 的 `GeoLite2-ASN.mmdb`，提供全球 ASN 编号与自治系统组织名称。
- [ljxi/GeoCN](https://github.com/ljxi/GeoCN/releases)（默认 `v26.4.19`）的 `GeoCN.mmdb` 与行政区划名称 `full.txt`，中国大陆优先使用 GeoCN，能解析到区县时写入区县信息。

合并工具位于 `cmd/geomerge`，会生成一个精简的 `ShortURL-GeoIP` MMDB，并在 Docker 镜像中固定为 `/app/geo/shorturl-geo.mmdb`（`GEOIP_DB=/app/geo/shorturl-geo.mmdb`）。合并流程先写入 GeoLite2-City 地域，再用 GeoCN 覆盖中国大陆的行政区划和运营商 `isp`，最后按网络范围把 GeoLite2-ASN 的 ASN 编号与网络组织合并到记录中。合并后的数据库只打包进 Docker 镜像，不提交到 Git，也不包含在 GitHub Release 压缩包中。

```bash
docker build -t shorturl:local .
docker run -d --name shorturl -p 8080:8080 -v shorturl-data:/app/data shorturl:local
```

本地开发如需区县精度，可运行合并工具并把数据库放入数据目录，或通过 `GEOIP_DB` 指定路径：

```bash
go run ./cmd/geomerge -out data/shorturl-geo.mmdb
```

`GEOIP_DB` 未设置时按 `shorturl-geo.mmdb`、`GeoLite2-City.mmdb`、`GeoLite2-Country.mmdb` 顺序自动发现 `DATA_DIR` 下的文件。未加载数据库时服务仍可正常运行，GeoIP 规则不会命中。

地域精度说明：

- 中国大陆：优先采用 GeoCN 行政区划编码，覆盖到区县时保存并支持按区县查询；部分 IP 仅能定位到地市，此时区县为空。
- 非中国大陆：来自 GeoLite2-City，通常包含国家、省级和城市；GeoIP 数据的二级行政区（如 `subdivisions[1]`）会作为区县兜底。
- ASN、网络组织来自 GeoLite2-ASN；GeoCN 提供运营商时还会返回 `isp`（如“电信”“联通”）。私有、保留或数据库未覆盖的地址可能只返回 IP，不返回归属信息。
- 访问记录同时保存 `country_code`、`country_name`、`province`、`city`、`county`；界面“国家地区”列合并展示国家与省/市/区县。
- 管理后台访问记录、操作审计和登录会话表格中的 IP 可直接点击，通过 `GET /api/geo/lookup?ip=...` 在 `el-dialog` 中查看完整归属信息；该查询以当前加载的 GeoIP 合并库为准，不修改访问记录。

GeoCN 的行政区划名称数据来自 [xiangyuecn/AreaCity-JsSpider-StatsGov](https://github.com/xiangyuecn/AreaCity-JsSpider-StatsGov)（MIT）；GeoLite2 数据的使用需遵守 MaxMind GeoLite 条款与署名要求。生产环境如对外提供地理统计服务，请自行确认数据许可适用范围。

发布流程：`.github/workflows/ci.yml` 在推送到 `main` 与 Pull Request 时执行 Go 格式检查、`go vet`、`go test -race`、前端 lint/build，并构建和无推送验证 Docker 镜像；推送 `v*` tag 会触发 `.github/workflows/release.yml`，发布 GitHub Release 压缩包、校验和，并推送多架构镜像到 `ghcr.io/lyimoexiao/shorturl`（如 `v0.0.1`、`0.0.1`、`0.0`、`latest`）。

## 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `LISTEN_ADDR` | `:8080` | Go 服务监听地址 |
| `DATA_DIR` | `./data` | SQLite、默认插件目录和自动密钥文件目录 |
| `SERVER_URL` | 空（按当前请求的协议与 Host 生成） | 生成短链时使用的外部地址回退值；管理后台“外部访问地址”为空时使用，仍为空则按当前请求的 Host 以及 `X-Forwarded-Proto` / `X-Forwarded-Host` 推导 |
| `ADMIN_USERNAME` | `admin` | 首次启动创建的管理员用户名 |
| `ADMIN_PASSWORD` | 内置初始值 | 首次启动创建的管理员密码 |
| `GEOIP_DB` | 自动发现 `DATA_DIR/shorturl-geo.mmdb`、`DATA_DIR/GeoLite2-City.mmdb`、`DATA_DIR/GeoLite2-Country.mmdb` | 合并库或 MaxMind `.mmdb` 数据库路径；Docker 镜像固定使用内置合并库 |
| `PLUGIN_DIR` | `DATA_DIR/plugins` | 已安装插件包存放目录 |
| `SHORTURL_SECRET_KEY` | 空（使用 `DATA_DIR/secret.key`） | 插件密钥加密主密钥，32 字节十六进制或 Base64 |
| `SESSION_TTL_HOURS` | `24` | 首次初始化写入数据库的登录会话默认时长；之后由“系统设置”覆盖 |
| `ACCESS_RETENTION_DAYS` | `90` | 首次初始化写入数据库的访问记录默认保留天数；之后由“系统设置”覆盖 |
| `AUDIT_RETENTION_DAYS` | `365` | 首次初始化写入数据库的审计日志默认保留天数；之后由“系统设置”覆盖 |

主仓库 Go 模块基线为 Go 1.23。兼容插件可使用 Go 1.24 的 `//go:wasmexport` 构建 WASM；具体插件源码不放在主仓库中，构建插件需要 Go 1.24 或更高版本。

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
    "plugin_id": "example.download",
    "config": { "path": "/files/demo.zip" },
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

“缓存与清理”区域提供“清理访问记录”和“清理操作审计”按钮，确认后永久删除对应全部数据；清理操作本身会写入操作审计，清理操作审计后保留本次清理记录。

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
- `GET /api/access-logs`（支持 `province`、`city`、`county` 等地域组合筛选）
- `DELETE /api/access-logs`（管理员，清理全部访问记录并写入审计）
- `GET /api/audit-logs`
- `DELETE /api/audit-logs`（管理员，清理全部操作审计并保留本次清理记录）
- `GET /api/geo/lookup?ip=...`（已登录，查询单个 IPv4/IPv6 的归属、ASN、运营商与网络组织；未加载 GeoIP 时返回 503）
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
