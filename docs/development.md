# ShortURL 开发文档

本文描述 ShortURL 当前的架构、数据模型、运行路径和实现边界。规范与界面约束见 [项目规范](code-standards.md)，Agent 入口见 [AGENTS.md](../AGENTS.md)。

文档中的“当前行为”应当与源码保持一致。未实现的构想写在 issue 或任务说明中，不要写成现有能力。

插件生态、动态插件目标和 OpenList 官方插件目前属于规划能力，见 [插件生态规划](plugin-roadmap.md)；当前实现仍仅支持静态 `http` / `https` 跳转目标。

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
                              ├── geo（MaxMind GeoIP）
                              └── balancer（目标选择与健康探测）
```

- 后端为单进程 Go 服务，默认监听 `:8080`。
- 数据库默认为 SQLite，路径 `data/shorturl.db`，启用 WAL。
- 链接解析缓存和探测健康状态都在进程内，重启后清空。
- 开发时 Vite 运行在 `5173`，将 `/api`、`/health`、`/admin` 代理到 `8080`。
- 生产构建后，Go 服务从 `web/dist` 提供 `/admin/` 静态资源，并回退到 SPA 的 `index.html`。
- 管理后台通过 `http://localhost:5173/admin/`（开发）或 `http://localhost:8080/admin/`（构建后）访问。

## 2. 技术栈

| 区域 | 选型 | 说明 |
| --- | --- | --- |
| 后端语言 | Go 1.23 | `go.mod` |
| HTTP 路由 | `github.com/go-chi/chi/v5` | 路由、中间件 |
| ORM / 数据库 | GORM + `glebarez/sqlite` | 模型迁移与 SQLite |
| 密码与令牌 | `golang.org/x/crypto/bcrypt`、SHA-256 | 密码与 token 摘要 |
| GeoIP | `oschwald/maxminddb-golang` | `.mmdb` 国家查询 |
| 前端框架 | Vue 3 + TypeScript | Composition API + `<script setup lang="ts">` |
| UI | Element Plus + `@element-plus/icons-vue` | 中文 locale、亮暗主题 |
| 状态与路由 | Pinia + Vue Router 4 | 懒加载路由与守卫 |
| 图表 | ECharts | 总览热门短链柱状图 |
| HTTP 客户端 | Axios | `web/src/api.ts` |
| 构建 | Vite | 手动 vendor 分包 |
| Lint | `@antfu/eslint-config` | `web/eslint.config.mjs` |

## 3. 目录职责

```text
cmd/server/                 Go 入口，装配配置、数据库、GeoIP、缓存和 HTTP 服务
internal/balancer/          加权轮询、主备选择、HEAD/GET 健康探测及探测缓存
internal/cache/             进程内 TTL 缓存、命中统计、清空
internal/config/            环境变量与默认值
internal/geo/               MaxMind 国家库读取
internal/httpapi/           Routes、认证、用户、短链、会话、缓存、日志、统计
internal/model/             User、Session、Link、APIKey、AuditLog、AccessLog、Setting
internal/store/             打开 SQLite、AutoMigrate、EnsureAdmin、Cleanup
web/src/components/         页面组件与功能组件
web/src/router/             /admin/ history 路由和登录/管理员守卫
web/src/stores/             session、admin、theme 三个 Pinia store
web/src/api.ts              Axios 实例与接口响应类型
web/src/style.css           全局布局、侧栏主题变量、响应式规则
docs/                       开发文档和项目规范
```

目录边界：

- `cmd/server` 只做装配，不写业务逻辑。
- `internal/httpapi` 可以依赖 model/store/cache/geo/balancer，不反向依赖。
- `internal/store` 不处理 HTTP；模型相关持久化、迁移和清理任务在此完成。
- `internal/balancer` 与 `internal/cache` 不依赖 HTTP 层。
- 前端页面和功能组件集中在 `web/src/components`；跨页面共享状态放 `web/src/stores`；路由只在 `web/src/router` 注册。

