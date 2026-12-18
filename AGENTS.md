# ShortURL Agent 开发指南

本文件是 Coding Agent 进入仓库后的第一入口。开始修改前，按顺序阅读：

1. [开发文档](docs/development.md)：当前架构、数据模型、运行流程与功能边界。
2. [项目规范](docs/code-standards.md)：代码、Element Plus 页面、交互、构建与提交流程规范。
3. [插件生态规划](docs/plugin-roadmap.md)：动态插件目标、插件宿主与 OpenList 官方插件规划；该文档描述未来方案，不是当前已实现能力。
4. 与任务直接相关的源码与配置，不要只读文档后猜测实现。

如果改动改变了接口、状态流转、权限、数据模型或用户可见行为，必须在同一次变更中同步更新文档。

## 项目基线

- 后端：Go 1.23、chi、GORM、SQLite（WAL）、进程内 TTL 缓存、MaxMind GeoIP。
- 前端：Vue 3、TypeScript、Vite、Element Plus、Pinia、Vue Router、Axios、ECharts。
- 管理后台入口：`/admin/`；API 前缀：`/api`；短链跳转：`/{code}`。
- 默认存储：`data/shorturl.db`；默认缓存：进程内 TTL 缓存。
- 前端 Lint：`@antfu/eslint-config`；后端格式与检查：`gofmt`、`go vet`、`go test`。
- 许可证：MIT，见 `LICENSE`。
- 远端：`origin`，分支：`main`。
- 官方插件仓库（筹备中）：`https://github.com/lyimoexiao/shorturl-plugins`；首个官方插件规划为 OpenList 动态下载直链插件，尚未实现。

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
- 操作审计必须显示操作用户；有操作详情时在操作列提供“查看详情”，点击后用 `el-dialog` + `el-descriptions` 展示，不把 JSON 堆在表格单元格里。
- 用户删除必须真正落库并级联清理短链、访问记录、API Key 和会话；现存用户不得被显示成“已删除用户”。已删除用户的历史审计才使用 `已删除用户 #<id>` 兜底。
- API Key 必须先撤销再删除；未撤销的密钥删除请求必须被拒绝。
- 多目标分发支持 `single`、`round_robin`、`failover`；负载均衡可独立开关存活探测，主备模式始终探测；正常状态码必须可配置。
- 管理后台必须能查看会话、强制注销、查看缓存状态与清除缓存、配置访问记录/审计日志保留时间和会话时长。
- 支持亮色/暗色主题。切换按钮放在固定侧栏底部、用户信息右侧；登录页右上角也提供同一入口。默认跟随系统，手动切换持久化到 `localStorage`。
- `ElAlert` 只用于确实需要强调的一次性/风险提示，例如 API Key 仅显示一次；普通说明使用 `el-text`，操作反馈使用 `ElMessage`，确认使用 `ElMessageBox`，表单错误使用校验规则。
- 颜色、边框、背景优先使用 `--el-*` 和项目已定义的侧栏变量，不新增破坏暗色模式的硬编码色块。

完整约束见 [项目规范](docs/code-standards.md)。

## 目录与分包

| 目录 | 职责 |
| --- | --- |
| `cmd/server` | 仅负责进程启动与依赖装配 |
| `internal/config` | 环境变量配置 |
| `internal/model` | GORM 模型与持久化字段 |
| `internal/store` | SQLite 打开、迁移、默认数据、清理任务 |
| `internal/httpapi` | 路由、认证、业务处理器、校验、审计 |
| `internal/balancer` | 加权轮询、主备选择、健康探测 |
| `internal/cache` | 进程内 TTL 缓存与状态统计 |
| `internal/geo` | MaxMind GeoIP 查询 |
| `web/src/components` | Element Plus 页面与功能组件 |
| `web/src/stores` | Pinia 状态层（会话、后台数据、主题） |
| `web/src/router` | Vue Router 懒加载路由与权限守卫 |
| `web/src/api.ts` | 共享 Axios 实例与接口类型 |
| `web/src/style.css` | 全局布局、主题变量和组件补充样式 |
| `docs` | 面向 Agent 和开发者的架构与规范文档 |

不要新增无必要的顶层目录。功能应落在既有包边界内；确实需要拆分时，先确认职责并同步文档。

## 工作流程

1. 确认需求对应的真实运行路径，从输入、校验、持久化、缓存到界面展示完整追踪。
2. 优先修复根因，不覆盖症状；检查同模式的其他调用点和同类页面是否也需要一并处理。
3. 保持改动聚焦，不顺手重构无关代码，不改变用户没有要求改变的产品决策。
4. 修改前端时同步检查 Element Plus 组件用法、中文 locale、暗色模式、分页、空状态和响应式布局。
5. 修改后端时同步检查权限、资源归属、审计记录、缓存失效和负载均衡状态重置。
6. 运行对应验证；涉及 UI 时在浏览器中实际查看亮暗两种主题。
7. 更新受影响的文档，检查 diff 中只有本次目标文件。

## 常用验证

后端：

```bash
gofmt -w cmd/server internal
go vet ./...
go test ./...
```

前端：

```bash
cd web
npm run lint
npm run build
```

后端测试和破坏性实验使用临时 `DATA_DIR`，不要直接操作或提交 `data/`。涉及并发、探测或缓存时优先补充对应 package 的测试，并根据风险运行 `go test -race ./...`。

## Git 与提交

- 必须使用当前机器的全局 Git 配置（`git config --global user.name` / `user.email`），不要设置仓库级身份或覆盖全局配置。
- 提交信息使用 Conventional Commits，按用户要求只写简短单行，不附加 body。
- 一个提交只做一件事。示例：
  - `feat: support custom probe status codes`
  - `fix: align login page with Element Plus`
  - `refactor: use right drawer for link form`
  - `docs: add agent development guides`
- 不要提交 `web/dist`、`web/node_modules`、`data/`、环境文件或临时数据库。
- 除非用户明确说只保留本地改动，完成验证后提交并推送到 `origin main`；推送前确认提交作者来自全局配置，工作区只包含预期文件。

## 完成前自检

- 功能是否覆盖了完整路径，而不只是单个函数或单个按钮？
- 是否保留了固定侧栏、中文 Element Plus、右侧短链 Drawer、分页、审计详情和主题切换位置等既有决策？
- 是否没有滥用 `ElAlert`、没有手写基础表单控件、没有把 JSON 直接暴露给用户编辑？
- 是否检查了亮色、暗色、登录页、表格、弹窗和抽屉？
- `npm run lint`、`npm run build`、`go vet ./...`、`go test ./...` 是否按影响范围通过？
- 文档是否与当前行为一致？
- 最终回复是否简洁说明了变更、验证结果和提交哈希？
