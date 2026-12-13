# Personal Cloud Control Center — ARCHITECTURE

## 1. 技术选型及理由

| 层 | 选型 | 理由 |
|---|---|---|
| 后端 | Go（单二进制） | ARM64 原生、内存占用低、并发好；Docker/systemd/journal 都有成熟库；单文件部署、systemd 托管简单；与 1Panel 同栈证明可行 |
| 前端 | React + Vite + TypeScript | 组件生态成熟，表格/图表/日志流都有高质量方案；构建产物静态文件由后端内嵌托管，前后端分离开发、单体交付 |
| 图表 | ECharts 或 uPlot | 趋势图需求明确；uPlot 更轻，ECharts 更全，二选一在原型阶段定 |
| 数据库 | SQLite（WAL） | 单用户、数据量小；零运维、文件级备份；审计与资产缓存足够 |
| 实时 | SSE（Server-Sent Events） | 日志流与状态推送单向足够，比 WebSocket 简单且穿透反代友好 |
| 部署 | systemd user service + Caddy 反代 | 与现有面板一致；绑 127.0.0.1，域名 + 认证在 Caddy 层与应用层双保险 |

不选 Node 后端：常驻内存与依赖体积不如 Go；不选 Python：并发与打包弱于 Go（现有面板 Python 够用是因为小）。

## 2. 系统结构

```
浏览器 ──HTTPS── Caddy ──127.0.0.1── pccc-server (Go, ubuntu 用户)
                                      ├─ 静态前端（内嵌）
                                      ├─ REST API /api/v1/*
                                      ├─ SSE 日志/状态流
                                      ├─ SQLite（资产缓存/审计/设置）
                                      ├─ Beszel API 客户端（指标与趋势，复用）
                                      ├─ Docker API 客户端（unix socket，只读起步）
                                      ├─ systemd D-Bus 客户端（system + user）
                                      ├─ journal 读取
                                      └─ pccc-agent（特权助手，unix socket）
                                           └─ 白名单操作：system 服务启停、
                                              文件写、Restic 执行等
```

权限分离是核心：pccc-server 以 ubuntu 运行、只绑回环；需要 root 的操作经 pccc-agent（root，systemd system service）执行，agent 只接受枚举式白名单指令（动作+目标 ID），不接受任意命令字符串。Docker Socket 只被后端进程访问，前端永不直连。

## 3. 模块划分（后端）

- `auth`：账号、会话、权限分级、审计写入。
- `discovery`：资产发现（Docker/Compose/systemd/timer/端口/Caddy 站点），定时扫描+事件增量，结果入 SQLite 缓存。
- `metrics`：Beszel 数据代理与缓存；本机即时指标（/proc）兜底。
- `docker`：容器/镜像/网络/卷/Compose 的查询与受控操作。
- `systemd`：unit 列表/状态/启停、timer、journal 查询。
- `network`：监听端口、连接、Caddy 站点与证书盘点、暴露检查。
- `files`：白名单根目录内的浏览/上传/下载/编辑，敏感文件打码。
- `logs`：多源日志聚合、筛选、SSE 跟随、脱敏。
- `tasks`：level-daily 与 timer 执行记录、音乐自动化状态、手动触发（复用现有 flock 语义）。
- `backup`：Restic 计划/快照/验证，经 agent 执行。
- `security`：暴露审计、权限审计、登录与操作审计查询、告警分发（复用 10 渠道）。
- `audit`：所有管理操作统一落审计表（谁、何时、什么、结果）。

## 4. 数据模型（SQLite）

- `users(id, name, password_hash, role, totp_secret_enc, created_at)`
- `sessions(id, user_id, expires_at, ip, ua)`
- `assets(id, kind[container|compose|unit|timer|port|site], key, name, category, hidden, meta_json, last_seen_at, status)`
- `asset_overrides(asset_key, display_name, category, hidden)` — 人工修正与自动发现分离，扫描不覆盖人工设置。
- `audit_log(id, ts, user_id, action, target, params_digest, result, ip)` — 只追加，不更新不删除。
- `task_runs(id, source, started_at, finished_at, status, summary)` — timer 与音乐任务执行记录。
- `backup_plans(id, name, paths_json, schedule, retention, enabled)`
- `backup_runs(id, plan_id, started_at, finished_at, status, snapshot_id, bytes)`
- `alerts(id, ts, level, source, message, acked_at)`
- `settings(key, value_json)`

指标时序不自建：趋势数据查 Beszel，控制台只缓存最近快照。

## 5. API 设计原则

- REST `/api/v1/`，资源式路径；操作类用 POST 子资源（如 `POST /containers/{id}/restart`）。
- 所有写操作要求：已认证 + 权限等级足够 + 审计落库；高风险操作要求二次确认令牌（前端弹窗确认后带 `confirm_token`，服务端校验时效与目标绑定）。
- 无任意命令接口；参数全部枚举/白名单校验；请求体 64KB 上限（沿用 P7 经验）；错误码与文案统一。
- SSE：`/api/v1/stream/logs`、`/api/v1/stream/status`，断线重连带游标。

## 6. 与现有系统的关系

- Beszel：保留，指标与容器资源数据走其 API；控制台不重复采集时序。
- 现有面板（kg/wyy/bili/music）：保留运行，控制台资产中心收录并外链；任务中心读其状态文件与日志，不改其代码。
- Caddy：只读解析站点；控制台自身经 Caddy 反代上线（新子域名），改动走备份+reload 流程。
- level-daily 与锁：任务触发复用现有 flock，冲突语义一致（LOCKED 不算失败）。

## 7. 部署形态（阶段 4）

`~/control-center/pccc/`：二进制、SQLite、配置（600）。systemd user service `pccc.service` 绑 127.0.0.1:18090（避开现有端口段）；agent 为 system service + unix socket（权限 660，组限定）。回滚：停服务即下线，不影响任何现有服务。
