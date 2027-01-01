# OpenForum

[![CI](https://github.com/Maxx-EX/openforum-stack/actions/workflows/ci.yml/badge.svg)](https://github.com/Maxx-EX/openforum-stack/actions/workflows/ci.yml)

**开放 · 协作 · 共享**。开源自建社区平台：论坛、频道、视频、私信、会员与运营后台，一个二进制 + 一个浏览器前端。
**没有原生 App**——手机、平板、桌面统一通过响应式 Web / PWA 访问。

```
Go 1.23 + Gin + GORM   ──  REST / WebSocket / HLS  ──┐
Python 3.12 + FastAPI  ──  审核、摘要、推荐、搜索  ──┼──  PostgreSQL / Redis / MinIO
Vue 3 + TypeScript     ──  SPA + PWA (manifest/SW) ──┘
```

## 特性

- **内容**：分类、帖子、草稿、定时发布、置顶/精华、标签、评论楼中楼、点赞收藏。
- **社区**：关注、关注请求、黑名单、频道（含付费频道）、创作者认证。
- **频道门槛**：开频道需 **10 万粉丝**（`channel.create_min_followers`，站内员工可跳过），不够会在弹窗里显示进度和还差多少。
- **导航与私信**：主入口为「首页 / 频道 / 私信 / 群聊 / 我的」；官方账号的公告、审核结果都从 **私信** 的「官方」分组送达，后台可一键群发到全站收件箱。
- **群聊**：建群、拉人、设角色、退群，和私信共用一套会话与未读数。
- **帖子标签**：标签可点，进入 `/tag/:name` 看该标签下的全部帖子（最新/最热/最多赞）。
- **审核台**：`/moderation` 是独立的内容治理台（待审内容、举报、认证），不与管理后台混在一起；支持全选/批量通过/批量驳回，快捷键 `J/K` 切换、`A` 通过、`R` 驳回、`X` 勾选。
- **标签设置**：标签页可「关注」或「屏蔽」；屏蔽的标签会从推荐流和关注流里滤掉。
- **实时**：WebSocket 私信/群聊，已读回执、输入中、乐观消息对账。
- **Webhook**：事件订阅、HMAC 签名、后台投递记录与自动暂停。
- **合集 RSS**：每个合集一条 `feed.xml`，外部阅读器可直接追更。
- **合集订阅**：关注一个连载，新文章直接进通知。
- **合集**：把帖子按顺序编成专题/连载，支持重排、私密合集与作者自选。
- **API 令牌**：`X-API-Key` 签发与吊销，scope 受控，令牌永远进不了管理后台。
- **直播**：直播间 / 预约提醒 / 开播通知 / 房间聊天；视频流交给 OBS 或任意可嵌入播放器，平台不背转码成本。
- **站点公告**：后台一行设置，首页显示可关闭的公告条。
- **视频**：三段式断点续传、ffmpeg 转码、多码率 HLS、失败重试。
- **运营**：积分签到任务徽章、会员套餐与订单、举报审核、敏感词、审计哈希链。
- **AI**：机器审核（可降级为敏感词）、自动摘要与标签、相似推荐、语义搜索。
- **交付**：6 个版本清单（lite → enterprise）、一键安装/升级/备份/恢复/回滚、Docker Compose、离线安装。
- **PWA**：可安装、离线壳、Web Push（浏览器推送，不是原生推送）。
- **邮件**：验证码与通知邮件模板可在后台直接改（占位符、预览、单项恢复默认），保存即生效。
- **多语言**：中文 / English 双语界面，顶栏一键切换并对本机记忆；验证码邮件双语一份，不猜收件人语言。详见 [docs/I18N.md](docs/I18N.md)。
- **帖子优先的首页**：第一屏即信息流，紧凑站点头 + 分类/排序筛选 + 正文预览；新帖提示、滚动自动续页、筛选记忆，移动端悬浮发帖按钮。
- **书架与草稿箱**：收藏夹按收藏时间排序，草稿箱一键续写/发布；帖子底部「接着读」自动推荐同分类同标签内容。
- **订阅出口**：内置 `/rss.xml` 与 `/sitemap.xml`，社区内容可被阅读器和搜索引擎发现。
- **管理后台救急密钥**：安装时生成一次性服务器密钥，忘密码 / 发信不通时当密码登录；后台可重新生成或清除，命令行 `openforum admin-key --rotate`。详见 [docs/ADMIN-RECOVERY.md](docs/ADMIN-RECOVERY.md)。
- **第三方登录**：GitHub / Google / Gitee / 自定义 OAuth，后台填 Client ID / Secret 即时生效，登录页出现对应按钮。详见 [docs/OAUTH.md](docs/OAUTH.md)。

## 快速开始

```bash
# 本地跑起来（SQLite + 内存缓存，无需 Docker）
deploy/dev/run-dev.sh --with-ui
# → http://localhost:8080  安装向导 /install

# 生产
sudo bash installer/install.sh --edition pro --domain forum.example.com
```

## 目录

| 路径 | 内容 |
|---|---|
| `backend-go/` | API、WebSocket、CLI、转码、后台任务 |
| `backend-python/` | AI 服务（审核/摘要/推荐/搜索） |
| `frontend/` | Vue 3 SPA + PWA（`dist` 可由 Go 直接托管） |
| `editions/` | 六个版本清单 |
| `deploy/` | Compose、nginx、环境变量样例、本地开发脚本 |
| `installer/` | 安装、升级、备份、恢复、回滚脚本 |
| `docs/` | 架构、API、数据库、部署、安全等全部文档 |
| `tests/` | 端到端冒烟脚本 |
| `plugin-sdk/` | 插件示例（服务端扩展） |

## 文档

架构 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) ·
安装 [docs/INSTALL.md](docs/INSTALL.md) ·
API [docs/API.md](docs/API.md) ·
部署 [docs/DEPLOY.md](docs/DEPLOY.md) ·
版本 [docs/EDITIONS.md](docs/EDITIONS.md) ·
模块 [docs/MODULES.md](docs/MODULES.md) ·
安全 [docs/SECURITY.md](docs/SECURITY.md) ·
多语言 [docs/I18N.md](docs/I18N.md) ·
第三方登录 [docs/OAUTH.md](docs/OAUTH.md) ·
备份 [docs/BACKUP.md](docs/BACKUP.md) ·
排障 [docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md)

## 开发

```bash
make dev        # 起 API + AI + 前端 dev server
make test       # Go 测试 + Python pytest
make lint       # go vet + vue-tsc
make build      # 前端构建 + Go 二进制
```

## 许可

AGPL-3.0（见 [LICENSE](LICENSE)）。商用与二次分发需保留版权与来源声明；
修改后通过网络提供服务时，须向用户提供对应源码。
