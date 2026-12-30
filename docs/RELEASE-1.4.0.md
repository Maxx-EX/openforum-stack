# OpenForum 1.4.0 — 合集与 API 令牌

这一版把「内容组织」和「外部接入」两块补齐：作者能把帖子按顺序编成合集，脚本能拿一个受控的令牌调 API，而不是把登录密码塞进 CI。

## 合集（专题 / 连载）

模型：`collections` + `collection_items`（联合唯一索引，同一帖子不能重复收录）。

- 一个合集有标题、简介、封图、公开/私密、`slug`（中文标题自动退化为 `col-xxxxxxxx`，不产生空 slug）。
- 只有作者本人（或版主以上）能改；**只能收自己的已发布帖子**，防止拿别人文章拼合集。
- 顺序由 `position` 决定，支持整组重排；删除条目后自动压实序号。
- 详情页返回按顺序装饰好的 `PostView` 列表（作者、分类、标签、摘要都带），一次请求渲染完整。

接口：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/collections` | 公开合集列表（可按 `owner_id` 过滤；私密合集不出现） |
| GET | `/api/v1/collections/:id` | 详情，`:id` 传 slug；私密合集仅作者/版主可见 |
| POST | `/api/v1/collections` | 新建（需 `post.create`） |
| PATCH/DELETE | `/api/v1/collections/:id` | 改标题/简介/可见性 / 删除 |
| POST | `/api/v1/collections/:id/items` | 收录 `{post_id, note}` |
| DELETE | `/api/v1/collections/:id/items/:post_id` | 移出并压实顺序 |
| PATCH | `/api/v1/collections/:id/order` | `{post_ids:[...]}` 整组重排 |

前台：导航新增「合集」，列表页可直接新建；详情页作者可挑自己的帖子、上移/下移、移出、删合集。

## API 令牌

之前只有 `X-API-Key` 的校验中间件，没有签发入口。现在补齐整条链路：

- `GET /api/v1/me/api-keys` 列出自己的令牌（只回前缀，永不回明文）；
- `POST /api/v1/me/api-keys` 创建，明文只在创建响应里出现一次，服务端只存 SHA-256；
- `DELETE /api/v1/me/api-keys/:id` 吊销，立即生效；
- 每人最多 20 个活跃令牌，可设有效天数与 IP 白名单。

权限模型（重要）：

- 令牌**永远不超过账号自身权限**；
- 访问带权限门的接口时，令牌必须显式带 scope（`post.create`、`post.*`、`*`），空 scope 只能读；
- **令牌不能执行任何员工/管理操作**（`RequireRole` 直接拒绝），被偷也进不了后台；
- 每次调用累加 `call_count` 与 `last_used_at`，后台设置页可见。

设置页新增「API 令牌」标签：勾选权限、有效期、IP 白名单，创建后一键复制。

## 升级

- 新增 `collections`、`collection_items` 两张表，启动自动迁移；无破坏性变更。
- 版本号 `1.4.0`，包含 1.3.0 的直播与站点公告。
