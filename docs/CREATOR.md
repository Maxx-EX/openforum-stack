# 创作者

## 认证

```
POST /api/v1/certification                    { "type": "creator", "real_name": "...", "reason": "..." }
POST /api/v1/certification/:id/materials      上传证明材料（图片/PDF）
GET  /api/v1/certification                    我的申请与状态
GET  /api/v1/certification/materials/:id/url  材料临时访问链接（仅本人与审核员）
```

状态机：`pending → reviewing → approved | rejected`。驳回必须填写理由，可再次提交。
通过后账号获得认证徽章与更高上传配额。

## 频道

```
POST /api/v1/channels                    { "slug": "...", "name": "...", "description": "..." }
PATCH /api/v1/channels/:id               公告、规则、封面、是否付费
POST /api/v1/channels/:id/posts          在频道内发帖
POST /api/v1/channels/:id/subscribe      订阅（付费频道需先购买）
```

付费频道由 `membership` 模块提供：未订阅访问详情返回 `40301`，前端展示订阅卡片，
购买成功后订阅关系立即生效。

## 收益与结算

订单表记录 `price_cents`、平台抽成比例与创作者应收；`admin/orders` 可标记线下
已付。对接 Stripe 时由 webhook 驱动状态，幂等键为 `order_no`。

## 数据

创作中心展示：阅读、点赞、评论、涨粉、视频完播率（按 7/30/90 天）。
数据来自每日聚合任务，不是实时查询全表。
