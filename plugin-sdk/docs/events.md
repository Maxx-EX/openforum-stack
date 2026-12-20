# 事件参考

| 事件 | 触发时机 | 负载关键字段 |
|---|---|---|
| `post.created` | 帖子发布（非草稿） | `id`、`public_id`、`author_id`、`title`、`category_id` |
| `post.updated` | 编辑已发布帖子 | 同上 + `changed` |
| `comment.created` | 评论或回复创建 | `id`、`post_id`、`author_id`、`parent_id` |
| `user.registered` | 注册成功 | `id`、`username`、`email_verified` |
| `user.followed` | 关注关系建立 | `follower_id`、`followee_id` |
| `order.paid` | 订单支付成功 | `order_no`、`user_id`、`amount_cents` |
| `certification.approved` | 认证通过 | `user_id`、`type` |

订阅方式：在 `plugin.json` 的 `events` 中声明；未声明的事件不会推送。

重试策略：失败后 30s、2min、10min 各重试一次，仍失败则记录并跳过；
连续 5 次投递失败自动禁用插件。

幂等：每个事件带 `event_id`（UUID），插件应按它去重。
