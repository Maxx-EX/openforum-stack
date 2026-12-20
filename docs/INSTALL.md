# 安装

## 一键脚本（推荐）

```bash
curl -fsSL https://get.openforum.example/install.sh -o install.sh
sudo bash install.sh
```

交互式选择版本、域名、管理员账号；脚本会检查 Docker/Compose、生成 `.env`
随机密钥、`docker compose up -d --build` 并轮询健康检查，最后打印访问地址。

非交互（CI/批量）：

```bash
sudo bash install.sh --edition pro --domain forum.example.com \
  --admin-user admin --admin-email admin@example.com --admin-pass 'S3cure!pass' \
  --email acme@example.com --non-interactive
```

只预览计划不执行：`bash install.sh --dry-run --skip-docker-check`。

## 手动（Docker Compose）

```bash
cp deploy/.env.example .env            # 填写域名、密钥、数据库口令
docker compose -f deploy/compose/base.yml -f deploy/compose/pro.yml up -d --build
docker compose exec api ./openforum migrate
```

首次打开站点会进入 `/install` 向导（4 步：站点信息 → 版本与模块 → 管理员 →
邮件），完成后向导自动关闭。

## 不用 Docker

```bash
# 后端
cd backend-go && go build -o ../bin/openforum-server ./cmd/server
# 前端
cd frontend && npm ci && npm run build
# AI
cd backend-python && python3 -m venv .venv && .venv/bin/pip install -r requirements.txt
```

设置环境变量后启动 `openforum-server`，把 `OF_HTTP_STATIC_DIR` 指向 `frontend/dist`。
本地开发可直接用 `deploy/dev/run-dev.sh`（SQLite + 内存缓存 + 本地磁盘，无需 Docker）。

## 依赖要求

| 项 | 最低 | 说明 |
|---|---|---|
| CPU / 内存 | 1 核 / 1 GB | lite；standard 建议 2 核 2 GB，pro 4 核 8 GB，full 8 核 16 GB |
| 磁盘 | 10 GB | 视频站点按码率另算 |
| Docker | 24+，Compose v2 | 使用官方安装方式 |
| 反向代理 | nginx 1.24+ | 需支持 WebSocket 与 HLS |
| ffmpeg | 6.0+ | 视频转码（镜像内已装） |

## 首次登录后

1. `/admin` 确认站点设置、开启 2FA。
2. 配置 SMTP（否则注册验证码只写日志）。
3. 上传站点图标与 favicon（`admin/settings`）。
4. 运行 `openforum push-keys` 开启浏览器 Web Push（安装向导已自动执行一次）。
