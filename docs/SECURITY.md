# 安全

> 这份文件是**可核查的**清单：每条都对应仓库里的具体代码位置。管理员也可在「后台 → 设置 → 安全自检」看到同一份结论的实时版本（`GET /api/v1/admin/security/checklist`）。

最后更新：2026-12-27 · 适用版本：1.1.x

---

## 一、总览（六项风险）

| # | 风险项 | 状态 | 一句话说明 |
|---|--------|------|-----------|
| 1 | SQL 注入 | ✅ 已实施（建议换最小权限账号） | 全站参数化查询，零字符串拼接 SQL |
| 2 | XSS 输出编码 | ✅ 已实施 | 富文本入库前 bluemonday 白名单清洗，其余走 Vue 文本插值 |
| 3 | 账号登录防护 | ✅ 已实施 | IP 限速 + 失败 5 次强制人机验证 + 6 次锁定 + TOTP |
| 4 | 文件上传三重校验 | ✅ 已实施 | 大小限制 + 魔数嗅探 + 存储名/扩展名由嗅探结果决定 |
| 5 | 越权校验（IDOR） | ✅ 已实施并有回归测试 | service 层逐个资源判归属 |
| 6 | 安全头 / WAF / 依赖更新 | 🟡 部分 | 安全头已下发；WAF 属部署层；依赖扫描在 CI 中报告 |

图例：✅ 已实施 · 🟡 部分实施 · ⬜ 待办

---

## 二、密钥与配置

| 变量 | 用途 | 要求 |
|---|---|---|
| `OF_SECURITY_SECRET` | 加密验证码、签名媒体 URL、HMAC pepper、字段加密 | ≥ 32 字符随机串，生产必填 |
| `OF_JWT_PRIVATE_KEY_PEM` / `OF_JWT_KEY_DIR` | 签发 access/refresh token（RS256） | 生产必填，权限 600 |
| `OF_AI_API_KEY` | 调用 Python AI 服务 | 与 AI 侧一致 |
| `OF_PAYMENT_STRIPE_SECRET` / `…_WEBHOOK_SECRET` | 支付 | 仅 membership 模块需要 |

`installer/install.sh` 会用 `openssl rand` 自动生成并 `chmod 600 .env`。

---

## 三、逐项细节

### 1. SQL 注入

- 所有查询通过 GORM 或 `database/sql` 的位置占位符传参（`?` / `$1`），仓库内**没有任何**把用户输入拼进 SQL 的写法。
- `ORDER BY` 用 `clause.OrderBy{Columns: []clause.OrderByColumn{...}}` 构造，不拼接字符串。
- 系统设置的键名必须匹配 `^[a-z0-9][a-z0-9_.-]{0,95}$`（`internal/service/secret_guard.go`），引号、分号、注释符在入口即被拒绝。
- PostgreSQL 下每个事务 `set_config('app.current_user_id', ?, true)`，为行级安全策略（RLS）预留能力。

代码位置：`internal/store/*.go`、`internal/service/*.go`、`internal/service/secret_guard.go`

运维还需做：

- 给应用单独建库账号，只授予所需表的 `SELECT/INSERT/UPDATE/DELETE`，不要用 `postgres` 超级用户（安全自检会在检测到高权限账号时把该项标为「部分实施」）。
- 生产开启连接 TLS（`OF_DB_SSLMODE=require`）。

### 2. XSS 输出编码

- 帖子正文入库前经 `security.NewSanitizer()`：bluemonday `UGCPolicy` + 只允许 `http(s)/mailto` 链接 + 强制 `rel="noopener noreferrer"` + 去掉事件属性、`<script>`、`<iframe>`、`style`。
- 评论、昵称、频道简介、商品摘要、认证机构名等文本字段统一走 `Sanitizer.Text()`（去标签 + 压缩空白）。
- 前端只有一处 `v-html`（`PostView.vue`），绑定的是已清洗的 `content_html`；其余全部是 Vue 默认转义插值。
- API 响应带 `Content-Security-Policy: default-src 'none'`，页面响应带 `script-src 'self'`。

代码位置：`internal/security/security.go`、`internal/service/post.go`、`internal/service/comment.go`、`frontend/src/views/PostView.vue`

验证方式：发一条正文为 `<img src=x onerror=alert(1)><script>alert(1)</script>` 的帖子，接口返回的 `content_html` 里不含 `onerror` / `script`。

### 3. 账号登录防护

