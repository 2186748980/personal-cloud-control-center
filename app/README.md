# 甲骨文个人云控制中心

手机优先、白色界面、先只读后受控操作的个人云运维入口：统一看清资产、运行状态和公网暴露，只在明确授权、确认与审计后改变服务器。

- 技术栈：Go 后端（`backend/`）+ React/TypeScript 前端（`web/`）+ SQLite；前端静态资源随后端同源分发，指标复用 Beszel，不另建主机采集器。
- 设计依据：`DESIGN-slim.md`（精简修订版）。本文与代码均为开发/联调材料，**不构成部署、监听或服务器变更授权**。
- 当前阶段：**P0 只读盘点**；**阶段3受控操作尚未授权**。拟用回环端口 `127.0.0.1:18090` 非已部署事实。

## 页面范围（固定 7 个一级页面）

总览、应用、Docker、系统、网络与安全、任务、设置。业务详情走所属页面子路由；不设独立日志页（日志只在应用/容器/服务/任务详情的页签里），不设全局搜索。

- 总览：资源横条与趋势、新增异常区（有新增异常才出现，不可隐藏）、等级加速合并卡、应用快捷卡、近期任务/变化；模块可增删排序。
- 应用：Vaultwarden、sing-box、Beszel、等级加速等业务聚合（容器/systemd/timer/端口/站点），「打开应用」为蓝色文本链接，与「查看详情」分开。
- Docker：容器、Compose 项目、镜像、网络、卷元数据，只读安全投影，不浏览卷内容。
- 系统：主机概况、system/user 服务、timer，两通道显式标注。
- 网络与安全：监听端口、站点与证书、五层公网暴露证据、风险（含 iptables 全放行等已知长期风险）、统一端口基线、审计与通知状态。
- 任务：既有计划与执行记录（复用既有 timer/脚本/flock，不新建调度器），`skipped_locked` 不计失败。
- 设置：外观与总览布局、数据源状态、认证与会话、能力状态与脱敏诊断。

明确不做：应用商店、建站、数据库管理、WAF、任意终端、任意命令执行；网站与证书仅只读盘点。文件/备份本版不预留导航与路由，未来上传须独立授权。

## 本地运行方式一：Docker Compose

前置：Docker Compose；`web/package-lock.json` 存在（`npm ci` 需要）；构建期能拉取基础镜像与依赖。

```sh
cp .env.example .env
# 编辑 .env：替换 ADMIN_USERNAME/ADMIN_PASSWORD，SESSION_SECRET 用 openssl rand -hex 32 生成
# COLLECTOR_MODE 保持 mock，OPERATIONS_ENABLED 保持 false
docker compose up --build -d
docker compose ps
curl -s http://127.0.0.1:18090/api/v1/bootstrap/status
```

浏览器打开 `http://127.0.0.1:18090`（仅宿主机回环可达）。日志与停止：

```sh
docker compose logs -f control-center
docker compose down        # 不删数据卷；down -v 会删 cc-data，慎用
```

容器口径：非 root、只读根文件系统、`cap_drop: ALL`、`no-new-privileges`、数据卷 `cc-data:/data`、内存 512m / 1 CPU 上限。**不挂 docker.sock**——Docker 数据经专用受限 Proxy 读取，Proxy/agent 不在本 compose 内，须独立授权部署。

反代示例见 [deploy/Caddyfile.example](deploy/Caddyfile.example)（占位域名，未部署，启用需独立授权）。

## 本地运行方式二：本地 go + npm

前置：Go、Node.js/npm。后端在 `backend/`（`go.mod` 在此），前端在 `web/`（`package.json` 在此）。

```sh
cp .env.example .env
set -a; . ./.env; set +a
export LISTEN_ADDR=127.0.0.1:18090 STATIC_DIR=./web/dist DATA_DIR=./data
mkdir -p "$DATA_DIR"
```

终端一（后端，入口在 `backend/` 根包）：

```sh
cd backend
go mod download
go run .
```

终端二（前端开发服务器，需把 `/api` 代理到 `http://127.0.0.1:18090`，以 `web/` 内 Vite 配置为准）：

```sh
cd web
npm ci
npm run dev
```

或先构建前端再由后端同源分发：`cd web && npm ci && npm run build`（产物 `web/dist`，对应 `STATIC_DIR`）。常用目标见 `Makefile`：`make build / test / run / dev / docker-up`。

## 首次登录与 TOTP 配置

当前实现口径（与设计文档的 bootstrap 一次性令牌流程不同，部署前需再定）：

1. 首次启动时后端按 `.env` 的 `ADMIN_USERNAME` / `ADMIN_PASSWORD` 创建管理员（密码 PBKDF2-SHA256 哈希存 SQLite）；`ADMIN_PASSWORD` 为空则不建管理员，`GET /api/v1/bootstrap/status` 显示未初始化。
2. TOTP：`.env` 设置 `TOTP_SECRET`（base32）后登录强制校验 6 位码（30 秒步、±1 窗）；未设置时仅密码登录——正式部署必须设置。密钥只存保险库与服务器 `.env`（0600），不进仓库/聊天/日志。
3. 会话 Cookie `HttpOnly; SameSite=Lax; Path=/`，数据库只存 token 哈希，有效期 12 小时；写请求做同源 CSRF 校验。
4. 忘记密码/TOTP 丢失：停服务后改 `.env` 并删除数据目录中的用户记录或重建数据卷；无 Web 找回后门。

