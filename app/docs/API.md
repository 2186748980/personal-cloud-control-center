# API 端点清单

依据 `DESIGN-slim.md` 第 7 章。前缀统一 `/api/v1`，UTF-8 JSON。下表路径均省略前缀（如 `/overview` 即 `/api/v1/overview`）。

状态标注口径：

- **骨架·P0**：P0 范围内接口（只读查询或控制台内部写入），已按设计定义，本地联调已验证主要 GET 端点与登录流程（mock 模式）；real 采集为骨架。
- **禁用·阶段3未授权**：受控操作未获授权；即使代码中存在定义，服务端能力开关必须返回 `READ_ONLY` 或 `CAPABILITY_DISABLED`，前端不展示可用按钮。
- **禁用·P0未开放**：设计中有定义但 P0 页面/能力不开放（如业务元数据编辑、重新发现、立即探测），同样由服务端拒绝。
- **已实现**：2026-12-22 real 只读采集接入后，下列端点在 `COLLECTOR_MODE=real` 下返回真实数据：`/metrics`（/proc）、`/overview`、`/apps`、`/assets`、Docker 列表与单容器详情（socket 白名单 GET+投影）、`/system/host|units|timers`（system+user 双通道）、`/network/listeners|sites|certificates|exposures`、`/security/findings|baselines`、登录两步 TOTP（`/auth/login`→`/auth/totp/verify`）。`/tasks`、`/task-runs`、`/settings` 保持 mock，信封与行均标 `mock:true`。采集失败返回空列表 + 信封 `error_code`，不造假。

权限：`V` viewer 只读、`O` operator（仅明确授权的枚举动作）、`A` admin，`A ≥ O ≥ V`；`P` 初始化/TOTP 绑定期受限临时会话；`—` 无需普通登录会话，但须对应初始化保护机制。

## 与 DESIGN 第 7 章的对应关系

| DESIGN 章节 | 内容 | 本文档位置 |
|---|---|---|
| 7.1 公共约定 | 前缀、权限、CSRF、64KiB 上限、能力交集、不提供全局搜索/文件/上传/备份端点 | 公共约定 |
| 7.2 REST 端点 | 认证/总览/应用资产/Docker/系统/网络与安全/任务/设置与诊断 | 下方各分组表 |
| 7.3 日志只读接口与 SSE | 详情页日志页签接口、状态 SSE 与约束 | 日志与 SSE |
| 7.4 错误与操作确认 | 统一错误结构、错误码表、阶段3 confirm_token 要求 | 错误与操作确认 |

## 认证、总览与控制台内部设置（7.2）

| 方法 | 路径 | 权限 | confirm_token | 状态 | 说明 |
|---|---|---:|---|---|---|
| GET | `/bootstrap/status` | — | 否 | 骨架·P0 | 只返回初始化是否已关闭；兼作容器健康检查探活 |
| POST | `/bootstrap/complete` | — | 否 | 骨架·P0 | 本机一次性令牌创建所有者，进入 TOTP 绑定 |
| POST | `/auth/login` | — | 否 | 骨架·P0 | 密码验证，进入受限 TOTP 挑战 |
| POST | `/auth/totp/verify` | P | 否 | 骨架·P0 | 完成登录 |
| POST | `/auth/totp/enroll` | P | 否 | 骨架·P0 | 生成一次性绑定材料 |
| POST | `/auth/totp/activate` | P | 否 | 骨架·P0 | 验证并激活 TOTP |
| POST | `/auth/step-up` | V | 否 | 骨架·P0 | 密码+TOTP，更新近期认证时间 |
| POST | `/auth/logout` | V | 否 | 骨架·P0 | 吊销当前会话 |
| GET | `/auth/me` | V | 否 | 骨架·P0 | 当前角色、会话与 TOTP 状态 |
| GET | `/auth/sessions` | A | 否 | 骨架·P0 | 会话清单 |
| DELETE | `/auth/sessions/{id}` | A | 否 | 骨架·P0 | 吊销指定会话 |
| POST | `/auth/password` | A | 是 | 骨架·P0 | 需近期重新认证；成功后吊销旧会话并审计 |
| GET | `/capabilities` | V | 否 | 骨架·P0 | 当前有效能力（服务端∩agent∩角色∩阶段∩非冻结） |
| GET | `/overview` | V | 否 | 骨架·P0 | 总览聚合；新增异常单独标识 |
| GET | `/metrics` | V | 否 | 已实现 | /proc+statfs 资源指标（Beszel API 需登录+MFA 待绑，不存密码抓取） |
| GET | `/preferences/dashboard` | V | 否 | 骨架·P0 | 总览模块布局 |
| PUT | `/preferences/dashboard` | V | 否 | 骨架·P0 | 改本账户布局，用 revision 并发校验 |
| GET | `/operations/{id}` | O | 否 | 禁用·阶段3未授权 | 阶段3授权后查操作结果 |

