package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/openforum/openforum/backend-go/internal/config"
)

// OAuthProviderPreset is one entry of the "网页授权" catalogue: the endpoints a
// provider needs, so an operator only fills client id + secret.
type OAuthProviderPreset struct {
	Key          string `json:"key"`
	Label        string `json:"label"`
	AuthURL      string `json:"auth_url"`
	TokenURL     string `json:"token_url"`
	UserInfoURL  string `json:"user_info_url"`
	Scopes       string `json:"scopes"`
	Note         string `json:"note"`
	ConsoleHint  string `json:"console_hint"`
	SupportsPKCE bool   `json:"supports_pkce"`
}

var oauthPresets = []OAuthProviderPreset{
	{Key: "github", Label: "GitHub", AuthURL: "https://github.com/login/oauth/authorize",
		TokenURL: "https://github.com/login/oauth/access_token", UserInfoURL: "https://api.github.com/user",
		Scopes: "read:user user:email", SupportsPKCE: true,
		Note:        "OAuth Apps → New OAuth App，Authorization callback URL 填下面的回调地址。",
		ConsoleHint: "https://github.com/settings/developers"},
	{Key: "google", Label: "Google", AuthURL: "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL: "https://oauth2.googleapis.com/token", UserInfoURL: "https://openidconnect.googleapis.com/v1/userinfo",
		Scopes: "openid email profile", SupportsPKCE: true,
		Note:        "Google Cloud Console → OAuth 客户端 ID（Web 应用），已获授权的重定向 URI 填回调地址。",
		ConsoleHint: "https://console.cloud.google.com/apis/credentials"},
	{Key: "gitee", Label: "Gitee", AuthURL: "https://gitee.com/oauth/authorize",
		TokenURL: "https://gitee.com/oauth/token", UserInfoURL: "https://gitee.com/api/v5/user",
		Scopes: "user_info", SupportsPKCE: true,
		Note:        "Gitee 设置 → 安全设置 → 第三方应用，回调地址填下面的地址。",
		ConsoleHint: "https://gitee.com/oauth/applications"},
	{Key: "custom", Label: "自定义 OAuth2", AuthURL: "", TokenURL: "", UserInfoURL: "",
		Scopes: "", SupportsPKCE: false,
		Note:        "填授权地址、Token 地址、用户信息地址；用户信息需返回 id（或 sub）、name、avatar_url。",
		ConsoleHint: ""},
}

// oauthPreset looks up a preset by key.
func oauthPreset(key string) (OAuthProviderPreset, bool) {
	for _, p := range oauthPresets {
		if p.Key == key {
			return p, true
		}
	}
	return OAuthProviderPreset{}, false
}

// OAuthPresets returns the catalogue for the admin console.
func (s *Service) OAuthPresets() []OAuthProviderPreset { return oauthPresets }

func (s *Service) oauthKey(provider, field string) string {
	return "oauth." + provider + "." + field
}

// OAuthAdminConfig is what the console reads: effective config, secret masked.
type OAuthAdminConfig struct {
	Enabled     bool                     `json:"enabled"`
	CallbackURL string                   `json:"callback_url"`
	Providers   []OAuthAdminProviderView `json:"providers"`
}

type OAuthAdminProviderView struct {
	OAuthProviderPreset
	Enabled      bool   `json:"enabled"`
	ClientID     string `json:"client_id"`
	Configured   bool   `json:"configured"`
	ClientSecret string `json:"client_secret"` // always the mask
	CallbackURL  string `json:"callback_url"`
	RedirectURL  string `json:"redirect_url"`
}