- `/auth/login`、`/auth/register`、`/auth/refresh` 走 `middleware.RateLimit`（Redis 可用时全局限流，否则单机令牌桶）。
- 同一「账号 + IP」连续失败 **5** 次后，下一次登录必须携带 `captcha_ticket`（原创人机验证，见 `docs/VERIFICATION.md`），否则返回 `40003 captcha_required`。
- 连续失败 **6** 次锁定 15 分钟（`login:fail:*` 计数）。
- 同一 IP 每 10 分钟最多 **30** 次失败：超出直接返回 `42901` 并带 `Retry-After`，挡住「换用户名继续撞库」的走量攻击（`login:ip:*` 计数，被人机验证拦下的尝试同样计数）。
- 错误信息统一 `invalid credentials`，不区分「用户不存在 / 密码错 / 被禁用」，避免账号枚举。
- 双因子：TOTP，`OF_SECURITY_ADMIN_REQUIRE_2FA=true` 时管理员强制；会话设备列表与单设备登出；登录历史（`LoginAttempt` / `SecurityEvent`）。
- 密码 Argon2id（`internal/auth`），哈希参数变更时自动重算；refresh token 轮换，检测旧 token 重放即吊销整条会话链。

代码位置：`internal/service/auth.go`、`internal/middleware/middleware.go`、`internal/service/captcha.go`

可调参数（系统设置）：

| 键 | 默认 | 说明 |
|----|------|------|
| `security.login_captcha_threshold` | 5 | 几次失败后强制人机验证 |
| `security.rate_limit_rps` / `burst` | 见 `config` | 认证接口限速 |

### 4. 文件上传三重校验

三重指 **大小 → 内容嗅探 → 存储命名**：

1. **大小**：`upload.max_size_mb`（默认 32MB），认证材料 10MB，请求体另有 `BodyLimit`。
2. **内容嗅探**：取前 512 字节做 `http.DetectContentType` + 危险标记扫描。声明 MIME 必须与真实内容一致；`<svg`、`<html`、`<?php`、`<script`、`#!`、ELF、PE(`MZ`) 一律拒收；`text/xml`、`text/html` 直接拒收（要传文档请用 PDF）。
3. **存储命名**：文件名完全由服务端生成（`kind/YYYY/MM/<public-id><sniffed-ext>`），客户端文件名与扩展名不参与路径。

其它约束：

- 只接受 `jpeg/png/gif/webp`（图片）、`pdf/zip/csv/txt/json` 与 Office 文档（文件）。
- 认证材料只接受 `jpeg/png/webp/pdf`，存 `private/cert/`，只能通过 5–15 分钟签名 URL 读取，每次读取写 `material_access_logs`。
- 上传目录不在 SPA 静态目录内，静态响应带 `X-Content-Type-Options: nosniff`。

代码位置：`internal/service/upload_guard.go`、`internal/service/media_upload.go`、`internal/service/certification.go`

回归测试：`TestUploadRejectsDisguisedPayload`（HTML 伪装成 .jpg 必须 40002；真实 PNG 即使命名 `.exe` 也按 `.png` 存储）。

### 5. 越权校验（IDOR）

- 路由集中在一个文件声明 RBAC（`internal/router/router.go`），`/admin/*` 整组叠加 `RequireRole(moderator)`，敏感项再叠加细粒度权限（`admin.settings`、`certification.review`、`admin.audit`…）。
- service 层对每个资源再判归属，不依赖前端：

| 资源 | 规则 |
|------|------|
| 帖子 | 作者或版主 |
| 评论删除 | 评论作者、帖子作者或版主 |
| 评论置顶 | **帖子作者或版主**（本次审计修复：原先任意登录用户可置顶他人帖子下的评论） |
| 频道 | 频道所有者或管理员 |
| 视频 | 作者或版主 |
| 商品 | 卖家或管理员 |
| 会话 / 消息 | 必须是会话成员；撤回仅限本人或群管理 |
| 认证材料 | 本人或工作人员，且写访问审计 |
| 关注申请 | `WHERE id = ? AND target_id = ?` 双重条件 |

回归测试：`TestPinCommentRequiresPostAuthor`，以及 marketplace / router 测试中的跨账号用例。

### 6. 安全响应头 / WAF / 依赖

已下发的响应头：

| 头 | 值 |
|----|----|
| `Content-Security-Policy` | 页面 `default-src 'self'; img-src 'self' data: blob: https:; … frame-ancestors 'none'`；API `default-src 'none'; frame-ancestors 'none'` |
| `Strict-Transport-Security` | 非 dev 环境 `max-age=31536000; includeSubDomains` |
| `X-Frame-Options` | `DENY` |
| `X-Content-Type-Options` | `nosniff` |
| `Referrer-Policy` | `strict-origin-when-cross-origin` |
| `Permissions-Policy` | `geolocation=(self), microphone=(), camera=()` |
| `Cross-Origin-Opener-Policy` | `same-origin` |
| `Cross-Origin-Resource-Policy` | `same-site` |
| `X-Permitted-Cross-Domain-Policies` | `none` |
| `X-DNS-Prefetch-Control` | `off` |

错误信息不泄露：

- panic 被 `Recover` 捕获，只回 `internal server error` + `request_id`。
- 未分类的内部错误不再回显 `err.Error()`（曾经会带表名 / 路径），改为写日志 + 通用文案。
- 管理端设置接口对 `password/secret/api_key` 类键只返回掩码 + `configured` 标记。
- 管理端用户列表默认脱敏邮箱（`ab***@example.com`）；要明文需 `?reveal=1` 且调用者是 `admin`，并写审计 `admin.users.reveal`。