## 应用与资产（7.2）

| 方法 | 路径 | 权限 | 状态 | 说明 |
|---|---|---:|---|---|
| GET | `/apps` | V | 骨架·P0 | 应用列表 |
| GET | `/apps/{id}` | V | 骨架·P0 | 应用详情及资源组成 |
| PATCH | `/apps/{id}` | A | 禁用·P0未开放 | 控制台元数据编辑；P0 不开放改名/分类/隐藏/关联编辑 |
| GET | `/assets` | V | 骨架·P0 | 统一资产清单 |
| GET | `/assets/{id}` | V | 骨架·P0 | 单个资产安全投影 |
| PATCH | `/assets/{id}/override` | A | 禁用·P0未开放 | 人工覆盖（改名/分类/隐藏/说明）；不能覆盖运行状态与暴露证据 |
| POST | `/discovery/runs` | A | 禁用·P0未开放 | 只读重新发现（最多 1 次/分钟/用户）；P0 不提供重新发现按钮 |

## Docker（7.2）

| 方法 | 路径 | 权限 | 状态 | 说明 |
|---|---|---:|---|---|
| GET | `/docker/containers` | V | 已实现 | socket 白名单 GET，容器名/镜像/状态/健康/端口/Compose 标签投影 |
| GET | `/docker/containers/{id}` | V | 已实现 | 容器详情白名单投影，不返回原始 Inspect |
| GET | `/docker/projects` | V | 骨架·P0 | Compose 项目安全元数据 |
| GET | `/docker/images` | V | 骨架·P0 | 镜像元数据 |
| GET | `/docker/networks` | V | 骨架·P0 | Docker 网络元数据 |
| GET | `/docker/volumes` | V | 骨架·P0 | 卷元数据，不浏览卷内容 |
| POST | `/docker/containers/{id}/actions` | O | 禁用·阶段3未授权 | 仅 `start/stop/restart` 枚举，须 confirm_token；P0 必须禁用 |

Inspect 投影只允许：容器 ID 摘要、名称、状态、health 状态、镜像标识、已审计标签子集、发布端口安全摘要、网络关联安全摘要、所属应用映射字段。禁止返回原始 Docker JSON、Env、完整命令参数、原始挂载源路径、完整 labels。读取经 daemon unix socket 白名单 GET + 字段投影（或 DOCKER_PROXY_URL 只读代理，优先）；注意 socket 挂载 :ro 不等于只读，能写 socket 等价 root。

## 系统（7.2）

| 方法 | 路径 | 权限 | 状态 | 说明 |
|---|---|---:|---|---|
| GET | `/system/host` | V | 骨架·P0 | OS、架构、内核、运行时长等安全摘要 |
| GET | `/system/units` | V | 骨架·P0 | system/user unit 列表（通道显式标注） |
| GET | `/system/units/{id}` | V | 骨架·P0 | unit 详情 |
| GET | `/system/timers` | V | 骨架·P0 | 已发现 timer（含服务器时区与 UTC 偏移） |
| POST | `/system/units/{id}/actions` | O | 禁用·阶段3未授权 | 仅 `start/stop`，须 confirm_token；不能指定任意 unit 或总线 |

`rpcbind` 期望状态为已停止、已禁用；重新 active 或出现 `111/TCP`、`111/UDP` 监听进入安全 finding。

## 网络与安全（7.2）

