# 模块清单

| key | 提供的功能 | 依赖 |
|---|---|---|
| `auth` | 注册、登录、刷新、TOTP、会话管理 | — |
| `verification` | 邮箱/短信验证码 | auth |
| `oauth` | GitHub / Google / 微信登录与绑定 | auth |
| `profile` | 个人资料、头像、封面、隐私设置 | auth |
| `follow` | 关注、关注请求、黑名单 | profile |
| `forum` | 分类、帖子、置顶、精华、草稿 | profile |
| `comments` | 评论、楼中楼、点赞、置顶 | forum |
| `groups` | 私信与群聊（会话、成员、已读） | profile |
| `channels` | 频道、订阅、付费频道 | profile |
| `video` | 上传、转码、HLS 播放、清晰度 | forum |
| `ai_moderation` | 机器审核、敏感词、人工复核队列 | forum |
| `recommendation` | 热门、相似内容、个性化流 | forum |
| `search` | 全文搜索、联想、标签趋势 | forum |
| `certification` | 创作者认证申请与审核 | profile |
| `notifications` | 站内通知、邮件、Web Push | auth |
| `points` | 积分、签到、任务、徽章、排行榜 | auth |
| `membership` | 会员套餐、订单、支付 | auth |
| `marketplace` | 付费内容与交易扩展 | membership |
| `admin` | 后台、审核、报表、审计、插件 | auth |
| `system` | 设置、模块、安装、健康检查 | — |
| `pwa` | Web App Manifest、Service Worker 配合 | system |

关闭某模块后，对应路由返回 `40302`，前端导航自动隐藏入口（`/modules` 驱动）。
注意：会话模块的键是 `groups`，不是 `chat`。
