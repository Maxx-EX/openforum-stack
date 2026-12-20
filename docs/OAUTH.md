# 第三方登录

支持 GitHub、Google、微信（开放平台）与通用 OIDC。开关由 `oauth` 模块与
`OF_OAUTH_ENABLED` 共同决定。

## 配置

```bash
OF_OAUTH_ENABLED=true
OF_OAUTH_CALLBACK_URL=https://forum.example.com/api/v1/oauth/{provider}/callback
OF_OAUTH_GITHUB_CLIENT_ID=…
OF_OAUTH_GITHUB_CLIENT_SECRET=…
OF_OAUTH_GOOGLE_CLIENT_ID=…
OF_OAUTH_GOOGLE_CLIENT_SECRET=…
```

在服务商后台登记的回调地址必须与上面完全一致（含协议与结尾斜杠）。

## 流程

```
GET  /api/v1/oauth/providers              → 已启用的提供方
GET  /api/v1/oauth/:provider/start        → 302 到服务商，携带 state（10 分钟有效）
GET  /api/v1/oauth/:provider/callback     → 校验 state → 换取资料 → 登录或提示绑定
POST /api/v1/auth/oauth/:provider/bind    → 已登录用户绑定
GET  /api/v1/auth/oauth/accounts          → 已绑定账号列表
DELETE /api/v1/auth/oauth/:provider       → 解绑（至少保留一种登录方式）
```

## 账号合并规则

1. 该 provider 的 `open_id` 已绑定 → 直接登录。
2. 未绑定但邮箱与现有账号一致且邮箱已验证 → 自动绑定并登录。
3. 其余情况 → 返回 `needs_binding`，前端引导先登录再绑定，避免撞号。

## 常见问题

- `redirect_uri_mismatch`：回调地址不一致，检查 `OF_OAUTH_CALLBACK_URL` 与后台登记值。
- 微信需在开放平台配置「网页授权域名」，且必须是已备案域名。
- state 过期会返回 40002，前端应重新发起授权而不是重试回调。
