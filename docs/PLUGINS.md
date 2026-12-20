# 插件

插件是**服务端**扩展点：一段独立进程或二进制，通过 HTTP 回调与 OpenForum 交互。
不存在客户端插件，也没有原生 SDK 需要分发。

## 生命周期

```
POST /admin/plugins/install          { "name": "...", "url": "...", "manifest": {...} }
POST /admin/plugins/:id/permissions  { "permissions": ["post.read","notification.send"] }
POST /admin/plugins/:id/enable
POST /admin/plugins/:id/disable
DELETE /admin/plugins/:id
GET  /admin/plugins                  → [{ plugin, permissions }]
```

## 清单（plugin.json）

```json
{
  "name": "digest-bot",
  "version": "1.0.0",
  "entry": "https://bot.internal/hooks/openforum",
  "permissions": ["post.read", "notification.send"],
  "events": ["post.created", "comment.created"],
  "timeout_ms": 3000
}
```

## 权限

| 权限 | 能力 |
|---|---|
| `post.read` / `post.write` | 读取、创建内容 |
| `comment.read` | 读取评论 |
| `user.read` | 读取公开资料 |
| `notification.send` | 给指定用户发通知 |
| `webhook.receive` | 接收事件推送 |

未授予的权限在调用时返回 `40301`。插件调用带 `X-OpenForum-Signature`
（HMAC-SHA256，密钥在安装时生成），接收方必须校验。

## 示例

`plugin-sdk/examples/digest-bot` 是一个 40 行的 Python 服务：订阅
`post.created`，每天汇总热门帖并通过 `notification.send` 推送给订阅者。
运行：`python app.py`，然后把 `plugin.json` 的 `entry` 指向它。
