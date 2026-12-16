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
COLLECTOR_MODE=mock \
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
| `COLLECTOR_MODE` | `mock` | `mock` 贴合真实场景的演示数据；`real` 真实采集骨架 |
| `BESZEL_URL` | 空 | real 模式 Beszel 指标 HTTP 入口（未配置/失败 → freshness unknown/stale，不造假） |
| `DOCKER_PROXY_URL` | 空 | real 模式 Docker 只读 Proxy（仅白名单 GET 路径，返回前字段投影） |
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
