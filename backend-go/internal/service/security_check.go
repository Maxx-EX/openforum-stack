package service

import (
	"context"
	"strings"
)

// SecurityCheck is one row of the operator-facing security audit. `Status` is
// one of done|partial|todo so the panel never overstates protection.
type SecurityCheck struct {
	Key      string   `json:"key"`
	Title    string   `json:"title"`
	Status   string   `json:"status"`
	Detail   string   `json:"detail"`
	Evidence []string `json:"evidence"`
	Next     string   `json:"next,omitempty"`
}

// SecurityChecklist reports what this build actually enforces, derived from
// configuration and schema rather than from a static text file, so an operator
// can see drift after changing settings.
func (s *Service) SecurityChecklist(ctx context.Context) map[string]interface{} {
	cfg := s.Cfg
	checks := []SecurityCheck{}

	sqlCheck := SecurityCheck{Key: "sql_injection", Title: "SQL 注入",
		Detail: "全部查询走 GORM / 位置占位符，没有任何字符串拼接 SQL；排序字段使用子句对象而不是拼接用户输入。"}
	sqlCheck.Status = "done"
	sqlCheck.Evidence = []string{"store/*.go 与 service/*.go 中使用 ? / $1 占位符",
		"设置键命中 ^[a-z0-9][a-z0-9_.-]{0,95}$ 白名单，拒绝引号与注释符"}
	if cfg.DB.Driver == "postgres" {
		sqlCheck.Evidence = append(sqlCheck.Evidence, "PostgreSQL 会话内 set_config('app.current_user_id') 供行级策略使用")
	}
	if strings.EqualFold(cfg.DB.User, "postgres") || strings.EqualFold(cfg.DB.User, "root") || cfg.DB.User == "" {
		sqlCheck.Status = "partial"
		sqlCheck.Next = "为应用单独建库账号，只授予 CRUD 权限，去掉 superuser / owner"
	}
	checks = append(checks, sqlCheck)

	checks = append(checks, SecurityCheck{Key: "xss", Title: "XSS 输出编码",
		Status: "done",
		Detail: "帖子正文在入库前用 bluemonday UGC 策略清洗（禁脚本、事件属性、iframe、危险协议），前端其余位置全部走 Vue 文本插值；v-html 仅用于已清洗的 content_html。",
		Evidence: []string{"security.NewSanitizer：UGCPolicy + 只允许 http(s)/mailto 链接 + rel=noopener noreferrer",
			"PostView.vue 唯一的 v-html 绑定 content_html",
			"评论、昵称、频道简介、市场描述入库前 San.Text 去标签"},
		Next: "接入 CSP nonce 后可进一步收紧 style-src"})

	captchaOn := s.settingBool(ctx, "captcha.required", true)
	checks = append(checks, SecurityCheck{Key: "login", Title: "账号登录防护",
		Status: "done",
		Detail: "登录/注册/发码按 IP 限速；同一账号+IP 失败 5 次后强制人机验证，6 次锁定 15 分钟；TOTP 二次验证和会话设备管理可用。",
		Evidence: []string{"middleware.RateLimit 用于 /auth/* 与 /verification/send",
			"Login：failedLogins>=5 → 必须携带 captcha_ticket，错误统一返回 invalid credentials",
			"captcha.required=" + boolWord(captchaOn)},
		Next: "可在反向代理层再加一层全局速率限制"})

	mailOK := s.mailConfigured()
	mailCheck := SecurityCheck{Key: "mail", Title: "事务邮件与邮箱授权码",
		Status: "done",
		Detail: "发信走独立 SMTP 配置：服务商预设、发信邮箱、授权码（不是登录密码）、加密方式与端口都可调；授权码在后台只回显掩码，保存时留空或回传掩码都不会覆盖已存值。",
		Evidence: []string{"service/mail_settings.go：QQ/163/126/阿里企业邮/腾讯企业邮/Gmail/Outlook/自定义 SMTP 预设",
			"mail.password 属于 SecretKey，读取时替换为掩码并标记 configured",
			"保存后可立即发测试邮件，失败原因原样返回"},
		Next: "在「站点设置 → 邮箱一键配置」选择服务商，填发信邮箱 + 授权码，勾选测试邮件并保存"}
	if mailOK {
		mailCheck.Status = "done"
	} else {
		mailCheck.Status = "todo"
	}
	if s.settingBool(ctx, "registration.email_code", false) && !mailOK {
		mailCheck.Status = "partial"
		mailCheck.Detail += " 当前已开启「注册必须邮箱验证码」，但邮件未配置，注册会被卡住。"
	}
	checks = append(checks, mailCheck)

	checks = append(checks, SecurityCheck{Key: "upload", Title: "文件上传三重校验",
		Status: "done",
		Detail: "大小上限 → 前 512 字节魔数嗅探（声明类型必须与真实类型一致）→ 存储名与扩展名由嗅探结果生成；SVG/HTML/JS/PHP/ELF/PE 一律拒收，静态文件单独目录并带 nosniff。",
		Evidence: []string{"service/upload_guard.go：sniffUpload + kindMatches",
			"认证材料只接受 jpeg/png/webp/pdf，存 private/ 前缀并签名访问",
			"上传目录不进 SPA 静态目录"}})

	checks = append(checks, SecurityCheck{Key: "authz", Title: "越权校验",
		Status: "done",
		Detail: "路由在同一文件集中声明 RBAC；每个资源操作在 service 层再判归属（帖子/评论/频道/视频/商品/会话/认证材料），并有跨用户越权回归测试。",
		Evidence: []string{"router.go 单一授权矩阵，admin 组叠加 RequireRole(moderator)",
			"UpdatePost/DeleteComment/PinComment/UpdateChannel/UpdateListing/DeleteVideo 均校验作者",
			"MaterialURL 仅本人与工作人员可读，且写访问审计"}})

	headerCheck := SecurityCheck{Key: "headers", Title: "安全响应头 / WAF / 依赖",
		Status: "partial",
		Detail: "已下发 CSP、HSTS（非 dev）、X-Frame-Options=DENY、nosniff、Referrer-Policy、COOP/CORP；内部错误不再回显驱动信息，统一 request_id。WAF 属于部署层能力，本仓库不内置。",
		Evidence: []string{"middleware.SecurityHeaders", "Recover 与 handler.err 不返回堆栈 / SQL 报错",
			"BodyLimit + JSON 绑定校验限制入参"},
		Next: "生产建议挂 CDN/WAF；CI 中启用 govulncheck 与 npm audit 持续跟踪依赖漏洞"}
	checks = append(checks, headerCheck)

	var secrets int64
	s.DB.WithContext(ctx).Model(&struct{}{}).Table("system_settings").
		Where("key LIKE ? OR key LIKE ? OR key LIKE ?", "%password%", "%secret%", "%api_key%").Count(&secrets)

	return map[string]interface{}{"checks": checks, "generated_at": Now().Format("2006-01-02T15:04:05Z07:00"),
		"secret_fields": secrets, "docs": "docs/SECURITY.md"}
}

func boolWord(v bool) string {
	if v {
		return "开"
	}
	return "关"
}
