# 注册验证：邮箱验证码与原创人机验证

OpenForum 的注册与找回流程由两块组成：**邮箱验证码**（证明邮箱属于你）和
**人机验证交卷票据**（证明请求来自真人）。两者都只在服务端校验，前端只拿到
一次性的结果。

## 一张图看懂

```
浏览器                                       Go 服务端
  │  GET /api/v1/auth/config                   │  告诉前端：是否需要验证码 / 哪种验证码
  │ ─────────────────────────────────────────► │
  │  GET /api/v1/captcha?kind=glyph|orbit      │  生成挑战（图片 + challenge_id，答案只在内存）
  │ ◄───────────────────────────────────────── │
  │  POST /api/v1/captcha/solve                │  校验答案 → 返回一次性 ticket
  │  POST /api/v1/verification/send            │  匿名调用必须带 ticket；发码/写信
  │  POST /api/v1/auth/register                │  再次校验 ticket + code → 建账号
```

票据 `ticket` 与挑战都绑定请求 IP，**用一次即销毁**；因此“发验证码”和“提交注册”
是两个动作，各需要一次挑战，前端会在发码后自动换一张图。

## 人机验证：两种原创题面

不引入任何第三方验证码组件，两个题面都由 `internal/service/captcha.go` 自绘 SVG：

| kind    | 题面                                                                 | 答案               |
| ------- | -------------------------------------------------------------------- | ------------------ |
| `glyph` | 四个字符被切成四块倾斜的“玻璃碎片”，有裂纹、反光扫光与噪点             | 原样输入四个字符   |
| `orbit` | 240×240 圆盘，刻度环上有一处缺口；指针由前端绘制                       | 指针角度，容差 ±8° |

两个题面都做了这些事：

- **答案不落地到客户端**：`glyph` 只下发图片，答案以 `HMAC(pepper|"captcha")` 存内存；
  `orbit` 只把缺口画进图里，目标角度存内存。
- **每张图都不一样**：裂纹位置、字符倾斜、光带位置、装饰弧线都由随机种子决定，
  无法用一张模板图做匹配。
- **一次性**：解出后立刻删除挑战，换发 ticket；ticket 再被消费一次即失效。
- **限流**：每 IP 每分钟最多 6 次取图；连续错 10 次封 10 分钟。
- **绑定 IP**：跨 IP 提交同一挑战或同一 ticket 直接拒绝。

## 邮箱验证码

```bash
OF_MAIL_ENABLED=true
OF_MAIL_HOST=smtp.example.com
OF_MAIL_PORT=587
OF_MAIL_USER=no-reply@example.com
OF_MAIL_PASSWORD=…
OF_MAIL_FROM="OpenForum <no-reply@example.com>"
```

支持 `plain` / `starttls` / `ssl`。`OF_MAIL_DRIVER=log` 是开发用投递端：验证码写进
服务端日志，同时在非 `production` 环境下由接口以 `dev_code` 返回，方便本地自测；
生产环境永远不会返回 `dev_code`，未配置邮件时注册直接 `50302`。

```text
POST /api/v1/verification/send   {"channel":"email","target":"a@b.com","purpose":"register","captcha_ticket":"…"}
→ {"sent":true,"expires_in":300,"dev_code":"123456"}   # dev_code 仅开发环境
POST /api/v1/verification/verify {"channel":"email","target":"a@b.com","purpose":"register","code":"123456"}
POST /api/v1/auth/register       {"username":"…","email":"…","password":"…","agree_terms":true,
                                  "code":"123456","captcha_ticket":"…"}
```

规则：

- 6 位数字，**5 分钟**有效，同目标 60 秒冷却，单目标每日 10 次、单 IP 每小时 20 次。
- 库里只存 HMAC（pepper 来自 `OF_SECURITY_SECRET`），泄露数据库也还原不出验证码。
- 连续错 5 次即作废，需重新获取。
- `purpose`：`register`、`login`、`reset_password`、`bind_email`、`bind_phone`、`sensitive`。

## 邮件格式与模板

- 发信 MIME 走标准写法：base64 编码的正文（text/plain + text/html 双段）、`Message-ID`、非 ASCII 显示名按 RFC 2047 编码、ASCII 主题不强行编码，兼容 QQ/163/Gmail/Outlook 与企业邮。
- 加密方式在后台显式选：`ssl`（465 隐式 TLS）、`starttls`（587，服务器必须支持 STARTTLS，否则直接报错而不是明文降级）、`none`（内网中继）。
- 连接 12s、整会话 45s 超时；错误已汉化（535 认证失败、550 拒收、证书错误、域名解析失败、超时等）。
- 模板可自选：后台「邮件模板」顶部有三套预设（标准双语 / 品牌卡片 / 纯文本），点「套用模板」填入编辑器后再保存即可。

## 自定义邮件内容

后台 → 站点设置 → **邮件内容（可自定义）**，两套模板：

| 模板 | 发给谁 | 必含占位符 |
|---|---|---|
| 验证码邮件 | 注册、登录、重置密码、绑定邮箱/手机、敏感操作 | `{{code}}` |
| 通知邮件 | 有人回复/点赞/关注等站内通知 | `{{body}}` |

可用占位符：`{{site}}` `{{title}}` `{{title_zh}}` `{{code}}` `{{expires}}` `{{body}}` `{{link}}` `{{username}}`。

规则：

- 保存后下一封邮件立即使用新模板，不需要重启。
- 标题上限 200 字，正文上限 20000 字符。
- 正文缺少 `{{code}}`（验证码模板）或缺 `{{body}}`（通知模板）会被拒绝——避免发出一封没有关键信息的邮件。
- 某一项填 `-` 只把那一项恢复出厂默认；留空表示不修改。
- 预览用示例数据渲染，不会真的发信；确认真实投递请用「邮箱一键配置」里的发送测试邮件。

模板只允许管理员修改，改动会写入审计日志（`mail.templates`）。

## 站点开关

安装向导默认开启人机验证，并在确实配置了邮件时才强制邮箱验证码。之后可在
后台「站点设置 → 安全与注册」切换，或直接改设置项：

| 设置项                    | 默认    | 作用                        |
| ------------------------- | ------- | --------------------------- |
| `captcha.required`        | `true`  | 匿名写操作是否必须带 ticket |
| `captcha.kind`            | `glyph` | `glyph` 或 `orbit`          |
| `registration.email_code` | `false` | 注册是否必须邮箱验证码      |
| `registration.enabled`    | `true`  | 是否开放注册                |

`GET /api/v1/auth/config` 会把上述结果连同 `mail_configured`、`mail_driver`、
`password_min_length` 一起返回，前端据此渲染表单——换开关不需要重新发版。

## 短信

```bash
OF_SMS_DRIVER=aliyun
OF_SMS_ACCESS_KEY_ID=…
OF_SMS_ACCESS_KEY_SECRET=…
OF_SMS_SIGN_NAME=OpenForum
OF_SMS_TEMPLATE_CODE=SMS_123456
```

未配置驱动时短信通道关闭，前端只展示邮箱方式。国内短信需先完成签名与模板报备。