| 方法 | 路径 | 权限 | 状态 | 说明 |
|---|---|---:|---|---|
| GET | `/network/listeners` | V | 骨架·P0 | IPv4/IPv6 本机监听 |
| GET | `/network/sites` | V | 骨架·P0 | Caddy 站点安全摘要（不回传完整配置/令牌） |
| GET | `/network/certificates` | V | 骨架·P0 | 证书状态与有效期（14 天警告、7 天严重） |
| GET | `/network/exposures` | V | 骨架·P0 | 五层公网暴露证据列表 |
| GET | `/network/exposures/{id}` | V | 骨架·P0 | 单项证据详情 |
| GET | `/security/findings` | V | 骨架·P0 | 风险记录（已知长期风险+新增异常） |
| GET | `/security/baselines` | V | 骨架·P0 | 端口批准基线 |
| GET | `/security/audit` | A | 骨架·P0 | 审计列表 |
| GET | `/security/audit/{id}` | A | 骨架·P0 | 审计详情 |
| GET | `/security/anchors` | A | 骨架·P0 | 本地链校验与远端锚定状态（分开显示） |
| POST | `/security/checks` | A | 禁用·P0未开放 | 固定检查；P0 不提供「立即探测」 |
| PUT | `/security/baselines/{id}` | A | 禁用·阶段3未授权 | 修改批准基线，须 confirm_token |
| PATCH | `/security/findings/{id}` | A | 禁用·P0未开放 | 改处置状态、不删事实；P0 不修改风险事实 |
| POST | `/security/freeze` | A | 禁用·P0未开放 | 冻结管理写动作；P0 不渲染该入口 |
| POST | `/security/unfreeze` | A | 禁用·阶段3未授权 | 须 confirm_token + 近期认证 |

「iptables INPUT 全放行、主要依靠 OCI 安全列表」固定在本页展示，不作总览常驻警告。证据缺失/过期/未验证一律显示未知；外部成功连接才显示「已验证公网可达」。

## 任务（7.2）

| 方法 | 路径 | 权限 | 状态 | 说明 |
|---|---|---:|---|---|
| GET | `/tasks` | V | 骨架·P0 | 已登记计划任务 |
| GET | `/tasks/{id}` | V | 骨架·P0 | 任务定义安全摘要 |
| GET | `/task-runs` | V | 骨架·P0 | 执行记录 |
| GET | `/task-runs/{id}` | V | 骨架·P0 | 执行详情 |
| POST | `/tasks/{id}/runs` | O | 禁用·阶段3未授权 | 仅按任务 ID 触发已登记任务，须 confirm_token，复用既有脚本与 flock |

执行状态：`queued / running / succeeded / failed / skipped_locked / unknown`；`skipped_locked` 为锁冲突跳过，不计失败。

## 设置与诊断（7.2）

| 方法 | 路径 | 权限 | 状态 | 说明 |
|---|---|---:|---|---|
| GET | `/settings` | A | 骨架·P0 | 控制台自身安全设置投影 |
| GET | `/settings/data-sources` | A | 骨架·P0 | 数据源状态与安全配置摘要（只读） |
| PATCH | `/settings` | A | 骨架·P0 | P0 仅控制台内部设置；开启管理能力需阶段3授权+确认 |
| POST | `/settings/capabilities/{id}/disable` | A | 骨架·P0 | 只允许关闭能力 |
| POST | `/settings/capabilities/{id}/enable` | A | 禁用·阶段3未授权 | 须 confirm_token，不得超过 agent 白名单 |
| GET | `/diagnostics` | A | 骨架·P0 | 脱敏诊断，不含秘密 |
| POST | `/confirmations` | O/A | 禁用·阶段3未授权 | 阶段3授权后生成操作确认 |

## 日志与 SSE（7.3）

日志无独立一级页面，只作详情页「日志」页签；无全局搜索、任意日志源/文件路径、原始日志批量下载接口。

| 方法 | 路径 | 权限 | 状态 | 说明 |
|---|---|---:|---|---|
| GET | `/logs/sources` | V | 骨架·P0 | 当前详情对象可访问的已登记日志源 |
| GET | `/logs` | V | 骨架·P0 | 单一已登记来源脱敏日志；默认最近 200 条，单次最多 1000 条 |
| GET | `/events/logs?source_id=...` | V | 骨架·P0 | 当前详情日志跟随流；仅已登记且可访问的 source ID |
| GET | `/events/state` | V | 骨架·P0 | 状态 SSE：`asset.updated`、`metric.updated`、`operation.updated`、`task.updated`、`finding.updated`、`capability.updated` |