## 4. 启动与装配

### 4.1 后端启动顺序

[`cmd/server/main.go`](../cmd/server/main.go) 依次执行：

1. `config.Load()` 读取环境变量。
2. 创建 `DATA_DIR`，通过 `store.Open` 打开 `shorturl.db` 并开启 WAL。
3. `Migrate` 自动迁移 GORM 模型，并写入默认设置。
4. `EnsureAdmin` 在用户表为空时创建初始管理员。
5. `geo.Open` 加载 GeoIP 数据库；文件不存在时只记录日志并禁用 GeoIP 查询。
6. 启动时执行一次 `Cleanup`，并启动每 6 小时运行一次的清理任务。
7. 创建 `cache.New(5 * time.Minute)`，构造 `httpapi.Server` 和 `balancer.Resolver`。
8. 监听 `LISTEN_ADDR` 并挂载 `Routes()`。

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
| `Link` | `code` 唯一、`destination_url`、`routing_mode`、`targets_json`、`probe_*`、`owner_id`、`rules_json` | 多目标、探测配置、规则以 JSON 文本保存，API 输出时解析为结构化字段 |
| `APIKey` | `name`、`key_hash`、`prefix`、`last_used_at`、`revoked_at` | 原始密钥只在创建响应中返回一次 |
| `AuditLog` | `user_id`、`action`、`resource_type`、`resource_id`、`detail_json`、`ip` | 记录管理操作；读取时补充当前用户名 |
| `AccessLog` | `link_id`、`code`、`status`、`target_url`、`ip`、`country_code`、`user_agent`、`referer`、`user_id` | 短链存在时的跳转结果（含 403）都会记录；无效短码 404 不记录 |
| `Setting` | `key` 主键、`value` | 当前保存保留天数与会话时长 |

默认设置：

- `access_retention_days = 90`
- `audit_retention_days = 365`
- `session_ttl_hours = 24`

清理逻辑：

- 启动时和每 6 小时执行一次。
- 访问记录早于 `access_retention_days` 会被删除。
- 审计日志早于 `audit_retention_days` 会被删除。
- 已过期的会话会被删除。

## 6. 后端关键流程

### 6.1 认证、会话与权限

[`internal/httpapi/auth.go`](../internal/httpapi/auth.go) 支持：

- 登录：校验 bcrypt 密码，创建随机会话 token，数据库保存 SHA-256 摘要，通过 `shorturl_session` Cookie 返回。
- Cookie 属性：`HttpOnly`、`SameSite=Lax`，TLS 请求启用 `Secure`。
- API 访问：支持 `X-API-Key` 与 `Authorization: Bearer <key>`；API Key 校验哈希且必须未撤销。
- `requireAuth` 保护 `/api` 下除登录外的所有路由。
- `/api/auth/me` 返回当前用户，`/api/auth/logout` 删除当前会话。

权限规则：

- 管理员：可查看和管理全部短链、API Key、会话、访问记录和统计；可访问用户、操作审计、缓存、系统设置。
- 成员：仅能访问自己的短链、API Key、访问记录、统计和会话。
- 管理员身份校验由 `isAdmin` 和处理器内的 403 检查完成。
- 不能删除当前登录用户；不能删除或停用最后一个有效管理员。

### 6.2 短链解析与跳转

[`internal/httpapi/links.go`](../internal/httpapi/links.go) 的 `redirect` 流程：

1. 先读取 `cache.Get("link:" + code)`；未命中时查询数据库并写回 5 分钟缓存。
2. 短码不存在返回 404，不写访问记录。
3. 短链停用或已过期返回 403，并记录访问。
4. 通过 GeoIP、UA/Referer 规则和路由模式解析目标地址。
5. 目标被规则拒绝时返回 403；否则使用 302 跳转。
6. 无论成功还是规则拒绝，`recordAccess` 都记录状态、目标、IP、国家、UA、Referer 和时间。

短码规则：

