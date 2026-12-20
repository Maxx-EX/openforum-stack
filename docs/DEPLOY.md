# 生产部署

## 组成

```
deploy/compose/base.yml        postgres + redis + minio + api + ai
deploy/compose/<edition>.yml   overlay：模块、资源上限、S3 profile
deploy/nginx/openforum.conf    TLS、HSTS、WebSocket 升级、HLS 代理
```

启动：

```bash
docker compose -f deploy/compose/base.yml -f deploy/compose/full.yml up -d --build
```

## 环境变量要点

| 变量 | 示例 | 说明 |
|---|---|---|
| `OF_APP_BASE_URL` | `https://forum.example.com` | 生成绝对链接、媒体签名、邮件 |
| `OF_DB_DRIVER` | `postgres` | 生产不要用 sqlite |
| `OF_DB_DSN` | `host=db user=of password=… dbname=openforum sslmode=disable` | 或分项配置 |
| `OF_REDIS_ADDR` | `redis:6379` | 会话、限流、在线状态 |
| `OF_STORAGE_DRIVER` | `local` / `s3` | S3 需 MinIO 或兼容服务 |
| `OF_MODULES_ENABLED` | 留空 = 清单默认 | 逗号分隔覆盖 |
| `OF_VIDEO_ENABLED` | `true` | 开启后需挂载 HLS 目录 |
| `OF_AI_BASE_URL` | `http://ai:8000` | AI 仅内网 |
| `OF_AI_API_KEY` | 随机串 | 与 AI 容器一致 |

## nginx

`deploy/nginx/openforum.conf` 已处理：

- 80 → 443 跳转，TLS 1.2/1.3，HSTS、CSP、`X-Content-Type-Options`
- `/assets/` 长缓存（带 hash 文件名）
- `/hls/` 关闭 buffering，切片 `Cache-Control: public, max-age=60`
- `/ws` 升级头与 3600s 读超时
- `/api/` 转发并透传 `X-Request-ID`

证书可用 certbot：

```bash
certbot --nginx -d forum.example.com --email acme@example.com --agree-tos
```

## 扩容

- API 无状态，可水平扩多副本；会话在 Redis，媒体在共享存储或 S3。
- WebSocket 需要粘性会话，或在前面加支持 `ip_hash`/一致性哈希的负载均衡。
- 转码是 CPU 密集任务，可单独起 worker 副本并共享 `video.hls_dir`。
- AI 服务可独立扩容；API 侧有超时与降级（AI 不可用时审核退化为敏感词匹配）。

## 监控

- `GET /api/v1/healthz` 返回 db/cache/storage/ai 四项延迟，可直接接探针。
- `GET /admin/system/stats` 提供进程内存、goroutine、请求量。
- 日志为 JSON（zerolog），字段含 `request_id`、`status`、`latency`。
