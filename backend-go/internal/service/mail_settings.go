package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/openforum/openforum/backend-go/internal/messaging"
	"github.com/openforum/openforum/backend-go/internal/model"
)

// Mail setup in one call: an administrator picks a provider preset, pastes the
// mailbox address and its authorization code (SMTP app password), and the
// instance is ready — settings are persisted and the live mailer is swapped
// without a restart, then optionally verified with a real test message.

// MailPreset is a well-known provider with the fields people actually need:
// host, port, encryption and what goes in the password box.
type MailPreset struct {
	Key          string `json:"key"`
	Label        string `json:"label"`
	Driver       string `json:"driver"`
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Encryption   string `json:"encryption"` // ssl | starttls | none
	UsernameHint string `json:"username_hint"`
	PasswordHint string `json:"password_hint"`
	Note         string `json:"note"`
}

// MailPresets lists the built-in providers. The password for every Chinese
// consumer mailbox is an authorization code, not the login password.
func (s *Service) MailPresets() []MailPreset {
	return []MailPreset{
		{Key: "qq", Label: "QQ 邮箱", Driver: "smtp", Host: "smtp.qq.com", Port: 465, Encryption: "ssl",
			UsernameHint: "12345678@qq.com", PasswordHint: "QQ邮箱设置 → 账户 → 开启 SMTP 后生成的 16 位授权码",
			Note: "授权码不是 QQ 密码；开启服务后只显示一次，请立即保存。"},
		{Key: "163", Label: "网易 163 邮箱", Driver: "smtp", Host: "smtp.163.com", Port: 465, Encryption: "ssl",
			UsernameHint: "yourname@163.com", PasswordHint: "设置 → POP3/SMTP/IMAP → 开启后设置的客户端授权密码",
			Note: "网易要求先开启 SMTP 服务并单独设置授权密码。"},
		{Key: "126", Label: "网易 126 邮箱", Driver: "smtp", Host: "smtp.126.com", Port: 465, Encryption: "ssl",
			UsernameHint: "yourname@126.com", PasswordHint: "同 163：客户端授权密码",
			Note: "与 163 相同的授权密码机制。"},
		{Key: "aliyun", Label: "阿里云邮箱 / 企业邮", Driver: "smtp", Host: "smtp.qiye.aliyun.com", Port: 465, Encryption: "ssl",
			UsernameHint: "no-reply@yourdomain.com", PasswordHint: "邮箱设置中开启 SMTP 后的密码或授权码",
			Note: "企业邮需先在管理后台为发信账号开启 SMTP。"},
		{Key: "tencent-exmail", Label: "腾讯企业邮", Driver: "smtp", Host: "smtp.exmail.qq.com", Port: 465, Encryption: "ssl",
			UsernameHint: "no-reply@yourdomain.com", PasswordHint: "企业邮后台生成的客户端专用密码",
			Note: "需要使用客户端专用密码，不是登录密码。"},
		{Key: "gmail", Label: "Gmail", Driver: "smtp", Host: "smtp.gmail.com", Port: 587, Encryption: "starttls",
			UsernameHint: "you@gmail.com", PasswordHint: "Google 账号 → 安全 → 应用专用密码（16 位）",
			Note: "需开启两步验证后才能生成应用专用密码。"},
		{Key: "outlook", Label: "Outlook / Microsoft 365", Driver: "smtp", Host: "smtp.office365.com", Port: 587, Encryption: "starttls",
			UsernameHint: "you@outlook.com", PasswordHint: "账户的应用密码，或租户允许的 SMTP AUTH 凭据",
			Note: "部分租户默认关闭 SMTP AUTH，需要管理员开启。"},
		{Key: "sendgrid", Label: "SendGrid API", Driver: "sendgrid", Host: "", Port: 0, Encryption: "none",
			UsernameHint: "发信地址，需在 SendGrid 验证过", PasswordHint: "API Key（SG. 开头）",
			Note: "API 方式不走 SMTP，只填发信地址与 API Key。"},
		{Key: "log", Label: "仅写日志（开发）", Driver: "log", Host: "", Port: 0, Encryption: "none",
			UsernameHint: "任意地址", PasswordHint: "无需填写",
			Note: "验证码只写入服务端日志并在开发环境返回 dev_code，不投递真实邮件。"},
		{Key: "custom", Label: "自定义 SMTP", Driver: "smtp", Host: "", Port: 587, Encryption: "starttls",
			UsernameHint: "发信账号", PasswordHint: "SMTP 密码或授权码",
			Note: "自建邮件服务器，端口 465 走 SSL，其余端口尝试 STARTTLS。"},
	}
}