- 留空时自动生成 7 位随机短码。
- 自定义短码仅允许 `[A-Za-z0-9_-]`，长度 2–64。
- 目标地址仅允许 `http` 或 `https`，且必须有 Host。

### 6.3 GeoIP、UA 与 Referer 规则

规则结构见 `model.Rule`，接口与前端编辑器字段一致：

- `type`: `geo`、`ua`、`ref`
- `mode`: `allow` 或 `deny`（非 geo 规则）
- `pattern`: UA/Referer 匹配内容；`/regex/` 形式按正则匹配，否则按大小写不敏感的包含匹配
- `country_code`: ISO 国家代码（geo 规则）
- `target_url`: 命中后可选覆盖目标地址
- `priority`: 数字越大优先级越高，使用稳定降序排序

匹配语义：

- `deny` 规则命中立即返回 403。
- 某一类型（UA 或 Referer）存在 `allow` 规则时，只有命中至少一条同类型 allow 规则的请求才允许继续；否则在遍历结束后返回 403。
- 命中的规则若配置了合法的 `target_url`，会覆盖基础路由选择结果。
- GeoIP 使用 `CF-Connecting-IP`、`X-Real-IP`、`X-Forwarded-For` 优先于 `RemoteAddr` 获取客户端 IP。
- 未加载 GeoIP 数据库时，geo 规则不会命中，但服务仍可正常运行。

### 6.4 多目标分发与健康探测

入口见 [`internal/httpapi/targets.go`](../internal/httpapi/targets.go) 与 [`internal/balancer/balancer.go`](../internal/balancer/balancer.go)。

常量与校验：

- 最多 20 个目标，权重 1–1000，目标 URL 不可重复。
- 探测间隔 1–3600 秒，默认 30 秒。
- 最多配置 30 个正常状态码，范围 100–599；留空时默认 `200–399`。
- `single`：恰好 1 个目标，不探测。
- `round_robin`：至少 2 个目标，可选开启 `probe_enabled`。
- `failover`：至少 2 个目标，始终启用探测，权重视为 1。

探测行为：

- 先发 `HEAD`；网络错误或状态为 403/405/501 时，再发带 `Range: bytes=0-0` 的 `GET`。
- 超时 2 秒，不跟随重定向。
- 健康结果按“目标 URL + 排序后的状态码列表”缓存 `probe_interval_seconds`。
- 轮询时并发探测所有目标；只从健康目标中按权重选择，全部不健康时回退到原始加权轮询。
- 主备模式选择第一个健康目标；全部不健康时回退到第一个目标。

### 6.5 缓存

[`internal/cache/cache.go`](../internal/cache/cache.go) 提供：

- `Get` / `Set` / `Delete` / `Clear` / `Status`
- 过期条目自动清理并计入统计
- `Status` 返回 TTL、条目数、命中、未命中、写入、删除、过期、命中率及剩余时间列表
- `Clear` 清空所有条目并重置统计

应用侧：

- 主程序创建 5 分钟 TTL 缓存。
- 短链创建、更新、删除、用户删除时，对应 `link:<code>` 缓存必须失效。
- 短链更新/删除同时重置 `balancer.Resolver` 中对应短码的计数与健康状态。

### 6.6 操作审计、访问记录与统计

- 写操作通过 `Server.audit` 记录 `user_id`、`action`、`resource_type`、`resource_id`、`ip`、`detail_json`。
- 审计列表按 `id DESC` 返回最近 500 条，并在响应中补充当前用户名。
- 前端显示规则：
  - 用户仍存在：显示用户名。
  - 用户已删除：显示 `已删除用户 #<id>`。
  - 无用户信息：显示“系统”。
- 访问记录按 `id DESC` 返回最近 500 条。
- 统计接口返回总访问量、按 IP 去重访客数、访问量最高的前 10 个短码。
- 分页目前由前端完成；后端接口未实现 `page/page_size` 参数。

### 6.7 用户删除的级联规则

