package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/openforum/openforum/backend-go/internal/auth"
	"github.com/openforum/openforum/backend-go/internal/model"
)

// Verification purposes.
const (
	PurposeRegister  = "register"
	PurposeLogin     = "login"
	PurposeReset     = "reset_password"
	PurposeBindEmail = "bind_email"
	PurposeBindPhone = "bind_phone"
	PurposeSensitive = "sensitive"
)

var validPurposes = map[string]bool{
	PurposeRegister: true, PurposeLogin: true, PurposeReset: true,
	PurposeBindEmail: true, PurposeBindPhone: true, PurposeSensitive: true,
}

type codeState struct {
	Hash     string `json:"hash"`
	Attempts int    `json:"attempts"`
	Purpose  string `json:"purpose"`
}

func codeKey(channel, target, purpose string) string {
	return "vcode:" + channel + ":" + strings.ToLower(target) + ":" + purpose
}

// SendCode creates and delivers a 6-digit code.
//
// Rules (spec ch.4): 6 digits, 5 min TTL, 60s resend cooldown, 10 sends per
// target per day, 20 sends per IP per hour, 5 wrong attempts invalidate.
// The first return value is a development-only echo of the code. It is filled
// only when no delivery provider is configured and the instance is not in
// production, so local installs can be exercised end to end.
func (s *Service) SendCode(ctx context.Context, channel, target, purpose, ip string) (string, error) {
	channel = strings.ToLower(strings.TrimSpace(channel))
	target = strings.TrimSpace(target)
	if channel != "email" && channel != "sms" {
		return "", Invalid("unsupported channel")
	}
	if !validPurposes[purpose] {
		return "", Invalid("unsupported purpose")
	}
	if channel == "email" && !emailRe.MatchString(target) {
		return "", Invalid("invalid email address")
	}
	if channel == "sms" && !phoneRe.MatchString(target) {
		return "", Invalid("invalid phone number")
	}

	if _, ok := s.Cache.Get(ctx, "vcode:cool:"+channel+":"+strings.ToLower(target)); ok {
		return "", fmt.Errorf("%w: please wait before requesting another code", ErrConflict)
	}
	dailyKey := "vcode:daily:" + channel + ":" + strings.ToLower(target) + ":" + Now().Format("2006-01-02")
	if n, _ := s.Cache.Incr(ctx, dailyKey, 24*time.Hour); n > 10 {
		return "", fmt.Errorf("%w: daily verification limit reached", ErrForbidden)
	}
	if ip != "" {
		ipKey := "vcode:ip:" + ip + ":" + Now().Format("2006-01-02T15")
		if n, _ := s.Cache.Incr(ctx, ipKey, 2*time.Hour); n > 20 {
			return "", fmt.Errorf("%w: too many verification requests from this address", ErrForbidden)
		}
	}

	code, err := auth.NumericCode(6)
	if err != nil {
		return "", err
	}
	state := codeState{Hash: auth.HashCode(code, s.Pepper), Purpose: purpose}
	blob, _ := json.Marshal(state)
	if err := s.Cache.Set(ctx, codeKey(channel, target, purpose), string(blob), 5*time.Minute); err != nil {
		return "", err
	}
	_ = s.Cache.Set(ctx, "vcode:cool:"+channel+":"+strings.ToLower(target), "1", 60*time.Second)

	row := model.VerificationCode{
		Channel: channel, Target: strings.ToLower(target), Purpose: purpose,
		CodeHash: auth.HashCode(code, s.Pepper+"|audit"), IP: ip,
		ExpiresAt: Now().Add(5 * time.Minute),
	}
	if err := s.DB.WithContext(ctx).Create(&row).Error; err != nil {
		return "", err
	}

	switch channel {
	case "email":
		mailer := s.currentMail()
		if mailer == nil || !mailer.Configured() {
			// A dev instance without SMTP still needs to be testable. The code is
			// logged and echoed to the caller instead of being mailed; production
			// refuses so nobody can register against a broken mail setup.
			if s.Cfg.App.Env != "production" && s.Cfg.App.Env != "prod" {
				slog.WarnContext(ctx, "mail not configured, returning development code",
					"target", target, "purpose", purpose, "code", code)
				return code, nil
			}
			return "", fmt.Errorf("%w: email delivery is not configured on this instance", ErrNotConfigured)
		}
		subject, html, text := s.codeEmail(purpose, code)
		if err := mailer.Send(ctx, target, subject, html, text); err != nil {
			return "", err
		}
		// The log driver is a development sink: nothing reaches an inbox, so the
		// code is echoed back to keep local sign-up testable.
		if mailer.Driver() == "log" && s.Cfg.App.Env != "production" && s.Cfg.App.Env != "prod" {
			return code, nil
		}
	case "sms":
		if s.SMS == nil || !s.SMS.Configured() {
			if s.Cfg.App.Env != "production" && s.Cfg.App.Env != "prod" {
				slog.WarnContext(ctx, "sms not configured, returning development code",
					"target", target, "purpose", purpose, "code", code)
				return code, nil
			}
			return "", fmt.Errorf("%w: sms delivery is not configured on this instance", ErrNotConfigured)
		}
		if err := s.SMS.SendCode(ctx, target, code, purpose); err != nil {
			return "", err
		}
	}
	return "", nil
}

