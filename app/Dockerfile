# 甲骨文个人云控制中心 —— 多阶段构建
# 前端 web/（package.json 在 web/）+ 后端 backend/（go.mod 在 backend/）
# 最终镜像：alpine 非 root 运行，静态资源由后端同源分发，数据卷 /data。
# 本文件仅供本地构建验证；部署到服务器、监听与 Caddy 变更均需独立授权（阶段3未授权）。

# ---------- 1. 前端构建 ----------
FROM node:22-alpine AS web-build
WORKDIR /src/web
# 先拷依赖清单利用层缓存；要求 web/package-lock.json 存在（npm ci 需要）
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build
# 产物：/src/web/dist

# ---------- 2. 后端构建 ----------
FROM golang:1.23-alpine AS backend-build
RUN apk add --no-cache git
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum* ./
RUN go mod download
COPY backend/ ./
# 入口优先 ./cmd/server，不存在时回退到 backend 根包；不用 || 掩盖真实编译错误
RUN if [ -d ./cmd/server ]; then PKG=./cmd/server; else PKG=.; fi \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/control-center "$PKG"

# ---------- 3. 运行镜像 ----------
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S app \
    && adduser -S -G app -h /app app \
    && mkdir -p /app/static /data \
    && chown -R app:app /app /data
WORKDIR /app
COPY --from=backend-build --chown=app:app /out/control-center /app/control-center
COPY --from=web-build --chown=app:app /src/web/dist/ /app/static/

# STATIC_DIR 指向前端 dist（镜像内 /app/static）；DATA_DIR 为 SQLite 等控制台内部数据
ENV STATIC_DIR=/app/static \
    DATA_DIR=/data \
    LISTEN_ADDR=:18090 \
    TZ=Asia/Shanghai

VOLUME ["/data"]
# 18090 为拟用回环端口（DESIGN 端口基线），非已部署事实；宿主机侧只绑 127.0.0.1，见 docker-compose.yml
EXPOSE 18090
USER app:app

# 探活端点：GET /api/v1/bootstrap/status（DESIGN 7.2，无需登录、只返回初始化是否已关闭）
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
    CMD wget -q -O /dev/null http://127.0.0.1:18090/api/v1/bootstrap/status || exit 1

ENTRYPOINT ["/app/control-center"]