删除用户时在一个 GORM 事务中：

1. 查询该用户的短链。
2. 删除这些短链关联的访问记录。
3. 删除短链。
4. 删除该用户的 API Key。
5. 删除该用户的会话。
6. 删除用户本身。

事务成功后清理对应短链缓存和负载均衡状态。审计日志保留，用于追溯历史操作。

## 7. HTTP 接口清单

所有 `/api` 接口（除登录外）都需要有效会话、API Key 或 Bearer key。错误响应格式为 `{"error":"..."}`。

| 方法与路径 | 权限 | 说明 |
| --- | --- | --- |
| `GET /health` | 公开 | 健康检查 |
| `POST /api/auth/login` | 公开 | 登录并写 Cookie |
| `POST /api/auth/logout` | 已登录 | 注销当前会话 |
| `GET /api/auth/me` | 已登录 | 当前用户 |
| `GET /api/links` | 已登录 | 管理员全部，成员仅自己 |
| `POST /api/links` | 已登录 | 新建短链 |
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
| `GET /api/access-logs` | 已登录 | 管理员全部，成员仅自己的短链 |
| `GET /api/audit-logs` | 管理员 | 最近 500 条操作审计 |
| `GET /api/stats` | 已登录 | 管理员全部，成员仅自己短链 |
| `GET /api/settings` | 管理员 | 保留策略和会话时长 |
| `PUT /api/settings` | 管理员 | 更新保留策略和会话时长 |
| `GET /api/cache` | 管理员 | 缓存状态和明细 |
| `DELETE /api/cache` | 管理员 | 清除全部缓存 |
| `GET /admin/*` | 公开静态资源 | 管理后台 SPA |
| `GET /{code}` | 公开 | 短链跳转 |

## 8. 前端架构

### 8.1 路由

路由定义见 [`web/src/router/index.ts`](../web/src/router/index.ts)，history base 为 `/admin/`。

| 路径 | 路由名 | 组件 | 权限 |
| --- | --- | --- | --- |
| `/login` | `login` | `LoginView` | 公开；已登录会跳转总览 |
| `/` | `overview` | `DashboardView` | 需登录 |
| `/links` | `links` | `LinksView` | 需登录 |
| `/keys` | `keys` | `ApiKeysView` | 需登录 |
| `/access` | `access` | `LogsView` (`kind=access`) | 需登录 |
| `/sessions` | `sessions` | `SessionsView` | 需登录 |
| `/users` | `users` | `UsersView` | 管理员 |
| `/audit` | `audit` | `LogsView` (`kind=audit`) | 管理员 |
| `/cache` | `cache` | `CacheView` | 管理员 |
| `/settings` | `settings` | `SettingsView` | 管理员 |

所有页面组件使用动态 `import()` 懒加载。守卫会先恢复会话，再根据 `requiresAuth`、`admin` 和当前用户角色重定向。

### 8.2 布局与导航

[`web/src/components/AdminLayout.vue`](../web/src/components/AdminLayout.vue) 负责：

- 固定左侧 Sider，宽度 232px（1200px 以下为 200px）。
- 品牌区、`el-menu` 导航、底部用户区。
- 底部用户下拉提供退出登录；右侧放主题切换圆形 `el-button`，带 Tooltip 和 `aria-label`。
- 主内容区 `.admin-main` 内先渲染 `.page-heading` 标题，再渲染 `RouterView`。

没有顶部 Header。页面标题由 `menuTitle` 映射到当前路由。

### 8.3 Pinia stores

| Store | 文件 | 职责 |
| --- | --- | --- |
| `session` | `web/src/stores/session.ts` | 恢复、登录、退出、当前用户与加载状态 |
| `admin` | `web/src/stores/admin.ts` | 短链、用户、API Key、访问日志、审计日志、统计、设置 |
| `theme` | `web/src/stores/theme.ts` | 亮暗主题、系统偏好、`localStorage` 持久化、`html.dark` 切换 |