func (s *Service) mailPreset(key string) (MailPreset, bool) {
	key = strings.ToLower(strings.TrimSpace(key))
	for _, p := range s.MailPresets() {
		if p.Key == key {
			return p, true
		}
	}
	return MailPreset{}, false
}

// MailConfigInput is the one-shot setup payload.
type MailConfigInput struct {
	Provider    string `json:"provider"` // preset key, "custom" or empty
	Driver      string `json:"driver"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	Password    string `json:"password"` // SMTP authorization code
	From        string `json:"from"`
	APIKey      string `json:"api_key"`
	Encryption  string `json:"encryption"`
	RequireCode bool   `json:"require_code"` // make registration.email_code follow mail
	Test        bool   `json:"test"`
	TestTo      string `json:"test_to"`
}

// ConfigureMail saves the mail settings, swaps the live mailer and optionally
// sends a test message. A failed test still keeps the saved settings, because
// the usual cause is a transient network or a wrong authorization code that the
// administrator wants to fix without re-entering everything.
func (s *Service) ConfigureMail(ctx context.Context, actorID uint64, in MailConfigInput) (map[string]interface{}, error) {
	preset := MailPreset{}
	if in.Provider != "" {
		p, ok := s.mailPreset(in.Provider)
		if !ok {
			return nil, Invalid("unknown mail provider %q", in.Provider)
		}
		preset = p
	}

	driver := strings.ToLower(strings.TrimSpace(orDefault(in.Driver, preset.Driver)))
	if driver == "" {
		driver = "smtp"
	}
	switch driver {
	case "smtp", "sendgrid", "log":
	default:
		return nil, Invalid("unsupported mail driver %q", driver)
	}

	host := strings.TrimSpace(orDefault(in.Host, preset.Host))
	port := in.Port
	if port == 0 {
		port = preset.Port
	}
	username := strings.TrimSpace(orDefault(in.Username, ""))
	password := in.Password
	from := strings.TrimSpace(orDefault(in.From, username))
	apiKey := strings.TrimSpace(in.APIKey)
	encryption := strings.ToLower(strings.TrimSpace(orDefault(in.Encryption, preset.Encryption)))

	switch driver {
	case "smtp":
		if host == "" {
			return nil, Invalid("SMTP host is required")
		}
		if port == 0 {
			if encryption == "ssl" {
				port = 465
			} else {
				port = 587
			}
		}
		if port < 1 || port > 65535 {
			return nil, Invalid("SMTP port is out of range")
		}
		if username == "" {
			return nil, Invalid("SMTP username is required")
		}
		if !strings.Contains(username, "@") && from == username {
			return nil, Invalid("username must be a full email address")
		}
		if password == "" {
			return nil, Invalid("SMTP password or authorization code is required")
		}
		if from == "" || !strings.Contains(from, "@") {
			return nil, Invalid("sender address is invalid")
		}
	case "sendgrid":
		if apiKey == "" {
			return nil, Invalid("SendGrid API key is required")
		}
		if from == "" || !strings.Contains(from, "@") {
			return nil, Invalid("sender address is invalid")
		}
	case "log":
		if from == "" {
			from = username
		}
		if from == "" {
			from = "dev@localhost"
		}
	}

	settings := map[string]string{
		"mail.driver":     driver,
		"mail.host":       host,
		"mail.port":       fmt.Sprint(port),
		"mail.user":       username,
		"mail.password":   password,
		"mail.from":       from,
		"mail.api_key":    apiKey,
		"mail.encryption": orDefault(encryption, "starttls"),
	}
	if driver == "log" {
		settings["mail.enabled"] = "true"
	} else {
		settings["mail.enabled"] = "true"
	}
	for k, v := range settings {
		if err := s.upsertSetting(ctx, k, v, actorID); err != nil {
			return nil, err
		}
	}
	if in.RequireCode {
		if err := s.upsertSetting(ctx, "registration.email_code", "true", actorID); err != nil {
			return nil, err
		}
	}

	if err := s.applyMailSettings(ctx); err != nil {
		return nil, err
	}

	out := map[string]interface{}{
		"driver": driver, "host": host, "port": port, "from": from,
		"encryption": orDefault(encryption, "starttls"),
		"configured": s.mailConfigured(),
		"saved":      true,
	}

	if in.Test {
		to := strings.TrimSpace(in.TestTo)
		if to == "" {
			// Fall back to the sender's bare address: "Name <addr>" is not a
			// valid recipient.
			to = bareAddress(from)
			if to == "" {
				to = bareAddress(username)
			}
		}
		if !emailRe.MatchString(to) {
			out["tested"] = false
			out["test_error"] = "test address is invalid"
		} else {
			subject, html, text := s.testMailBody()
			mailer := s.currentMail()
			if err := mailer.Send(ctx, to, subject, html, text); err != nil {
				out["tested"] = false
				out["test_error"] = err.Error()
			} else {
				out["tested"] = true
				out["test_to"] = to
			}
		}
	}

	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "mail.configure", TargetType: "setting",
		Detail: fmt.Sprintf("%s %s:%d from=%s", driver, host, port, from)})
	return out, nil
}

func bareAddress(s string) string {
	if i := strings.IndexByte(s, '<'); i >= 0 {
		if j := strings.IndexByte(s[i:], '>'); j > 0 {
			return strings.TrimSpace(s[i+1 : i+j])
		}
	}
	return strings.TrimSpace(s)
}

func (s *Service) testMailBody() (subject, html, text string) {
	name := s.settingString(context.Background(), "site.name", s.Cfg.App.Name)
	subject = fmt.Sprintf("%s · 邮件配置测试成功", name)
	text = fmt.Sprintf("这是一封测试邮件，说明 %s 的邮件服务已可正常发信。", name)
	html = fmt.Sprintf(`<div style="font-family:system-ui,-apple-system,sans-serif;max-width:520px;margin:0 auto;padding:24px">
<h2 style="margin:0 0 12px">邮件配置成功</h2>
<p style="color:#444;line-height:1.6">%s 已可以通过这个邮箱发送验证码与通知。</p>
</div>`, name)
	return
}

// applyMailSettings rebuilds the mailer from persisted settings so a change
// takes effect immediately, without restarting the process.
func (s *Service) applyMailSettings(ctx context.Context) error {
	cfg := s.Cfg.Mail
	if v := s.settingString(ctx, "mail.driver", ""); v != "" {
		cfg.Driver = v
	}
	if v := s.settingString(ctx, "mail.host", ""); v != "" {
		cfg.Host = v
	}
	if v := s.settingString(ctx, "mail.user", ""); v != "" {
		cfg.Username = v
	}
	if v := s.settingString(ctx, "mail.password", ""); v != "" {
		cfg.Password = v
	}
	if v := s.settingString(ctx, "mail.from", ""); v != "" {
		cfg.From = v
	}
	if v := s.settingString(ctx, "mail.api_key", ""); v != "" {
		cfg.APIKey = v
	}
	if v := s.settingString(ctx, "mail.encryption", ""); v != "" {
		cfg.Encryption = v
	}
	if v := s.settingString(ctx, "mail.port", ""); v != "" {
		var p int
		if _, err := fmt.Sscan(v, &p); err == nil && p > 0 {
			cfg.Port = p
		}
	}
	s.mailMu.Lock()
	s.Mail = messaging.NewMailer(cfg)
	s.mailMu.Unlock()
	return nil
}

// mailConfigured reports whether the live mailer can deliver.
func (s *Service) mailConfigured() bool {
	m := s.currentMail()
	return m != nil && m.Configured()
}

// LoadMailSettings is called once at boot so an administrator's saved mail
// configuration wins over the environment defaults.
func (s *Service) LoadMailSettings(ctx context.Context) {
	if s.DB == nil || !s.DB.Migrator().HasTable(&model.SystemSetting{}) {
		return
	}
	_ = s.applyMailSettings(ctx)
}