## mock / real 采集切换

- `COLLECTOR_MODE=mock`（默认）：模拟数据，只用于本地开发与界面联调；页面须能区分模拟与真实，未接入显示「未接入」，不用假数据冒充真实状态。
- `COLLECTOR_MODE=real`：切换前逐项完成数据源独立授权与验证——Beszel API/MFA 兼容鉴权与历史数据能力需验证，验证失败显示未接入并保留 Beszel 蓝色跳转，不关 MFA、不加 basic_auth；Docker 经受限 Proxy（白名单+字段投影）；system/user D-Bus 固定通道（user 仅已授权的 `ubuntu` 通道）；Caddy 只读站点/证书摘要。
- 切换方式：改 `.env` 后重启服务（compose：`docker compose up -d`；本地：重启后端进程）。数据源地址/凭据只经获准的本机配置流程变更，设置页只读展示安全摘要。
- `OPERATIONS_ENABLED` 与采集模式无关：阶段3未授权前恒为 `false`，服务器写动作一律拒绝。

## 阶段说明与未授权项

| 范围 | 状态 |
|---|---|
| 阶段1：Beszel 部署 | 已完成（Hub/Agent 回环绑定，MFA 待绑定的事项以现状为准） |
| 阶段2：白色侧边栏原型 | 已冻结 |
| P0：只读盘点 + 控制台内部设置 | 本项目范围；页面不渲染管理操作按钮，详情只文字说明「只读，管理操作未授权」 |
| 阶段3：受控操作（Docker/systemd 启停、任务触发、基线修改、能力开启、解冻、confirm_token 流程） | **未授权**，接口即使存在也返回 `READ_ONLY` / `CAPABILITY_DISABLED` |
| Uptime Kuma、Homepage、Restic、Cockpit | **未授权、未部署**，不作为 P0 依赖，不预留安装入口 |
| 文件、备份、上传 | 未授权，本版不预留导航/路由/页面 |

只读禁止的是对被管理服务、配置与业务文件的变更；登录、审计、采集游标、个人偏好等控制台内部必要写入允许。

## 安全边界

- 后端非 root、只绑 `127.0.0.1:18090`；不持有 Docker 原生 socket、不加入 `docker` 组、不依赖免密 sudo。前端不直连 Docker socket、D-Bus、agent 或 Beszel 管理接口。
- Docker Proxy/agent 只用 Unix socket、不开 TCP；Proxy 按方法/路径/目标/参数白名单限制并投影安全字段（不回 Env、完整命令、原始挂载路径、完整 labels、原始 Inspect JSON）；`:ro` 挂 socket 不构成只读保障。
- 敏感文件与秘密字段即使管理员也不可直接读取，无「仍要查看」入口；诊断/日志服务端先脱敏，不含 Cookie、Authorization、环境变量、完整配置、通知密钥、等级加速令牌。
- 等级加速令牌默认只存当前标签页 `sessionStorage`，不上传、不进布局 JSON/路由/公开仓库；服务端只存无令牌基础入口。
- 有效能力 = 服务端阶段允许 ∩ agent 允许 ∩ 当前会话权限 ∩ 非冻结；admin 身份不越界，前端隐藏按钮不构成权限控制。有副作用请求全做 CSRF 校验（SameSite + 自定义头 + 精确 Origin）。
- 审计记录登录、权限拒绝、内部变更与未来管理动作；哈希链与远端锚定分开显示，未授权锚定显示「未锚定」，不宣称不可篡改。
- 控制台停止不影响 Vaultwarden、sing-box、Beszel、Caddy、等级加速与既有 timer；不接管现有部署、不自动重建容器、不改 Compose 文件。
- 密码与验证码绝不进聊天、文件、截图、代码或日志；`.env` 权限 600、不提交。

## 目录结构

```text
.
├── Dockerfile              # 多阶段：node 构建 web、go 构建 backend、alpine 非 root 运行
├── docker-compose.yml      # 回环绑定 127.0.0.1:18090、只读根、cap_drop ALL、数据卷
├── .env.example            # 全占位符环境变量示例
├── Makefile                # build/test/run/dev/docker 目标
├── deploy/
│   └── Caddyfile.example   # 反代示例（占位域名，未部署）
├── docs/
│   └── API.md              # 端点清单与 DESIGN 第7章对应关系
├── backend/                # Go 后端（go.mod 在此；入口优先 cmd/server）
└── web/                    # React/TypeScript 前端（package.json 在此；产物 dist/）
```

API 清单见 [docs/API.md](docs/API.md)。
