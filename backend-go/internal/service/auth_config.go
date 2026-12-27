package service

import (
	"context"
)

// AuthConfigView is the public description of how this instance expects people
// to sign up and sign in. The web client renders the form from it, so a
// deployment can turn captcha or email codes on without shipping new JS.
type AuthConfigView struct {
	RegistrationEnabled bool   `json:"registration_enabled"`
	EmailCodeRequired   bool   `json:"email_code_required"`
	CaptchaRequired     bool   `json:"captcha_required"`
	CaptchaKind         string `json:"captcha_kind"`
	MailConfigured      bool   `json:"mail_configured"`
	MailDriver          string `json:"mail_driver"`
	SMSConfigured       bool   `json:"sms_configured"`
	PasswordMinLength   int64  `json:"password_min_length"`
	InviteRequired      bool   `json:"invite_required"`
	TermsRequired       bool   `json:"terms_required"`
}

// AuthConfig reads the settings that shape the sign-up UI.
func (s *Service) AuthConfig(ctx context.Context) AuthConfigView {
	kind := s.settingString(ctx, "captcha.kind", CaptchaKindGlyph)
	if normalizeCaptchaKind(kind) == "" {
		kind = CaptchaKindGlyph
	} else {
		kind = normalizeCaptchaKind(kind)
	}
	mailer := s.currentMail()
	mailOK := mailer != nil && mailer.Configured()
	driver := ""
	if mailer != nil {
		driver = mailer.Driver()
	}
	return AuthConfigView{
		RegistrationEnabled: s.settingBool(ctx, "registration.enabled", true),
		// An email code can only be mandatory when mail actually delivers.
		EmailCodeRequired: s.settingBool(ctx, "registration.email_code", false) && mailOK,
		CaptchaRequired:   s.CaptchaRequired(ctx),
		CaptchaKind:       kind,
		MailConfigured:    mailOK,
		MailDriver:        driver,
		SMSConfigured:     s.SMS != nil && s.SMS.Configured(),
		PasswordMinLength: s.settingInt(ctx, "security.password_min", 8),
		InviteRequired:    s.settingBool(ctx, "registration.invite_only", false),
		TermsRequired:     true,
	}
}
