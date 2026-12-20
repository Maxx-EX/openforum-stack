# OpenForum — 常用开发与构建命令
SHELL := /bin/bash
ROOT  := $(shell pwd)
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
EDITION ?= standard
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.edition=$(EDITION)

.PHONY: help dev stop build build-go build-web build-ai test test-go test-py lint fmt \
        install deps editions migrate smoke compose-up compose-down clean

help:
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "};{printf "  \033[36m%-14s\033[0m %s\n",$$1,$$2}'

dev: ## 本地起全套（SQLite，无需 Docker）
	API_PORT=$${API_PORT:-8080} deploy/dev/run-dev.sh --with-ui

stop: ## 停止本地服务
	deploy/dev/stop-dev.sh

deps: ## 安装依赖
	cd backend-go && go mod download
	cd frontend && npm ci
	cd backend-python && python3 -m venv .venv && .venv/bin/pip install -r requirements.txt

build: build-web build-go build-ai ## 全量构建

build-go: ## 编译 API 与 CLI
	cd backend-go && CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o $(ROOT)/bin/openforum-server ./cmd/server
	cd backend-go && CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o $(ROOT)/bin/openforum ./cmd/openforum

build-web: ## 构建前端
	cd frontend && npm run build

build-ai: ## 检查 AI 服务可导入
	cd backend-python && .venv/bin/python -c "import app.main"

test: test-go test-py ## 全部测试

test-go: ## Go 单元与集成测试
	cd backend-go && go test ./...

test-py: ## Python 测试
	cd backend-python && .venv/bin/python -m pytest -q

lint: ## 静态检查
	cd backend-go && go vet ./...
	cd frontend && npx vue-tsc --noEmit

fmt: ## 格式化
	cd backend-go && gofmt -w .
	cd frontend && npx prettier --write "src/**/*.{ts,vue}" 2>/dev/null || true

editions: ## 校验版本清单
	cd backend-go && go run ./cmd/openforum editions --dir ../editions

migrate: ## 应用 SQL 迁移
	cd backend-go && go run ./cmd/openforum migrate

smoke: ## 对运行中的实例做冒烟
	bash tests/smoke.sh $${BASE_URL:-http://localhost:8080}

compose-up: ## 生产编排启动
	docker compose -f deploy/compose/base.yml -f deploy/compose/$(EDITION).yml up -d --build

compose-down:
	docker compose -f deploy/compose/base.yml -f deploy/compose/$(EDITION).yml down

install: ## 一键安装
	sudo bash installer/install.sh --edition $(EDITION)

clean: ## 清理构建产物
	rm -rf bin frontend/dist backend-go/data-dev/.run
