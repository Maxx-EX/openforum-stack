# OpenForum 1.3.0 — 直播与站点公告

这一版把社区从「发帖 + 讨论」推进到「有现场感的社区」：可以开直播间、预约开播提醒、边看边聊，还能在首页挂一条可关闭的站点公告。

## 直播（新模块 `live`）

设计取舍先说清楚：**平台不自建推流和转码**。自建 RTMP 入口 + 转码农场对一台社区服务器来说成本过高，而社区真正缺的是「人聚在哪、什么时候开、开了怎么通知、开了能不能聊」。所以：

- 主播用 OBS 推到自己熟悉的平台（B 站 / YouTube / Twitch / 抖音 / 快手），或者任意 CDN 播放页，把**可嵌入的播放器地址**填进直播间；
- OpenForum 负责直播间页面、预约提醒、开播通知、房间聊天、观看人数；
- 播放器只接受 `http(s)` 绝对地址，`javascript:` / `data:` 一律拒绝，iframe 带 `allow` 白名单与 `referrerpolicy="no-referrer"`，不会变成 XSS 入口。

接口：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/live` | 列表，直播中 → 即将开始 → 已结束排序 |
| GET | `/api/v1/live/:id` | 房间详情（登录后带 `reminded` / `can_manage`） |
| POST | `/api/v1/live` | 创建直播间（需 `post.create`，同一主播同时只能有一场在播） |
| PATCH | `/api/v1/live/:id` | 修改标题/简介/播放器/开播时间（主播或版主以上） |
| POST | `/api/v1/live/:id/start` | 开播：向所有预约者发 `live` 通知，跳转 `/live/:id` |
| POST | `/api/v1/live/:id/end` | 结束，房间转为只读 |
| POST/DELETE | `/api/v1/live/:id/reminder` | 预约 / 取消预约 |
| POST | `/api/v1/live/:id/join` | 观看计数（同账号 5 分钟内只计一次） |
| GET/POST | `/api/v1/live/:id/messages` | 房间聊天，开播后才可发言，2 秒限频，违禁词打码 |

模块开关：`modules.enabled` 增加 `live`，关掉后 `/live` 与前台导航一起消失。

## 站点公告

后台「站点身份」新增两个设置：

- `site.notice`：首页公告文字，留空不显示；
- `site.notice_url`：可选链接（支持站内相对路径）。

首页顶部显示一条细公告条，观众点 × 后本次会话不再出现（`sessionStorage` 记住，不写追踪）。

## 升级

- 数据：新增 `live_sessions`、`live_reminders`、`live_messages` 三张表，启动时自动迁移，无破坏性变更。
- 版本号：`1.3.0`。
