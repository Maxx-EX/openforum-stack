# 排障

先看三处：`docker compose logs api --tail=200`、`GET /api/v1/healthz`、
浏览器控制台（含 Service Worker 报错）。

## 启动失败

| 现象 | 原因 | 处理 |
|---|---|---|
| `OF_SECURITY_SECRET is required in production` | 生产环境未设密钥 | 在 `.env` 填 ≥32 字符随机串 |
| `jwt key material is required` | 未生成 RS256 密钥 | `OF_JWT_KEY_DIR` 指向可写目录，首次启动自动生成 |
| 容器不断重启 | 数据库未就绪 | 等 `db` healthcheck 通过；看 `depends_on` 条件 |
| `bind: address already in use` | 端口被占 | 改 `OF_HTTP_ADDR` 或释放 8080 |

## 登录与权限

- **40102 反复出现**：客户端时钟偏差过大，或 refresh token 已被轮换（多标签同时刷新）。前端已串行化刷新。
- **40301 无权限**：确认角色与权限（`/admin/users` 查看），插件调用还需显式授权。
- **40302 模块未启用**：当前 edition 未包含该模块，见 `GET /api/v1/modules`。
- **管理员被锁**：`openforum reset-password --user admin --password '…'`。

## 内容与上传

- 发帖返回 40002「content is required」：字段名是 `content_html`，不是 `content`。
- 图片 403：媒体 URL 签名过期，重新获取而不是缓存旧链接。
- 上传卡住：检查反向代理 `client_max_body_size` 与超时是否小于应用上限。

## 视频

- 一直「转码中」：看 `admin/system/transcode`，多为 ffmpeg 缺失或磁盘满。
- 播放 404：`video.hls_dir` 未挂载到 API 容器，或 `/hls` 反代路径错误。
- Safari 黑屏：确认切片是 HLS（fMP4 需 `hls.js` 1.5+），并允许 `Range` 请求。

## 实时与推送

- WebSocket 连不上：反代缺 `Upgrade`/`Connection` 头，或 60s 超时被断开（应 ≥3600s）。
- 收不到推送：iOS 必须「添加到主屏幕」；检查 `GET /api/v1/push/key` 的 `enabled`；
  浏览器权限被拒后需在站点设置里手动恢复。
- 推送 410：订阅已失效，系统自动清理，用户重新开启即可。

## 性能

- 列表慢：确认 `posts(status, published_at)`、`comments(post_id)` 索引存在；PG 可加 `pg_trgm`。
- 内存持续上涨：看 `/admin/system/stats` 的 goroutine 数，异常增长多为 WS 连接未释放。
- 磁盘涨得快：日志未轮转（compose 已限制 10 MB × 3），或 HLS 旧切片未清理。

## 收集诊断包

```bash
bash installer/backup.sh --diagnostics   # 含配置(脱敏)、日志、健康快照
```
