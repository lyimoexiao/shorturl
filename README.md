# ShortURL

[![License: MITNC-1.0](https://img.shields.io/badge/License-MITNC--1.0-red.svg)](LICENSE)

ShortURL 是一个基于 Go 与 Vue 3 的短链管理系统：默认使用 SQLite（WAL）与进程内 TTL + LRU 缓存，支持多用户、访问审计、GeoIP 地域分流、UA / Referer 规则、多目标负载均衡与受控 WASM 插件目标。

## 功能

- 随机 / 自定义短码、绑定域名、单链过期时间、单链缓存 TTL 与列表快速启停
- GeoIP 分流（GeoLite2-City、GeoCN 与 GeoLite2-ASN 合并库，中国大陆优先并支持区县）、UA / Referer 黑白名单与可视化插件规则
- 多目标分发：`single`、`round_robin`、`failover`，支持加权轮询、存活探测与自定义正常状态码
- 多用户与角色（`admin` / `member`）、API Key、会话查看与强制注销
- 密码登录与 Passkey（WebAuthn）免密登录，登录后可在“Passkey”页面管理自己的凭据
- 操作审计、访问记录（多维组合筛选）与统计，均使用服务端分页
- 缓存在线查看与清理、日志保留时间配置、访问记录与操作审计手动清理
- 受控 WASM 插件宿主：动态跳转目标、插件规则（`rule.evaluate`）、自定义页面、人机验证、中间页、公共短链、多域名短链与 iframe 管理页面
- 系统设置运行时生效；亮色 / 暗色主题（默认跟随系统，可持久化切换）
- 统一 Element Plus 中文界面与固定左侧 Sider 布局

## 技术栈

- 后端：Go 1.26、chi、GORM、SQLite、MaxMind GeoIP、Extism / Wazero；模块路径 `github.com/lyimoexiao/shorturl`
- 前端：Vue 3、TypeScript、Vite、Element Plus、Pinia、Vue Router、Axios、ECharts；包管理使用 pnpm 10.34.10

详细架构、数据模型、接口与插件 ABI 见 [开发文档](docs/development.md)、[项目规范](docs/code-standards.md) 与 [插件生态说明](docs/plugin-roadmap.md)。

## 快速开始

推荐使用 Docker 部署：官方 GHCR 镜像已内置构建好的前端、合并 GeoIP 数据库与运行时依赖，无需安装 Go、Node.js 或手动准备 IP 数据。

### Docker 部署（推荐）

```bash
docker run -d --name shorturl \
  --restart unless-stopped \
  -p 8080:8080 \
  -e ADMIN_PASSWORD='<你的管理员密码>' \
  -v shorturl-data:/app/data \
  ghcr.io/lyimoexiao/shorturl:latest
```

启动后访问 `http://localhost:8080/admin/`。首次启动会创建管理员 `admin`，密码来自 `ADMIN_PASSWORD`；生产环境必须显式设置，并建议固定版本标签（例如 `ghcr.io/lyimoexiao/shorturl:v0.0.3`）。

- 数据持久化：`/app/data` 保存 SQLite 数据库与自动生成的密钥，升级或重建容器时必须复用同一个数据卷。
- 对外地址与 Passkey：通过域名和 HTTPS 提供服务时设置 `SERVER_URL=https://short.example.com`；Passkey 登录需要 HTTPS 域名，不支持 IP 地址。
- 镜像标签：`v0.0.3`、`0.0.3`、`0.0`、`latest`，支持 `linux/amd64` 与 `linux/arm64`。
- 镜像构建期会校验并合并 GeoLite2-City（P3TERX `2026.12.16`）、GeoCN（`v26.4.19`）与 GeoLite2-ASN，中国大陆优先使用 GeoCN；合并库只打包进 Docker 镜像，不提交 Git，也不进入 Release 压缩包。
- 常用环境变量：`LISTEN_ADDR`、`DATA_DIR`、`SERVER_URL`、`ADMIN_USERNAME`、`ADMIN_PASSWORD`、`GEOIP_DB`、`PLUGIN_DIR`、`SHORTURL_SECRET_KEY`。运行时设置与完整变量说明见 [开发文档](docs/development.md)。
- 升级：拉取新镜像后使用同一数据卷重建容器。

### 本地开发

环境要求：Go 1.26+、Node.js 22+、pnpm 10.34.10。

```bash
# 终端 1：前端开发服务器
cd web
corepack enable
pnpm install
pnpm run dev

# 终端 2：后端 API（默认 :8080）
DATA_DIR=$(mktemp -d) ADMIN_PASSWORD='<你的管理员密码>' go run ./cmd/server
```

- 管理后台开发地址：`http://localhost:5173/admin/`
- 构建后访问：`http://localhost:8080/admin/`
- 首次启动创建管理员 `admin`，密码来自 `ADMIN_PASSWORD`；生产环境必须显式设置
- 短链跳转路径为 `/{code}`；根路径 `/` 不跳转后台，可由插件页面接管

### 从源码构建

```bash
cd web
pnpm install --frozen-lockfile
pnpm run lint
pnpm run build
cd ..
go build -o shorturl ./cmd/server
./shorturl
```

### 本地构建镜像

```bash
docker build -t shorturl:local .
docker run -d --name shorturl -p 8080:8080 \
  -e ADMIN_PASSWORD='<你的管理员密码>' \
  -v shorturl-data:/app/data shorturl:local
```

## Passkey

- 登录页保留用户名密码登录，同时提供“使用 Passkey 登录”
- 登录后侧栏进入“Passkey”页面，可添加、查看和删除自己的 Passkey
- 需要 HTTPS 或 `localhost` 访问（不支持 IP 地址）；系统设置中的“外部访问地址”非空时，管理后台应通过该域名访问
- Passkey 登录复用现有会话、Cookie、滑动续期与审计机制

## 插件

官方插件仓库：[lyimoexiao/shorturl-plugins](https://github.com/lyimoexiao/shorturl-plugins)，包含六个官方插件的源码、Manifest、构建脚本与发布包。在后台“插件管理”上传 ZIP 安装、配置、测试并启用；插件权限按 Manifest 声明，密钥加密保存且管理接口不回显。

插件仓库 CI 会执行各插件格式检查、`go vet`、单测、WASM 构建与 ZIP 打包；推送 `v*` tag 时会在插件仓库 Release 中发布全部插件 ZIP、各自的 SHA-256 文件与汇总校验和。

## CI 与发布

推送到 `main` 或提交 Pull Request 时，主仓库 CI 执行 Go 格式检查、`go vet`、`go test -race`、前端 lint / build 以及 Docker 构建和冒烟测试。

推送 `v*` tag 会发布 Linux、macOS 与 Windows（`amd64`、`arm64`）压缩包及 `checksums.txt`，并推送多架构镜像到 `ghcr.io/lyimoexiao/shorturl`（标签包含 `v<version>`、`<version>`、`<major>.<minor>` 和 `latest`）。当前版本：`v0.0.3`。

## 文档

- [AGENTS.md](AGENTS.md)：Coding Agent 开发入口
- [开发文档](docs/development.md)：架构、数据模型、运行流程与当前边界
- [项目规范](docs/code-standards.md)：Element Plus、交互、分包、验证与提交流程规范
- [插件生态与 ABI](docs/plugin-roadmap.md)：插件契约、宿主能力、官方插件与后续路线

## 许可证

本项目采用 [MIT + NO CLAUDE License (MITNC-1.0)](LICENSE)（SPDX：`LicenseRef-MITNC-1.0`）：基于 MIT 条款，但明确排除 Anthropic, PBC 及其关联方；完整定义与条款见 `LICENSE`。该许可证属于 source-available，并非 OSI 认可的开源许可证。
