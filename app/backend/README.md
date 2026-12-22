# 甲骨文个人云控制中心 · 后端

Go HTTP API（前缀 `/api/v1`）+ SQLite（`modernc.org/sqlite` 纯 Go 驱动）。
依据 `../../control-center-gpt-design/DESIGN-slim.md` 第 6–8 章，P0 只读：
服务器写动作端点存在但一律 `403 {code: CAPABILITY_DISABLED}`，
`confirm_token` 一次消费与 Docker Inspect 白名单投影已实现并单测，
执行器留待阶段 3 授权。

## 运行

```bash
go build -o server .
ADDR=127.0.0.1:18090 \
DATA_DIR=./data \
ADMIN_USERNAME=admin \
ADMIN_PASSWORD='<占位，首次启动创建管理员>' \
COLLECTOR_MODE=real \
STATIC_DIR=../web/dist \
./server
```

## 配置（全走 env）

| 变量 | 默认 | 说明 |
|---|---|---|
| `ADDR` | `127.0.0.1:18090` | 监听地址 |
| `DATA_DIR` | `./data` | SQLite 目录（0700，库文件 0600） |
| `STATIC_DIR` | 空 | 前端静态目录；存在则 SPA fallback，空则根路径返回 API 说明 JSON |
| `ADMIN_USERNAME` | `admin` | 首次启动创建的管理员名 |
| `ADMIN_PASSWORD` | 空 | 首次启动创建管理员的密码（PBKDF2-SHA256 哈希入库）；为空则不创建 |
| `TOTP_SECRET` | 空 | base32 密钥；设置后登录强制 TOTP（HMAC-SHA1，30s 步，±1 窗） |
| `SESSION_SECRET` | 空 | confirm_token HMAC 密钥；为空则自动生成并存 DB `kv` 表 |
| `COLLECTOR_MODE` | `mock` | `mock` 演示数据；`real` 真实只读采集（见下） |
| `BESZEL_URL` | 空 | 保留兼容，不再使用：Beszel API 未登录返回空列表、需登录且 MFA 待绑，指标改走 `/proc`，不存 Beszel 密码 |
| `DOCKER_SOCKET` | `/var/run/docker.sock` | real 模式 Docker daemon socket，仅白名单 GET + 字段白名单投影；`off` 禁用。挂载 `:ro` 不等于只读，能写 socket 等价 root |
| `DOCKER_PROXY_URL` | 空 | 只读 socket-proxy 的 TCP 地址，设置后优先于直读 socket（更稳妥） |
| `PROC_ROOT` / `DISK_PATH` | `/proc` / `/` | 指标采集根（容器内指向宿主机 /proc 只读挂载）与磁盘统计挂载点 |
| `LEVEL_PANEL_URL` | 空 | 等级加速面板无令牌基础入口；令牌只存浏览器，后端不存不代理 |
| `CADDYFILE_PATH` | 空 | real 模式解析 Caddy 站点与 reverse_proxy 上游摘要 |
| `OPERATIONS_ENABLED` | `false` | P0 保持 false；即使 true，写动作执行器未实现，仍返回 403 |

## 安全要点

- 会话 cookie `pccc_session`：HttpOnly、SameSite=Lax、Path=/、12h 绝对过期，
  HTTPS（TLS 或 `X-Forwarded-Proto: https`）时加 Secure；DB 只存 token 的 SHA-256 哈希。
- 写请求 CSRF：Origin/Referer 同源或带 `X-Requested-With` 头，否则 403 `CSRF_REJECTED`。
- 请求体上限 64KiB，超限 413 `BODY_TOO_LARGE`。
- 审计日志哈希链（`pccc-audit-v1|seq|prev_hash|canonical_json`）写入 SQLite，
  `GET /security/anchors` 校验；远端锚定未授权，固定显示 unanchored。
- 总览布局存 DB 带 revision，PUT 原子 CAS，冲突 409 `VERSION_CONFLICT`。
- 已知风险（iptables INPUT 全放行）只出现在 `/security/findings`，总览 anomalies 默认空。
- 等级加速不存令牌，`level_grind.panel_url` 只放无令牌基础入口（当前为空）。

## 测试

```bash
go vet ./... && go test ./...
```

覆盖 TOTP（RFC 6238 向量）、confirm_token 一次消费与重放/篡改拒绝、
Docker 投影剔除 Env/Cmd/未审计 Labels/mount 源路径、审计链校验与篡改检测、
登录会话/CSRF/写动作禁用/布局 revision/超限请求体/TOTP 强制登录。

## real 采集口径（2026-12-22 接入）

- 系统指标/主机：`/proc/stat|meminfo|net/dev|uptime|loadavg` + `statfs`，CPU/网络为两次采样差分，趋势为进程内最近 60 点。选 /proc 不选 Beszel API：未登录调 Beszel 记录列表返回空，登录抓取要存 Beszel 密码且与 MFA 冲突；Beszel 保留作历史查看。
- Docker：socket 白名单 GET（containers/images/networks/volumes/version/单容器 inspect），严格字段投影（名称/镜像/状态/健康/端口/Compose 标签），不回 Env/Cmd/完整 labels/挂载源路径/原始 JSON。socket 缺失/无权限时列表为空并带 `error_code`（如 `socket_not_found`/`permission_denied`），不崩、不造假。运行用户需在 `docker` 组或经 socket-proxy。
- systemd：`systemctl list-units/list-timers --output=json`，system + user 双通道标注；user 通道要求进程与目标用户同属一个 user manager（甲骨文上等级加速是 ubuntu 的 user 服务，建议以 ubuntu 身份跑或设 `XDG_RUNTIME_DIR=/run/user/<uid>`）。
- 监听：`ss -tulnp`（进程名不带 pid），缺失时回退 `/proc/net/{tcp,tcp6,udp,udp6}`。暴露只报 host 监听层，防火墙/OCI/外部可达保持 unknown。
- 站点/证书：`CADDYFILE_PATH` 只读解析域名与上游；证书对站点域名做 TLS 探测（缓存 1 小时）。
- 应用：按已知应用名匹配容器与 user 服务，宿主机上不存在的应用不出现。
- 任务/设置保持 mock，API 信封与每行均标 `mock:true`（设置里的 collector/operations/totp 字段为实时配置）。
- 等级加速浏览器直连：后端只下发 `LEVEL_PANEL_URL` 基础入口，浏览器拼本地令牌直连挂机面板。
- 登录两步：`POST /auth/login` 密码通过后若开 TOTP 返回 `totp_required:true` + 5 分钟 HttpOnly pending cookie，`POST /auth/totp/verify` 验码后才发会话；pending 一次性消费。bootstrap 仍为首次启动 env `ADMIN_USERNAME/ADMIN_PASSWORD` 建管理员（PBKDF2 哈希入库，之后改 env 不改密码），`TOTP_SECRET` env 预置强制 TOTP，无 Web 注册/绑定入口。
