# 架构

OpenForum 的边界只有两个后端进程和一个浏览器前端。没有原生客户端，也没有
Electron/Tauri 外壳：手机、平板、桌面都通过同一个响应式 Web/PWA 访问同一套
REST + WebSocket 接口。

```
浏览器 (Vue 3 SPA + PWA)  ──HTTP/JSON──►  Go API (Gin)  ──►  PostgreSQL
        │                        │              │           Redis
        └──── WebSocket ─────────┘              ├──►  本地磁盘 / MinIO
                                                 └──►  Python AI (FastAPI)
```

## 进程

| 进程 | 入口 | 职责 |
|---|---|---|
| `openforum-server` | `backend-go/cmd/server` | REST API、WebSocket、HLS 出流、静态站/PWA、后台任务（转码、定时发布、通知投递） |
| `openforum`（CLI） | `backend-go/cmd/openforum` | 无人值守安装、迁移、环境检查、管理员恢复、VAPID 生成、版本清单校验 |
| `openforum-ai` | `backend-python/app` | 内容审核、摘要、标签、向量推荐、语义搜索；仅内网可达 |
| 前端构建 | `frontend/` | 产出 `dist`，可由 Go 直接托管，也可交给 nginx/CDN |

## Go 后端分层

```
router       单文件集中注册所有路由 + 权限矩阵 + 模块开关
handler      HTTP 编解码、参数绑定、错误映射
service      业务规则（post/channel/video/chat/admin/install/payment/...）
store        GORM + 连接池 + 迁移；cache（redis / 内存）
middleware   RequestID、Recover、日志、安全头、CORS、BodyLimit、CSRF、
             限流、鉴权（必需/可选）、RequirePermission、RequireRole、ModuleGate
ws           WebSocket Hub：会话房间、在线状态、ack 对账
```

service 层不依赖 gin，所有方法接收 `context.Context`，因此可以直接在 CLI 和
测试里调用——`internal/router/router_test.go` 就是这样跑完整安装与发帖流程的。

## 模块开关

每个功能键（`forum`、`video`、`chat`→`groups`、`points`…）都可在
`config.AllModules` 中找到。edition 清单决定开哪些，`middleware.ModuleGate`
在每次请求时求值，所以切换 edition 无需改代码。

## 实时通道

WebSocket 只用于需要即时性的场景：私信、已读回执、输入中、通知角标。
历史消息仍走 REST 分页，客户端以服务端返回的权威 `id` 对账乐观消息。
浏览器关掉页面后由 Web Push 兜底（见 `docs/PWA.md`）。

## 数据一致性

- 所有写操作在 service 层完成校验与审计，handler 不直接碰数据库。
- 订单创建走 `Idempotency` 中间件，重复请求返回同一结果。
- 视频上传是「init → parts → complete」三段式，断点续传；转码完成后才发布。
- 审计日志哈希链（`audit/verify` 可校验），管理员操作不可静默篡改。
