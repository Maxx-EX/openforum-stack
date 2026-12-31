# OpenForum 1.5.0 — 合集反查与 Webhook 控制台

## 帖子会告诉你它属于哪个合集

帖子详情（以及列表卡）新增 `collections` 字段：

```json
"collections": [{"id": 3, "slug": "openforum", "title": "OpenForum 版本笔记", "position": 2, "post_count": 5}]
```

- 一次 JOIN 批量解析，列表页 12 条帖子也只多一条查询，不产生 N+1；
- 私密合集只在作者本人（或版主）眼里出现；
- 前台在标题下方渲染「收录于《某合集》第 N 篇」，点进去直接回到合集。

## Webhook 有了签发入口和投递记录

`webhooks` / `webhook_deliveries` 两张表早就存在，事件分发也一直在跑（`post.published`、`comment.created`、`user.registered` 等），但一直没有对外入口。这版补齐：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/me/webhooks` | 我的订阅 + 可订阅事件目录 |
| POST | `/api/v1/me/webhooks` | 创建，响应里**一次性**返回签名密钥 |
| PATCH | `/api/v1/me/webhooks/:id` | 改地址 / 事件 / 启停 |
| DELETE | `/api/v1/me/webhooks/:id` | 删除（连带投递记录） |
| POST | `/api/v1/me/webhooks/:id/test` | 立即发一条 `ping`，当场验证连通性 |
| GET | `/api/v1/me/webhooks/:id/deliveries` | 最近 30 次投递（状态、次数、错误原文） |

事件目录新增直播：`live.started`、`live.ended`，开播/下播都会投递，附带 `live_id`、`host_id`、`title`、`url`。

安全与工程细节：

- 签名：`X-OpenForum-Signature: sha256=<hex>`，对**原始 body** 做 HMAC-SHA256，密钥创建时只出现一次；
- SSRF：非 dev 环境走 `security.ValidateOutboundURL`，拒绝 localhost、`.local`、私网/回环/链路本地地址；dev 环境允许本地接收端，方便自测；
- 投递是后台 goroutine，三次退避重试（0s / 1s / 4s），成功清零 `fail_count`，连续失败 20 次自动暂停订阅；
- 设置页新增「Webhook」标签：勾事件、发测试、看投递记录、暂停/启用、删除。

## 升级

- 无新表、无字段破坏性变更；`collections` 反查是查询层能力。
- 版本号 `1.5.0`，包含 1.4.0 的合集与 API 令牌、1.3.0 的直播与公告。
