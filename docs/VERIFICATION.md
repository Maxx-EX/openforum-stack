# 邮箱与短信验证

## 邮件

```bash
OF_MAIL_ENABLED=true
OF_MAIL_HOST=smtp.example.com
OF_MAIL_PORT=587
OF_MAIL_USER=no-reply@example.com
OF_MAIL_PASSWORD=…
OF_MAIL_FROM="OpenForum <no-reply@example.com>"
```

支持 `plain` / `starttls` / `ssl` 三种模式。未配置时验证码只写日志（开发态方便），
生产必须配置，否则注册会返回 `50302`。

## 验证码流程

```
POST /api/v1/verification/send   { "target": "a@b.com", "purpose": "register" }
POST /api/v1/verification/verify { "target": "a@b.com", "purpose": "register", "code": "123456" }
```

- 6 位数字，10 分钟有效，同目标 60 秒内不可重复发送，单日上限 10 次。
- 数据库只存 HMAC（pepper 来自 `OF_SECURITY_SECRET`），泄露库也无法还原验证码。
- 校验成功后立即作废；连续错误 5 次锁定 30 分钟。
- `purpose` 取值：`register`、`reset`、`bind_email`、`bind_phone`、`login`。

## 短信

```bash
OF_SMS_DRIVER=aliyun
OF_SMS_ACCESS_KEY_ID=…
OF_SMS_ACCESS_KEY_SECRET=…
OF_SMS_SIGN_NAME=OpenForum
OF_SMS_TEMPLATE_CODE=SMS_123456
```

未配置驱动时短信通道关闭，前端只展示邮箱方式。国内短信需先完成签名与模板报备。
