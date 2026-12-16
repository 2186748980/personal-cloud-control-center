# 甲骨文个人云控制中心 —— 常用目标（后端 backend/，前端 web/）
.PHONY: help build build-web build-backend test run dev docker docker-up docker-down clean

help:
	@printf '%s\n' \
		'build        构建前端(web/dist)与后端二进制' \
		'test         后端 go test + 前端测试(若有)' \
		'run          本地启动后端(先 cp .env.example .env 并改占位符)' \
		'dev          本地启动前端开发服务器(npm run dev)' \
		'docker       构建 Docker 镜像' \
		'docker-up    Compose 构建并后台启动(只绑 127.0.0.1:18090)' \
		'docker-down  停止 Compose 服务(不删数据卷)' \
		'clean        清理前端构建产物与后端二进制'

build: build-web build-backend

build-web:
	cd web && npm ci && npm run build

build-backend:
	cd backend && go mod download && \
	if [ -d ./cmd/server ]; then PKG=./cmd/server; else PKG=.; fi && \
	CGO_ENABLED=0 go build -trimpath -o bin/control-center $$PKG

test:
	cd backend && go test ./...
	cd web && npm ci && npm test --if-present

# 后端入口优先 backend/cmd/server，不存在时回退 backend 根包
run:
	cd backend && \
	if [ -d ./cmd/server ]; then PKG=./cmd/server; else PKG=.; fi && \
	go run $$PKG

dev:
	cd web && npm ci && npm run dev

docker:
	docker compose build control-center

docker-up:
	docker compose up --build -d

docker-down:
	docker compose down

clean:
	rm -rf web/dist backend/bin