主题细节：

- 存储键：`shorturl-theme`，值为 `light` 或 `dark`。
- 首次无存储值时根据 `prefers-color-scheme: dark` 初始化。
- `main.ts` 在挂载前调用 `applyThemeMode(resolveThemeMode())`。
- 切换时更新根节点 `dark` class 和 `color-scheme`。
- [`DashboardView.vue`](../web/src/components/DashboardView.vue) 从 `--el-*` CSS 变量读取图表颜色，主题切换后重绘 ECharts。

### 8.4 主要页面组件

| 组件 | 职责 |
| --- | --- |
| `LoginView.vue` | Element Plus 登录卡片、表单校验、右上角主题切换 |
| `DashboardView.vue` | 统计卡片、热门短链 ECharts、最近短链表格 |
| `LinksView.vue` | 短链列表、开关启停、分页、打开新建/编辑抽屉 |
| `LinkFormDialog.vue` | 右侧 `el-drawer`，编辑路由模式、目标、探测、规则、过期时间 |
| `RuleEditor.vue` | GeoIP / UA / Referer 可视化规则编辑器 |
| `ApiKeysView.vue` | API Key 列表、创建弹窗、一次性展示、撤销与删除 |
| `LogsView.vue` | 访问记录与操作审计共用视图；序号、分页、审计详情弹窗 |
| `SessionsView.vue` | 查看有效会话和强制注销 |
| `UsersView.vue` | 用户列表、新增/编辑弹窗、修改密码、删除 |
| `CacheView.vue` | 缓存指标、条目表、刷新与清除 |
| `SettingsView.vue` | 保留策略和会话时长配置 |
| `TablePagination.vue` | 统一 `el-pagination` 封装 |

### 8.5 短链表单与规则编辑

[`LinkFormDialog.vue`](../web/src/components/LinkFormDialog.vue) 使用 `el-drawer`：

- `direction="rtl"`、宽度 `760px`、关闭前不点击遮罩关闭。
- `el-form` + `:rules` 校验路由模式、探测间隔、目标 URL。
- 单目标 / 负载均衡 / 主备探测使用 `el-radio-group` + `el-radio-button`。
- 多目标通过 `el-row` / `el-col` 可视化编辑 URL 与权重，支持上移、下移、添加和删除。
- 负载均衡模式显示“存活探测” `el-switch`；主备模式总是显示探测参数。
- 正常状态码使用 `el-select` 多选、`filterable`、`allow-create`，最终转为去重排序整数。

[`RuleEditor.vue`](../web/src/components/RuleEditor.vue) 不使用 JSON 文本域：

- 每条规则是独立 `el-card`。
- 可用 `el-dropdown` 添加 GeoIP、UA、Referer 规则。
- 规则类型、匹配动作、优先级、国家、匹配内容全部使用 Element Plus 表单控件。
- 支持调整顺序和删除，请求时再序列化为 `rules`。

### 8.6 构建与分包

[`web/vite.config.ts`](../web/vite.config.ts)：

- 路由组件全部懒加载。
- `manualChunks` 将依赖拆成 `vendor-vue`、`vendor-element-plus`、`vendor-echarts`、`vendor-axios` 和其他 `vendor`。
- 不要把 Element Plus、ECharts、Vue 家族重新合并进单个巨大 chunk。
- 不要提交 `web/dist`。

## 9. 本地开发与验证

### 9.1 运行

```bash
cd web
npm install
npm run dev
```

另开终端：

```bash
go run ./cmd/server
```

注意：当前 `vite.config.ts` 同时把 `/admin` 代理到了 `8080`。在已经存在 `web/dist` 时，访问 `http://localhost:5173/admin/` 会返回 Go 提供的构建产物，而不是 Vite 的实时源码页面。验证前端改动时请先重新执行 `npm run build`，不要误以为 HMR 已更新页面；如果要调试 Vite 源码页面，应先确认请求实际命中哪一侧。

