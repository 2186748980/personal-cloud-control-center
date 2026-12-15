# 安全收尾第一批审计：rpcbind 111 + Beszel 公网访问

日期：2026-12-15 19:44 CST。全程只读：未读/输出秘密，未改配置，未重启服务，未改防火墙。

## 一、rpcbind 111

### 证据
- 本机监听：TCP/UDP 111 均绑 `0.0.0.0` 和 `[::]`（全接口）。
- `rpcinfo -p 127.0.0.1`：只有 portmapper 本身（100000 v2/v3/v4），无 NFS、无其他 RPC 程序注册。
- NFS：nfs-server/nfs-kernel-server 未安装，`/etc/exports` 不存在，fstab/mount 无 NFS。仅装了 nfs-common 客户端包。
- 依赖：`systemctl list-dependencies --reverse rpcbind` 只有 multi-user.target，无业务服务依赖它。
- UFW：未安装。本机 iptables INPUT 有一条全协议 ACCEPT（第 12 条），其后 REJECT 不可达——本机防火墙实际不设防，OCI 安全列表是唯一闸门。ip6tables INPUT 策略 ACCEPT 且无规则。DOCKER-USER 链为空。
- 公网实测（check-host.net 三节点）：111、18082、8090、8082、5244 均 closed/timeout，443 OPEN。即 OCI 安全列表当前挡住了 111，公网打不进来。
- OCI 安全列表/NSG 本身未直接读取（无只读通道核对规则清单），结论由公网探测反推。

### 分类
- 已确认问题：rpcbind 全接口监听且无任何业务需要它；本机 iptables 有全放行规则，防线只剩 OCI 一层。
- 潜在风险：哪天 OCI 安全列表误开全端口（比如临时排查放行 0.0.0.0/0），111 立刻公网暴露，portmapper 可被用于反射放大和 RPC 服务枚举。IPv6 同理。
- 正常设计：OCI 层当前确实挡住了，现状不可利用。

### 最小影响整改（待授权）
1. `systemctl disable --now rpcbind.service rpcbind.socket`（无依赖，零业务影响）。
2. 可选：卸载 rpcbind + nfs-common，或保留包只停服务。
3. 回滚：`systemctl enable --now rpcbind.socket rpcbind.service`，秒级恢复。
4. iptables 全放行规则建议单独一批处理（涉及全部端口基线，与控制中心阶段 3 前置「端口基线统一」合并做），本批不动。

## 二、Beszel 公网访问

### 证据
- 入口：`https://beszel.wanfeng2026.dpdns.org` 公网可达（200），Caddy 反代 `127.0.0.1:8090`，Hub 与 Agent 均只绑回环（8090/45876），公网直连 8090 实测不通。
- Caddy 站点块只有 reverse_proxy，无 basic_auth、无 IP 白名单、无限速。
- 认证：邮箱+密码，OAuth2 关，MFA 关，OTP 关（`/api/collections/users/auth-methods` 匿名可读，属 PocketBase 正常设计）。
- 匿名接口：`/api/health` 200（正常）；`/api/collections/users/records` 匿名返回空列表（无数据泄露）；`/api/settings` 401。
- 注册策略：未实际尝试注册（避免污染账号库）；Beszel 首个管理员创建后默认关闭自助注册，此项标为未实测验证。
- TLS：TLS 1.3，Caddy 自动证书。安全头齐全（nosniff、SAMEORIGIN、COOP）。
- 暴力破解防护：Caddy 层无限速；PocketBase 登录限速未实测（未做失败登录尝试，避免触发锁定）。登录页完全暴露在公网，唯一防线是管理员密码强度。
- Agent 挂 docker.sock 只读，Hub 被攻破的影响面是监控数据与系统信息泄露，Agent 侧另有公钥认证。

### 分类
- 已确认问题：登录入口公网裸奔，无第二层认证、无限速、MFA 未开。
- 潜在风险：弱密码或撞库可直接进监控后台，看全机指标与容器清单，为进一步攻击提供情报。
- 正常设计：回环绑定、TLS、安全头、匿名接口无数据泄露，都合格。

### 最小影响整改（待授权，任选其一）
1. Caddy 加 basic_auth（双层密码）：改动小，回滚删两行 reload。你每次打开多输一次，浏览器可记住。
2. 只开 Beszel 自带 MFA（TOTP）：不动网络层，登录多一步验证码。
3. 两者都做：最稳。
4. 回滚：basic_auth 删配置 reload；MFA 在设置里关。均不影响数据。

## 等待授权
- A：停用 rpcbind（+可选卸载）。
- B：Beszel 加 basic_auth / 开 MFA / 都做。
- C：iptables 全放行规则与端口基线，留到阶段 3 前置一起做。
