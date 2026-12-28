package service

import (
	"context"
	"fmt"
	"strings"
)

// Mail templates are edited from the console because every deployment writes in
// its own voice. Two templates cover everything we send today:
//
//	verify — one-time codes (register / login / reset / bind / sensitive)
//	notify — the "someone replied to you" style notification mail
//
// Placeholders use {{name}} and are escaped by the caller before substitution
// where the value is user content; the templates themselves are trusted, since
// only staff can save them.
const (
	mailTplVerifySubjectKey = "mail.tpl.verify.subject"
	mailTplVerifyHTMLKey    = "mail.tpl.verify.html"
	mailTplNotifySubjectKey = "mail.tpl.notify.subject"
	mailTplNotifyHTMLKey    = "mail.tpl.notify.html"

	maxMailSubjectLen = 200
	maxMailHTMLLen    = 20000
)

// Default templates — bilingual, because a fresh install has no idea who reads
// it yet. Both are plain enough to survive strict mail clients.
const defaultVerifySubject = "{{title}} / {{title_zh}} - {{site}}"

const defaultVerifyHTML = `<div style="font-family:system-ui,-apple-system,sans-serif;max-width:520px;margin:0 auto;padding:24px">
<h2 style="margin:0 0 12px">{{title}}</h2>
<p style="color:#444;line-height:1.6">Use the code below to continue. It expires in {{expires}}.</p>
<div style="font-size:32px;letter-spacing:8px;font-weight:700;background:#f4f5f7;border-radius:12px;padding:18px;text-align:center">{{code}}</div>
<p style="color:#888;font-size:13px;margin-top:18px">If you did not request this code, you can safely ignore this email.</p>
<hr style="border:0;border-top:1px solid #e5e7eb;margin:22px 0">
<h2 style="margin:0 0 12px">{{title_zh}}</h2>
<p style="color:#444;line-height:1.6">请在下方输入验证码继续，{{expires}} 内有效。</p>
<p style="color:#888;font-size:13px;margin-top:12px">如非本人操作，请忽略本邮件。</p>
<p style="color:#aaa;font-size:12px;margin-top:20px">{{site}}</p>
</div>`

const defaultNotifySubject = "{{title}} - {{site}}"

const defaultNotifyHTML = `<div style="font-family:system-ui,sans-serif;max-width:520px;margin:0 auto;padding:24px">
<h3 style="margin:0 0 8px">{{title}}</h3>
<p style="color:#444;line-height:1.6">{{body}}</p>
<p style="margin-top:20px"><a href="{{link}}" style="background:#2563eb;color:#fff;padding:10px 18px;border-radius:8px;text-decoration:none">Open {{site}}</a></p>
<p style="color:#aaa;font-size:12px;margin-top:16px">{{site}} · 开放 · 协作 · 共享</p>
</div>`

// MailTemplates is the console payload.
type MailTemplates struct {
	VerifySubject string   `json:"verify_subject"`
	VerifyHTML    string   `json:"verify_html"`
	NotifySubject string   `json:"notify_subject"`
	NotifyHTML    string   `json:"notify_html"`
	Vars          []string `json:"vars"`
	Defaults      struct {
		VerifySubject string `json:"verify_subject"`
		VerifyHTML    string `json:"verify_html"`
		NotifySubject string `json:"notify_subject"`
		NotifyHTML    string `json:"notify_html"`
	} `json:"defaults"`
}

// MailTemplates returns the live templates plus the shipped defaults, so the
// console can offer "restore default" without a second round trip.
func (s *Service) MailTemplates(ctx context.Context) MailTemplates {
	out := MailTemplates{
		VerifySubject: s.settingString(ctx, mailTplVerifySubjectKey, defaultVerifySubject),
		VerifyHTML:    s.settingString(ctx, mailTplVerifyHTMLKey, defaultVerifyHTML),
		NotifySubject: s.settingString(ctx, mailTplNotifySubjectKey, defaultNotifySubject),
		NotifyHTML:    s.settingString(ctx, mailTplNotifyHTMLKey, defaultNotifyHTML),
		Vars: []string{"{{site}}", "{{title}}", "{{title_zh}}", "{{code}}", "{{expires}}",
			"{{body}}", "{{link}}", "{{username}}"},
	}
	out.Defaults.VerifySubject = defaultVerifySubject
	out.Defaults.VerifyHTML = defaultVerifyHTML
	out.Defaults.NotifySubject = defaultNotifySubject
	out.Defaults.NotifyHTML = defaultNotifyHTML
	return out
}

