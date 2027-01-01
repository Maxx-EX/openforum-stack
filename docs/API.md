# API 约定

Base path：`/api/v1`。完整机器可读定义见仓库根 `openapi.yaml`。

## 响应信封

所有 JSON 响应统一为：

```json
{ "code": 0, "message": "success", "data": { }, "request_id": "…" }
```

- `code == 0` 表示成功；非 0 时 `data` 通常为 `null`。
- `request_id` 与响应头 `X-Request-ID` 一致，排查日志时用它。

## 错误码

| code | HTTP | 含义 |
|---|---|---|
| 40002 | 400 | 参数校验失败 |
| 40101 | 401 | 未登录 / token 缺失 |
| 40102 | 401 | token 过期（客户端应刷新后重放） |
| 40301 | 403 | 无权限 / 凭据错误 |
| 40302 | 403 | 该版本未启用此模块 |
| 40401 | 404 | 资源不存在 |
| 40901 | 409 | 冲突（重复安装、唯一键冲突） |
| 42901 | 429 | 触发限流 |
| 50302 | 503 | 依赖未配置（如未配 SMTP 却要求发信） |

## 订阅与个人书架

```
GET  /rss.xml                      # 最新 30 篇公开帖子，任何阅读器可订阅
GET  /sitemap.xml                  # 搜索引擎站点地图（首页/频道/标签/帖子/用户页）
GET  /me/favorites?page=1&page_size=12   # 我的收藏，按收藏时间倒序
GET  /me/drafts                        # 我的草稿，最近编辑在前
GET  /posts/{id}/related               # 同分类 / 同标签的推荐阅读，最多 4 条
```

- 通知列表每项额外返回 `url`，前端点击直接跳转到对应帖子/用户，不再需要自己拼路径。

## 认证

```
POST /auth/login   { "identifier": "admin", "password": "…", "totp_code": "…", "device_id": "…" }
→ data: { access_token, refresh_token, expires_in, user }
```

- 之后所有请求带 `Authorization: Bearer <access_token>`；设备标识带 `X-Device-ID`。
- access token 过期返回 40102，客户端调用 `POST /auth/refresh` 换新后重放原请求
  （前端 `src/api/http.ts` 已实现单次静默刷新）。
- 会话可在 `GET /auth/sessions` 查看，`DELETE /auth/sessions/:id` 单独下线。

## 分页

列表统一返回 `items` + `page`：

```json
{ "items": [ … ], "page": { "page": 1, "page_size": 20, "total": 42, "total_pages": 3, "has_more": true } }
```

## 主要资源

| 资源 | 端点 |
|---|---|
| 帖子 | `GET/POST /posts`、`GET/PATCH/DELETE /posts/:id`、`POST /posts/:id/{like,favorite,comments,pin,feature}` |
| 评论 | `GET /posts/:id/comments`、`POST /posts/:id/comments`、`POST/DELETE /comments/:id` |
| 用户 | `GET /users/:id`、`GET/PATCH /me/profile`、`POST /users/:id/follow`、`GET /users/suggested` |
| 会话 | `GET/POST /conversations`、`GET /conversations/:id/messages`、`POST /conversations/:id/messages` |
| 频道 | `GET/POST /channels`、`GET /channels/requirements`、`GET /channels/mine`、`PATCH /channels/:id`、`POST /channels/:id/subscribe` |
| 群聊 | `GET/POST /conversations`、`POST /conversations/group`、`GET/POST /conversations/:id/members`、`DELETE /conversations/:id/members/:uid` |
| 官方群发 | `POST /admin/official/broadcast`（写到每个成员的私信收件箱） |
| 标签偏好 | `GET /me/tag-preferences`、`POST /me/tag-preferences`（follow / mute） |
| 合集 | `GET/POST /collections`、`GET/PATCH/DELETE /collections/:id`、`POST/DELETE /collections/:id/items`、`PATCH /collections/:id/order` |
| 合集 RSS | `GET /collections/:slug/feed.xml` |
| 合集订阅 | `POST/DELETE /collections/:slug/subscribe`、`GET /me/collection-subscriptions` |
| Webhook | `GET/POST /me/webhooks`、`PATCH/DELETE /me/webhooks/:id`、`POST /me/webhooks/:id/test`、`GET /me/webhooks/:id/deliveries` |
| API 令牌 | `GET/POST /me/api-keys`、`DELETE /me/api-keys/:id`（请求头 `X-API-Key`） |
| 直播 | `GET/POST /live`、`GET /live/:id`、`POST /live/:id/{start,end,join,reminder,messages}` |
| 视频 | `POST /videos/upload`、`PUT /videos/upload/:upload_id/parts`、`POST …/complete`、`GET /videos/:id` |
| 通知 | `GET /notifications`、`GET /notifications/count`、`POST /notifications/read`、`PUT /notifications/prefs` |
| 积分 | `GET /points`、`POST /points/checkin`、`GET /points/leaderboard`、`POST /tasks/:code/claim` |
| 会员 | `GET /plans`、`POST /orders`、`POST /orders/:order_no/pay` |
| 认证 | `POST /certification`、`POST /certification/:id/materials` |
| 管理 | `/admin/{dashboard,users,moderation,reports,certifications,sensitive-words,audit,settings,plugins,system}` |

## WebSocket

`GET /ws?token=<access_token>`（也接受子协议 `bearer.<token>`，便于浏览器无法设置头时使用）。

客户端 → 服务端：

```json
{ "type": "message.send", "data": { "conversation_id": 12, "client_id": "c-1", "content": "hi" } }
{ "type": "read",     "data": { "conversation_id": 12, "message_id": 88 } }
{ "type": "typing",   "data": { "conversation_id": 12 } }
{ "type": "ping" }
```

服务端 → 客户端事件：`connected`、`ack`（带权威 id 与 `client_id`）、
`message`、`read`、`message_revoked`、`conversation_added`、`typing`、`pong`、`error`。

未读数与通知角标通过 `GET /notifications/count` 拉取，WS 只负责即时增量。

## 速率限制

登录、注册、验证码等敏感端点按 IP 限流（`security.rate_limit_rps` /
`rate_limit_burst`），超限返回 42901 并带 `Retry-After`。
