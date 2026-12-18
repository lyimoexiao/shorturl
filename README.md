# ShortURL

ShortURL 是一个基于 Go 和 Vue 3 的短链管理系统，默认使用 SQLite 和进程内 TTL 缓存。

## 功能

- 支持随机短码和自定义短码
- 支持多目标加权轮询负载均衡和主备健康探测切换
- 支持按国家 GeoIP 选择目标地址
- 支持 UA 和 Referer 的 allow、deny 规则
- 支持多用户、管理员和成员角色
- 支持 Cookie 会话和 API Key 认证
- 支持查看已登录会话和强制注销
- 支持查看内存缓存命中状态并手动清除缓存
- 支持亮色 / 暗色主题切换并保存偏好
- 支持操作审计、访问记录和基础统计
- 支持访问记录、审计日志和登录会话的保留时间配置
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
internal/store           SQLite、迁移和清理任务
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
- [插件生态规划](docs/plugin-roadmap.md)：动态插件目标、插件宿主与 OpenList 首个官方插件规划（尚未实现）

插件生态仍在规划中，规划覆盖动态跳转目标、版本化插件契约、权限与密钥隔离，以及基于 OpenList HTTP API 解析下载直链的首个官方插件。官方插件仓库已创建：[lyimoexiao/shorturl-plugins](https://github.com/lyimoexiao/shorturl-plugins)。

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

首次启动会创建管理员账户。默认用户名为 `admin`，默认密码由 `ADMIN_PASSWORD` 提供。生产环境应显式设置该变量。

## 生产构建

```bash
cd web
npm run lint
npm run build
cd ..
go run ./cmd/server
```

构建后的前端由 Go 服务从 `/admin/` 提供，短链地址使用 `/{code}`。

## 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `LISTEN_ADDR` | `:8080` | Go 服务监听地址 |
| `DATA_DIR` | `./data` | SQLite 和 GeoIP 文件目录 |
| `SERVER_URL` | `http://localhost:8080` | 生成短链时使用的外部地址 |
| `ADMIN_USERNAME` | `admin` | 首次启动创建的管理员用户名 |
| `ADMIN_PASSWORD` | 内置初始值 | 首次启动创建的管理员密码 |
| `GEOIP_DB` | `DATA_DIR/GeoLite2-Country.mmdb` | MaxMind 国家数据库路径 |
| `SESSION_TTL_HOURS` | `24` | 登录会话默认时长 |
| `ACCESS_RETENTION_DAYS` | `90` | 访问记录默认保留天数 |
| `AUDIT_RETENTION_DAYS` | `365` | 审计日志默认保留天数 |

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

规则按 `priority` 从高到低处理。正则模式可以写成 `/pattern/`，普通模式按大小写不敏感的包含关系匹配。

## 多目标分发

短链支持 `routing_mode` 配置：

- `single`：单目标模式，使用 `targets` 中的第一个目标
- `round_robin`：按 `weight` 加权轮询多个目标；设置 `probe_enabled: true` 后开启存活探测，仅向健康目标分发，全部异常时回退到正常轮询
- `failover`：按目标顺序做 HTTP 健康探测，优先使用第一个可用目标；探测默认开启

负载均衡存活探测和主备探测均使用 `probe_interval_seconds` 控制探测间隔，使用 `probe_status_codes` 配置正常状态码（留空默认 200-399）。

`targets` 示例：

```json
[
  { "url": "https://primary.example.com", "weight": 2 },
  { "url": "https://backup.example.com", "weight": 1 }
]
```

未命中 GeoIP、UA 或 Referer 规则时使用多目标分发结果，命中带 `target_url` 的规则时以规则指定的目标为准。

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
- `GET /api/settings`
- `PUT /api/settings`
- `GET /api/cache`
- `DELETE /api/cache`

API Key 可以通过 `X-API-Key` 或 `Authorization: Bearer <key>` 传递。
API Key 需先撤销再删除，未撤销的密钥调用删除接口会被拒绝。