// ErrNotConfigured means an external provider has no credentials.
var ErrNotConfigured = fmt.Errorf("provider not configured")

func (s *Service) codeEmail(purpose, code string) (subject, html, text string) {
	// Bilingual on purpose: a self-hosted instance may serve readers on either
	// side of the language switch, and we do not know the recipient's preference
	// at sign-up time. English first, Chinese second, separated by a rule.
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
	subject = fmt.Sprintf("%s / %s - %s", enTitle, zhTitle, s.Cfg.App.Name)
	text = fmt.Sprintf("%s\n\nYour verification code is %s. It expires in 5 minutes.\nIf you did not request it, ignore this email.\n\n%s\n\n验证码：%s，5 分钟内有效。如非本人操作，请忽略本邮件。",
		enTitle, code, zhTitle, code)
	html = fmt.Sprintf(`<div style="font-family:system-ui,-apple-system,sans-serif;max-width:520px;margin:0 auto;padding:24px">
<h2 style="margin:0 0 12px">%s</h2>
<p style="color:#444;line-height:1.6">Use the code below to continue. It expires in 5 minutes.</p>
<div style="font-size:32px;letter-spacing:8px;font-weight:700;background:#f4f5f7;border-radius:12px;padding:18px;text-align:center">%s</div>
<p style="color:#888;font-size:13px;margin-top:18px">If you did not request this code, you can safely ignore this email.</p>
<hr style="border:0;border-top:1px solid #e5e7eb;margin:22px 0">
<h2 style="margin:0 0 12px">%s</h2>
<p style="color:#444;line-height:1.6">请在下方输入验证码继续，5 分钟内有效。</p>
<p style="color:#888;font-size:13px;margin-top:12px">如非本人操作，请忽略本邮件。</p>
</div>`, enTitle, code, zhTitle)
	return
}

// ConsumeCode validates and burns a code.
func (s *Service) ConsumeCode(ctx context.Context, channel, target, purpose, code string) error {
	channel = strings.ToLower(channel)
	target = strings.ToLower(strings.TrimSpace(target))
	code = strings.TrimSpace(code)
	if code == "" {
		return Invalid("verification code is required")
	}
	key := codeKey(channel, target, purpose)
	raw, ok := s.Cache.Get(ctx, key)
	if !ok {
		return Invalid("verification code expired or not found")
	}
	var st codeState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return Invalid("verification code expired")
	}
	if st.Attempts >= 5 {
		_ = s.Cache.Del(ctx, key)
		return Invalid("too many incorrect attempts, request a new code")
	}
	if auth.HashCode(code, s.Pepper) != st.Hash {
		st.Attempts++
		if b, err := json.Marshal(st); err == nil {
			ttl := s.Cache.TTL(ctx, key)
			if ttl <= 0 {
				ttl = time.Minute
			}
			_ = s.Cache.Set(ctx, key, string(b), ttl)
		}
		return Invalid("incorrect verification code")
	}
	_ = s.Cache.Del(ctx, key)
	s.DB.Model(&model.VerificationCode{}).
		Where("channel = ? AND target = ? AND purpose = ? AND consumed_at IS NULL", channel, target, purpose).
		Update("consumed_at", Now())
	return nil
}

// VerifyCodeOnly checks a code without consuming it (used by pre-flight UX).
func (s *Service) VerifyCodeOnly(ctx context.Context, channel, target, purpose, code string) bool {
	raw, ok := s.Cache.Get(ctx, codeKey(strings.ToLower(channel), strings.ToLower(target), purpose))
	if !ok {
		return false
	}
	var st codeState
	if json.Unmarshal([]byte(raw), &st) != nil {
		return false
	}
	return auth.HashCode(strings.TrimSpace(code), s.Pepper) == st.Hash
}
