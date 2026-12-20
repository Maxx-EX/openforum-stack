# 安全

## 密钥与配置

| 变量 | 用途 | 要求 |
|---|---|---|
| `OF_SECURITY_SECRET` | 加密验证码、签名媒体 URL、HMAC pepper | ≥ 32 字符随机串，生产必填 |
| `OF_JWT_PRIVATE_KEY_PEM` / `OF_JWT_KEY_DIR` | 签发 access/refresh token（RS256） | 生产必填，权限 600 |
| `OF_AI_API_KEY` | 调用 Python AI 服务 | 与 AI 侧一致 |
| `OF_PAYMENT_STRIPE_SECRET` / `…_WEBHOOK_SECRET` | 支付 | 仅 membership 模块需要 |

`installer/install.sh` 会用 `openssl rand` 自动生成并 `chmod 600 .env`。

## 已实现的防线

- 密码：Argon2id，强度校验，登录失败计数 + 指数退避。
- 双因子：TOTP，`OF_SECURITY_ADMIN_REQUIRE_2FA=true` 时管理员强制。
- 会话：refresh token 轮换，检测到旧 token 重放即吊销整条会话链。
- 内容：`bluemonday` 白名单清洗 HTML，正文另存纯文本供搜索与审核。
- 上传：MIME 嗅探 + 大小上限 + SHA256 去重；媒体 URL 带签名，过期失效。
- CSRF：双提交 cookie（`OF_SECURITY_CSRF_ENABLED`），API 客户端可关闭。
- 限流：按 IP 的令牌桶，敏感端点单独收紧。
- 响应头：HSTS、CSP、X-Frame-Options、Referrer-Policy、Permissions-Policy。
- 审计：管理员操作写入哈希链日志，`GET /admin/audit/verify` 可校验完整性。
- 权限：RBAC + `RequirePermission`，每个后台路由显式声明所需权限。

## 部署清单

1. 强制 HTTPS，HSTS 至少一年；`deploy/nginx/openforum.conf` 已给出配置。
2. 数据库、Redis、MinIO 不暴露到公网，只允许 API 容器访问。
3. `/api/v1/install` 在安装完成后自动关闭（锁文件存在即拒绝）。
4. 定期 `installer/backup.sh`，备份文件离线保存并验证 `restore.sh`。
5. 反向代理层限制请求体大小与超时，与应用层 `http.max_body_bytes` 保持一致。

## 漏洞上报

请勿在公开 issue 中披露细节；使用仓库 Security 页面私密上报，48 小时内回复。