WAF：本仓库不内置。生产建议前面挂 CDN/WAF，并把 `/api/v1/auth/*`、`/api/v1/verification/send` 设为挑战重点。

依赖更新：CI 增加 `govulncheck` 与 `npm audit` 报告步骤（不阻塞构建，结论在 Actions 摘要里）。

### 其它已有防线

- CSRF：双提交 cookie（`OF_SECURITY_CSRF_ENABLED`），Bearer 客户端不受影响。
- 审计：管理员操作写入哈希链日志，`GET /admin/audit/verify` 可校验完整性。
- 媒体：签名 URL，过期失效。
- 登录/注册/发码接口按 IP 限速，发码另有单 IP 10 分钟 10 次上限。

---

## 四、认证体系（28 种，含实名）

`GET /api/v1/certification/types` 返回完整目录。要点：

- **四类**：个人（5）、职业资质（7）、机构（8）、平台角色（8），共 28 种。
- **声明式要求**：每种类型声明 `requires`（`real_name`/`id_number`/`org_name`/`license`/`contact`/`link`/`domain`/`material`/`consent`），提交时逐条校验，不满足直接 40002，脏数据不进审核队列。
- **实名通道三选一**（设置 `certification.realname.provider`）：

| 值 | 行为 | 适用 |
|----|------|------|
| `local`（默认） | 离线校验：18 位校验位 + 出生日期 + 地区码前缀，不联网 | 自托管、不向第三方传证件 |
| `manual` | 只入库，标记「待人工核验」，绝不自动通过 | 小社区人工审核 |
| `http` | POST 到自建网关，HMAC-SHA256 签名，SSRF 防护，8 秒超时 | 已接商业实名服务的部署 |

- **敏感字段**：身份证号 AES-256-GCM 加密存储，响应里只有 `id_masked`（`5101**********1234`）与 `real_name_masked`（`张*`）；明文只在提交函数内存中出现。
- **审核**：`POST /admin/certifications/:id`，通过后按目录 `Badge` 授予独立徽章（如 `verified.doctor`），`user_profiles.verified_type` 同步，到期由调度器自动降级。

---

## 四点五、图片水印（溯源）

- 水印烧进像素而非前端叠加，另存/截图/第三方抓取都会带走，可作为搬运溯源的辅助证据。
- 署名可选作者名或站点码 `OF-XXXXXXXX`（由 `public_id` 派生，改昵称不变、不可猜），避免只靠昵称导致改名后无法对应。
- 头像/背景默认 `watermark=off`，这两处会被裁切，打上去没有意义。
- 渲染走 `internal/watermark`，全程在服务端完成，客户端无法绕过；上传接口的 `watermark` 字段只能选择三档，不接受任意文案，避免被当成注入点。
- 细节与字体兜底见 [WATERMARK.md](WATERMARK.md)。

---

## 五、已知未做 / 后续计划

1. 数据库账号最小权限：需运维部署时配置（面板会提示）。
2. WAF / DDoS：部署层能力，仓库不内置。
3. CSP 目前允许 `unsafe-inline`（Vite 注入样式）；计划引入 nonce 后收紧 `style-src`。
4. 依赖漏洞修复：`govulncheck` / `npm audit` 目前只报告，未设阈值卡门禁。
5. 管理端敏感操作二次确认（重新输入密码）待做。
6. 审计日志导出与 SIEM 对接待做。

---

## 六、部署清单

1. 强制 HTTPS，HSTS 至少一年；`deploy/nginx/openforum.conf` 已给出配置。
2. 数据库、Redis、MinIO 不暴露公网，只允许 API 容器访问。
3. `/api/v1/install` 在安装完成后自动关闭（锁文件存在即拒绝）。
4. 定期 `installer/backup.sh`，备份离线保存并验证 `restore.sh`。
5. 反向代理层限制请求体大小与超时，与 `http.max_body_bytes` 保持一致。
6. 给应用创建最小权限数据库账号（见第 1 节）。

---

## 七、如何自查

```bash
# 1. 后端测试（含越权、上传、人机验证、密钥掩码回归）
cd backend-go && go test ./...

# 2. 端到端冒烟（含验证码头、认证目录与安全响应头）
bash tests/smoke.sh http://localhost:18096

# 3. 管理端实时基线（需要 admin token）
curl -s localhost:18096/api/v1/admin/security/checklist \
  -H "Authorization: Bearer $TOKEN" | jq '.data.checks[] | {title, status}'

# 4. 依赖扫描
cd backend-go && govulncheck ./...
cd frontend && npm audit --omit=dev
```

---

## 漏洞上报

请勿在公开 issue 中披露细节；使用仓库 Security 页面私密上报，48 小时内回复。