// OAuthAdminConfig assembles the console payload. Secrets never leave the server
// in clear text: the field is either empty (not set) or the shared mask.
func (s *Service) OAuthAdminConfig(ctx context.Context) OAuthAdminConfig {
	cfg := s.oauthConfig()
	out := OAuthAdminConfig{Enabled: cfg.Enabled, CallbackURL: s.oauthCallbackBase()}
	for _, preset := range oauthPresets {
		view := OAuthAdminProviderView{OAuthProviderPreset: preset,
			CallbackURL: s.oauthCallbackFor(preset.Key)}
		p, ok := cfg.Providers[preset.Key]
		if ok {
			view.Enabled = p.Enabled
			view.ClientID = p.ClientID
			view.Configured = p.ClientSecret != "" && p.ClientID != ""
			view.RedirectURL = p.RedirectURL
			if preset.Key == "custom" {
				view.AuthURL, view.TokenURL, view.UserInfoURL = p.AuthURL, p.TokenURL, p.UserInfoURL
				view.Scopes = p.Scopes
			}
			if view.Configured {
				view.ClientSecret = SecretMask
			}
		}
		out.Providers = append(out.Providers, view)
	}
	return out
}

// OAuthConfigInput is one save from the console.
type OAuthConfigInput struct {
	Enabled      *bool  `json:"enabled"`
	Provider     string `json:"provider"`
	ProviderOn   *bool  `json:"provider_enabled"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	AuthURL      string `json:"auth_url"`
	TokenURL     string `json:"token_url"`
	UserInfoURL  string `json:"user_info_url"`
	Scopes       string `json:"scopes"`
	RedirectURL  string `json:"redirect_url"`
}

// ConfigureOAuth persists one provider (or just the global switch) and applies
// it to the running process, so no restart is needed.
func (s *Service) ConfigureOAuth(ctx context.Context, actorID uint64, in OAuthConfigInput) (OAuthAdminConfig, error) {
	if in.Enabled != nil {
		if err := s.upsertSetting(ctx, "oauth.enabled", strconv.FormatBool(*in.Enabled), actorID); err != nil {
			return OAuthAdminConfig{}, err
		}
	}
	if in.Provider == "" {
		if err := s.applyOAuthSettings(ctx); err != nil {
			return OAuthAdminConfig{}, err
		}
		s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "oauth.configure", TargetType: "system",
			Detail: fmt.Sprintf("global enabled=%v", in.Enabled != nil && *in.Enabled)})
		return s.OAuthAdminConfig(ctx), nil
	}

	preset, ok := oauthPreset(in.Provider)
	if !ok {
		return OAuthAdminConfig{}, Invalid("unknown oauth provider %q", in.Provider)
	}
	clientID := strings.TrimSpace(in.ClientID)
	if clientID != "" && len(clientID) > 200 {
		return OAuthAdminConfig{}, Invalid("client_id 过长")
	}
	apply := func(field, value string) error {
		if err := s.upsertSetting(ctx, s.oauthKey(in.Provider, field), value, actorID); err != nil {
			return err
		}
		return nil
	}
	if err := apply("client_id", clientID); err != nil {
		return OAuthAdminConfig{}, err
	}
	// Secret semantics match the rest of the console: empty or the mask keeps
	// what is stored, so an untouched form cannot wipe a working secret.
	if v := strings.TrimSpace(in.ClientSecret); v != "" && v != SecretMask {
		if len(v) > 300 {
			return OAuthAdminConfig{}, Invalid("client_secret 过长")
		}
		if enc, err := s.Cipher.Encrypt(v); err == nil && enc != "" {
			v = enc
		}
		if err := apply("client_secret", v); err != nil {
			return OAuthAdminConfig{}, err
		}
	}
	if err := apply("enabled", strconv.FormatBool(in.ProviderOn != nil && *in.ProviderOn)); err != nil {
		return OAuthAdminConfig{}, err
	}
	if preset.Key == "custom" {
		for field, v := range map[string]string{
			"auth_url": in.AuthURL, "token_url": in.TokenURL,
			"user_info_url": in.UserInfoURL, "scopes": in.Scopes,
		} {
			if err := apply(field, strings.TrimSpace(v)); err != nil {
				return OAuthAdminConfig{}, err
			}
		}
	}
	if err := apply("redirect_url", strings.TrimSpace(in.RedirectURL)); err != nil {
		return OAuthAdminConfig{}, err
	}
	if err := s.applyOAuthSettings(ctx); err != nil {
		return OAuthAdminConfig{}, err
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "oauth.configure", TargetType: "oauth",
		Detail: fmt.Sprintf("%s enabled=%v client_id_set=%v secret_kept=%v",
			in.Provider, in.ProviderOn != nil && *in.ProviderOn, clientID != "",
			strings.TrimSpace(in.ClientSecret) == "" || strings.TrimSpace(in.ClientSecret) == SecretMask)})
	return s.OAuthAdminConfig(ctx), nil
}

// oauthCallbackBase is the site root used to build provider callbacks.
func (s *Service) oauthCallbackBase() string {
	base := strings.TrimRight(s.settingString(context.Background(), "oauth.callback_base", ""), "/")
	if base != "" {
		return base
	}
	base = strings.TrimRight(s.Cfg.App.BaseURL, "/")
	return base
}

// oauthCallbackFor builds the exact URL to paste into the provider console.
func (s *Service) oauthCallbackFor(provider string) string {
	return s.oauthCallbackBase() + "/api/v1/oauth/" + provider + "/callback"
}

// applyOAuthSettings rebuilds the runtime OAuth config from persisted settings.
func (s *Service) applyOAuthSettings(ctx context.Context) error {
	next := config.OAuthConfig{Enabled: s.settingBool(ctx, "oauth.enabled", false),
		Providers: map[string]config.OAuthProvider{}}
	base := strings.TrimRight(s.settingString(ctx, "oauth.callback_base", ""), "/")
	if base == "" {
		base = strings.TrimRight(s.Cfg.App.BaseURL, "/")
	}
	next.CallbackURL = base + "/api/v1/oauth"
	for _, preset := range oauthPresets {
		p := config.OAuthProvider{
			Enabled:     s.settingBool(ctx, s.oauthKey(preset.Key, "enabled"), false),
			ClientID:    s.settingString(ctx, s.oauthKey(preset.Key, "client_id"), ""),
			AuthURL:     preset.AuthURL,
			TokenURL:    preset.TokenURL,
			UserInfoURL: preset.UserInfoURL,
			Scopes:      preset.Scopes,
			RedirectURL: s.settingString(ctx, s.oauthKey(preset.Key, "redirect_url"), ""),
		}
		if secret := s.settingString(ctx, s.oauthKey(preset.Key, "client_secret"), ""); secret != "" {
			if dec, err := s.Cipher.Decrypt(secret); err == nil && dec != "" {
				p.ClientSecret = dec
			} else {
				p.ClientSecret = secret
			}
		}
		if preset.Key == "custom" {
			p.AuthURL = s.settingString(ctx, s.oauthKey(preset.Key, "auth_url"), "")
			p.TokenURL = s.settingString(ctx, s.oauthKey(preset.Key, "token_url"), "")
			p.UserInfoURL = s.settingString(ctx, s.oauthKey(preset.Key, "user_info_url"), "")
			p.Scopes = s.settingString(ctx, s.oauthKey(preset.Key, "scopes"), "")
		}
		next.Providers[preset.Key] = p
	}
	s.oauthMu.Lock()
	s.Cfg.OAuth = next
	s.oauthMu.Unlock()
	return nil
}

// oauthConfig returns a copy under the lock so request handlers never race a
// console save.
func (s *Service) oauthConfig() config.OAuthConfig {
	s.oauthMu.RLock()
	defer s.oauthMu.RUnlock()
	out := s.Cfg.OAuth
	out.Providers = make(map[string]config.OAuthProvider, len(s.Cfg.OAuth.Providers))
	for k, v := range s.Cfg.OAuth.Providers {
		out.Providers[k] = v
	}
	return out
}

func (s *Service) oauthProvider(name string) (config.OAuthProvider, bool) {
	cfg := s.oauthConfig()
	p, ok := cfg.Providers[name]
	return p, ok
}

// LoadOAuthSettings is called at boot so console settings win over env.
func (s *Service) LoadOAuthSettings(ctx context.Context) {
	if s.DB == nil || !s.DB.Migrator().HasTable("system_settings") {
		return
	}
	_ = s.applyOAuthSettings(ctx)
}