### 9.2 静态检查与构建

```bash
cd web
npm run lint
npm run build
```

`npm run build` 会先执行 `vue-tsc --noEmit`，再执行 Vite 构建。

```bash
gofmt -w cmd/server internal
go vet ./...
go test ./...
```

### 9.3 浏览器验证清单

涉及管理后台的改动至少验证：

1. 登录页使用 Element Plus 表单，中文文案生效，主题切换可用。
2. 登录后固定左侧栏、主内容标题和导航高亮正确。
3. 新增/编辑短链打开右侧抽屉，规则和目标可增删改，保存后列表刷新。
4. 短链开关切换成功并持久化。
5. 列表分页、空状态、操作列和 `el-dialog` 弹窗正常。
6. 操作审计显示操作用户，序号倒序，“查看详情”打开详情弹窗。
7. API Key 撤销后出现删除操作，未撤销时不能删除。
8. 亮色和暗色下页面背景、卡片、表格、表单、抽屉、图表、侧栏均有足够对比度。
9. 1200px 以下侧栏缩窄且主内容不被遮挡。

### 9.4 测试数据

- 不要使用或修改开发者的真实 `data/shorturl.db` 做破坏性测试。
- 后端验证使用临时目录：

```bash
DATA_DIR=$(mktemp -d) go run ./cmd/server
```

- 测试完成后清理临时目录和临时浏览器配置。
- 不要在文档、日志或提交中写入真实密码、会话 Cookie 或原始 API Key。

当前仓库尚未建立完整的自动化测试套件。修改探测、规则匹配、权限、缓存、删除级联等高风险逻辑时，应在对应 package 新增 `_test.go`，使用 `httptest` 和临时 SQLite，不访问真实网络或真实数据目录。

## 10. 修改不同类型功能时的检查点

### 新增后端接口

1. 判断权限：公开、已登录、资源所有者、管理员。
2. 在 `internal/httpapi` 实现处理器并注册到 `Routes()`。
3. 校验输入并返回统一 JSON 错误。
4. 写操作记录审计。
5. 涉及短链时同步失效缓存并重置 balancer 状态。
6. 更新 API 文档与前端的 `web/src/api.ts` 类型。

### 新增短链规则或路由能力

1. 更新 `internal/model`、`internal/httpapi/targets.go` 或 `links.go`。
2. 同步 `LinkFormDialog.vue` / `RuleEditor.vue` 的可视化编辑与校验。
3. 兼容历史 `rules_json` / `targets_json` 数据。
4. 更新 README 规则示例与本文对应章节。
5. 为边界条件补充测试。

### 新增管理页面

1. 在 `web/src/components` 创建页面组件。
2. 在 `web/src/router` 懒加载注册路由，并标注权限。
3. 在 `AdminLayout.vue` 的菜单和 `menuTitle` 增加入口（管理员页面放在 `isAdmin` 分支）。
4. 复用现有 `el-card`、`el-table`、`TablePagination`、`el-dialog` 模式。
5. 检查亮暗主题和中文 locale。
6. 更新本文页面列表。

### 修改视觉与交互

1. 先看 [项目规范](code-standards.md) 的 Element Plus 约束。
2. 不改变固定布局、标题位置、抽屉/弹窗类型和主题入口位置。
3. 优先复用 `--el-*` 变量和已建立的 `.page-container`、`.page-heading`、`.card-header` 等结构。
4. 在浏览器中实际打开亮色、暗色和对应交互后再提交。

## 11. 当前实现边界

- 单实例 SQLite，不是多节点共享数据库。
- 缓存、轮询计数和探测健康状态均为进程内状态，重启丢失。
- 日志接口固定返回最近 500 条，分页在前端完成。
- GeoIP 是可选的；没有 `.mmdb` 文件时，地域规则不会匹配。
- 管理后台目前为简体中文界面，Element Plus 使用 `zhCn` locale。
- 主题偏好保存在浏览器本地，不随账号跨设备同步。