// SetMailTemplates saves edited templates. Empty strings mean "keep what is
// stored"; the literal "-" resets that field to the shipped default.
func (s *Service) SetMailTemplates(ctx context.Context, actorID uint64, in MailTemplates) (MailTemplates, error) {
	type edit struct {
		key, value, fallback string
		require              string
	}
	edits := []edit{
		{mailTplVerifySubjectKey, strings.TrimSpace(in.VerifySubject), defaultVerifySubject, ""},
		{mailTplVerifyHTMLKey, strings.TrimSpace(in.VerifyHTML), defaultVerifyHTML, "{{code}}"},
		{mailTplNotifySubjectKey, strings.TrimSpace(in.NotifySubject), defaultNotifySubject, ""},
		{mailTplNotifyHTMLKey, strings.TrimSpace(in.NotifyHTML), defaultNotifyHTML, "{{body}}"},
	}
	for _, e := range edits {
		value := e.value
		if value == "" {
			continue
		}
		if value == "-" {
			value = e.fallback
		}
		if e.require != "" && !strings.Contains(value, e.require) {
			return MailTemplates{}, Invalid("模板必须包含 %s，否则邮件里没有可用的信息", e.require)
		}
		if strings.HasSuffix(e.key, ".subject") && len([]rune(value)) > maxMailSubjectLen {
			return MailTemplates{}, Invalid("邮件标题过长（上限 %d 字）", maxMailSubjectLen)
		}
		if strings.HasSuffix(e.key, ".html") && len(value) > maxMailHTMLLen {
			return MailTemplates{}, Invalid("邮件正文过长（上限 %d 字符）", maxMailHTMLLen)
		}
		if err := s.upsertSetting(ctx, e.key, value, actorID); err != nil {
			return MailTemplates{}, err
		}
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "mail.templates", TargetType: "system",
		Detail: "updated mail templates"})
	return s.MailTemplates(ctx), nil
}

// renderMail substitutes placeholders in one pass. Unknown placeholders stay
// visible on purpose: an obviously broken mail is better than a silent blank.
func renderMail(tpl string, vars map[string]string) string {
	out := tpl
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{{"+k+"}}", v)
	}
	return out
}

// verifyMail renders the code mail with the console template.
func (s *Service) verifyMail(ctx context.Context, purpose, code string) (subject, html, text string) {
	tpl := s.MailTemplates(ctx)
	enTitle := map[string]string{
		PurposeRegister:  "Verify your email",
		PurposeLogin:     "Your login code",
		PurposeReset:     "Reset your password",
		PurposeBindEmail: "Confirm your email",
		PurposeBindPhone: "Confirm your phone",
		PurposeSensitive: "Confirm a sensitive action",
	}[purpose]
	zhTitle := map[string]string{
		PurposeRegister:  "验证你的邮箱",
		PurposeLogin:     "登录验证码",
		PurposeReset:     "重置密码",
		PurposeBindEmail: "确认邮箱",
		PurposeBindPhone: "确认手机号",
		PurposeSensitive: "确认敏感操作",
	}[purpose]
	if enTitle == "" {
		enTitle = "Verification code"
	}
	if zhTitle == "" {
		zhTitle = "验证码"
	}
	vars := map[string]string{
		"site":     s.Cfg.App.Name,
		"title":    enTitle,
		"title_zh": zhTitle,
		"code":     code,
		"expires":  "5 minutes",
	}
	subject = renderMail(tpl.VerifySubject, vars)
	if strings.TrimSpace(subject) == "" {
		subject = enTitle + " - " + s.Cfg.App.Name
	}
	html = renderMail(tpl.VerifyHTML, vars)
	text = fmt.Sprintf("%s / %s\n\nCode: %s (valid for 5 minutes)\n验证码：%s（5 分钟内有效）",
		enTitle, zhTitle, code, code)
	return
}

// notifyMail renders the notification mail with the console template.
func (s *Service) notifyMail(ctx context.Context, title, body, link, username string) (subject, html string) {
	tpl := s.MailTemplates(ctx)
	vars := map[string]string{
		"site": s.Cfg.App.Name, "title": title, "body": body,
		"link": link, "username": username,
	}
	subject = renderMail(tpl.NotifySubject, vars)
	if strings.TrimSpace(subject) == "" {
		subject = title + " - " + s.Cfg.App.Name
	}
	return subject, renderMail(tpl.NotifyHTML, vars)
}
