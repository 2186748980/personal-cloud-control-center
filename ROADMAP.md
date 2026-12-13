# Personal Cloud Control Center — ROADMAP

每阶段独立测试、验收、回滚；上一阶段未验收不进下一阶段。服务器变更每阶段单独授权。

## 阶段 1：需求与架构设计（本阶段）
交付 PRD / ARCHITECTURE / SECURITY / ROADMAP、导航结构、线框、技术选型。验收：用户审核通过。无服务器变更。

## 阶段 2：UI 原型与交互设计
- 设计系统：色彩/字体/间距/圆角令牌，深色优先，组件库（表格、卡片、状态徽标、日志流、确认弹窗）。
- 可交互原型：总览、应用、Docker、系统、日志、任务六个核心页面，假数据驱动，桌面+手机两版。
- 用 frontend-design / ui-ux-pro-max / web-design-guidelines 定方向，webapp-testing 做 360/390 宽与大字体检查。
验收：用户确认视觉与交互；原型可点通主流程。回滚：不涉及服务器。

## 阶段 3：本地开发 — Dashboard 与只读资产发现
- Go 后端骨架：auth、discovery、metrics（Beszel 客户端）、audit、SQLite。
- 前端：总览、应用资产、Docker 只读、systemd 只读、网络盘点、日志只读、任务只读。
- 本地以 mock/录制数据开发；对真实服务器只做只读 API 联调（经 SSH 隧道，不上线）。
验收：只读功能完整、审计落库、权限分级生效；单元+接口测试通过。回滚：本地项目，不影响服务器。

## 阶段 4：接入 Oracle A1 — 安全 API 上线
- 部署 pccc-server（127.0.0.1:18090，systemd user）+ Caddy 子域名反代（备份 Caddyfile 后 reload）。
- 管理员账号创建（密码用户自定走安全入口）、登录限流、只读模式先行一周观察。
验收：HTTPS 可达、现有服务全正常、公网无新增端口、审计完整。回滚：停 pccc 服务 + Caddyfile 拷回 reload + 删 DNS 记录。

## 阶段 5：逐步开放管理操作
顺序：Docker 启停重启 → systemd user 服务 → 任务手动触发 → 文件浏览/下载 → 文件编辑 → systemd system 服务（经 agent）。
每项：白名单动作、二次确认、审计、失败回滚说明齐备才开放；逐项验收、逐项可关（功能开关）。
验收：每项操作实测+审计核对+现有业务无影响。回滚：关功能开关即回只读。

## 阶段 6：备份、安全审计与告警
- Restic → Cloudflare R2：计划、历史、恢复验证（先手动首备并实测恢复）。
- 安全中心：暴露基线告警、权限审计、登录审计。
- 告警接现有 10 渠道；Uptime Kuma / Homepage / Cockpit 是否仍需要在此阶段复评（控制台可能已覆盖其职责，避免重复部署）。
验收：备份成功且恢复验证通过；告警实测送达。回滚：停计划与告警，仓库数据保留。

## 模块开发顺序（后端）
auth/audit → discovery → metrics(Beszel) → docker(只读) → systemd(只读) → network → logs → tasks(只读) → 写操作逐项 → files → backup → security 告警。