日志规则：默认跨度 1 小时、最大 24 小时；关键词仅普通文本过滤，不支持任意正则；单条最大 16KiB 超出截断标注；服务端先脱敏、HTML 转义；客户端最多保留 5000 条或 5MiB；断流/游标过期/丢弃必须显式显示缺口；登录失效立即断流并清缓存。

SSE 约束：同源 HttpOnly Cookie 认证，URL 不带令牌；校验精确 Origin 或可信 Fetch Metadata；心跳 15s，45s 无消息视为断线；重连退避 1/2/4/8/16/30s（±20% 抖动）；`Last-Event-ID` 续传，游标不可恢复显式 reset 后重拉快照；每会话最多 2 条（状态+当前详情日志）；单连接缓冲上限 256KiB，慢消费者断开；会话吊销最迟 15s 内断流。

## 公共约定（7.1）

- P0 页面接口以 GET 为主；布局、登录、会话等控制台内部写入不属于服务器管理写操作。P0 不提供可用的 Docker/systemd/任务服务器写动作。
- 所有有副作用请求执行 CSRF 校验（SameSite Cookie + 自定义 CSRF 头 + 精确 Origin）。
- 普通 JSON 请求体最大 64KiB；管理动作（阶段3）统一返回 `202 + operation_id` 且必须带 `Idempotency-Key`；并发更新用 `revision` 或 `If-Match`。
- `/capabilities` 只返回能力交集；服务端独立授权，隐藏前端按钮不是权限控制。
- 不提供全局搜索、文件、上传、备份端点；不接受任意命令/shell、任意 Docker API 路径、任意 URL 探测、任意日志文件路径。
- 列表默认每页 25 条、可选 50/100，服务端分页上限 100；资产字段含 `observed_at`、`freshness`、`runtime_state`、`health_state`、`evidence_refs`、`error_code`，运行≠健康、监听≠公网可达。

## 错误与操作确认（7.4）

统一错误结构（不含堆栈、原始命令、Cookie、Authorization、凭据、内部敏感路径）：

```json
{
  "error": {
    "code": "TARGET_CHANGED",
    "message": "目标已变化，请重新查看并确认",
    "request_id": "req_...",
    "retryable": false,
    "details": {}
  }
}
```

| HTTP | code | 客户端处理 |
|---:|---|---|
| 400 | `INVALID_ARGUMENT` | 修正字段，不执行 |
| 401 | `AUTH_REQUIRED` / `SESSION_EXPIRED` | 重新登录 |
| 403 | `FORBIDDEN` / `TOTP_REQUIRED` / `CSRF_REJECTED` | 不自动重试 |
| 403 | `READ_ONLY` / `CAPABILITY_DISABLED` | 明确显示 P0 冻结或能力未授权 |
| 404 | `NOT_FOUND` | 越权资源同样 404，避免枚举 |
| 409 | `TARGET_CHANGED` / `VERSION_CONFLICT` | 刷新并重新确认 |
| 409 | `CONFIRM_USED` | 查询已有 operation，不重新执行 |
| 410 | `CONFIRM_EXPIRED` / `CURSOR_EXPIRED` | 重新确认或获取快照 |
| 413 | `BODY_TOO_LARGE` | 拒绝 |
| 423 | `LOCKED` | 任务已有执行，记 `skipped_locked` |
| 429 | `RATE_LIMITED` | 使用 `Retry-After` |
| 503 | `SOURCE_UNAVAILABLE` / `AGENT_UNAVAILABLE` / `AUDIT_UNAVAILABLE` | 只读降级；禁止服务器管理写操作 |
| 507 | `STORAGE_FULL` | 禁止控制台写入并显示告警 |

阶段3 confirm_token（P0 不实现）：服务端签名、一次消费，载荷绑定 `version, kid, jti, actor_id, session_id_hash, operation_id, action, target_id, params_sha256, target_generation, config_generation, audience, issued_at, expires_at`；`jti` ≥128bit 随机、HMAC-SHA256、默认 45s 最大 60s；参数/目标变化即失效；不进 URL/日志/SSE/审计正文；agent 独立事务先消费 `jti` 再建操作；同幂等键返回原 operation；冻结状态下未过期 token 也拒绝。它不是独立于已失陷 server 的安全边界，权限上界由 agent 本机白名单决定。
