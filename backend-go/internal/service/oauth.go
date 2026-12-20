package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/config"
	"github.com/openforum/openforum/backend-go/internal/model"
)

// OAuthProviderInfo describes an enabled provider to the frontend.
type OAuthProviderInfo struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// OAuthProviders lists providers that are configured and enabled.
func (s *Service) OAuthProviders(ctx context.Context) []OAuthProviderInfo {
	out := []OAuthProviderInfo{}
	if !s.Cfg.ModuleEnabled("oauth") || !s.Cfg.OAuth.Enabled {
		return out
	}
	for name, p := range s.Cfg.OAuth.Providers {
		if p.Enabled && p.ClientID != "" {
			out = append(out, OAuthProviderInfo{Name: name,
				URL: fmt.Sprintf("/api/v1/oauth/%s/start", name)})
		}
	}
	return out
}

// StartOAuth creates the state/PKCE pair and returns the provider redirect URL.
func (s *Service) StartOAuth(ctx context.Context, provider, redirectTo string) (string, error) {
	p, ok := s.Cfg.OAuth.Providers[provider]
	if !ok || !p.Enabled || p.ClientID == "" {
		return "", fmt.Errorf("%w: provider %s is not configured", ErrNotConfigured, provider)
	}
	state := RandomKey(24)
	verifier := RandomKey(48)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	// Only allow same-site relative redirects to avoid an open redirect.
	if redirectTo == "" || !strings.HasPrefix(redirectTo, "/") || strings.HasPrefix(redirectTo, "//") {
		redirectTo = "/"
	}
	row := model.OAuthState{State: state, Provider: provider, CodeVerifier: verifier,
		RedirectTo: redirectTo, ExpiresAt: Now().Add(10 * time.Minute)}
	if err := s.DB.WithContext(ctx).Create(&row).Error; err != nil {
		return "", err
	}
	u, err := url.Parse(p.AuthURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("client_id", p.ClientID)
	q.Set("redirect_uri", s.oauthCallback(provider))
	q.Set("response_type", "code")
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	if p.Scopes != "" {
		q.Set("scope", p.Scopes)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (s *Service) oauthCallback(provider string) string {
	base := strings.TrimRight(s.Cfg.OAuth.CallbackURL, "/")
	p := s.Cfg.OAuth.Providers[provider]
	if p.RedirectURL != "" {
		return p.RedirectURL
	}
	return base + "/" + provider + "/callback"
}

// OAuthResult is returned to the browser after a successful callback.
type OAuthResult struct {
	RedirectTo string
	Tokens     *AuthResult
	Profile    *PublicUser
}

// CompleteOAuth exchanges the code and logs the user in, creating an account
// when the provider identity is new.
func (s *Service) CompleteOAuth(ctx context.Context, provider, code, state, ip, ua string) (*OAuthResult, error) {
	p, ok := s.Cfg.OAuth.Providers[provider]
	if !ok || !p.Enabled {
		return nil, fmt.Errorf("%w: provider is not configured", ErrNotConfigured)
	}
	var st model.OAuthState
	if err := s.DB.WithContext(ctx).Where("state = ? AND provider = ?", state, provider).Take(&st).Error; err != nil {
		return nil, Invalid("invalid or expired oauth state")
	}
	// Single use.
	s.DB.WithContext(ctx).Delete(&model.OAuthState{}, st.ID)
	if Now().After(st.ExpiresAt) {
		return nil, Invalid("oauth state expired")
	}

	info, err := s.exchangeOAuthCode(ctx, provider, p, code, st.CodeVerifier)
	if err != nil {
		return nil, err
	}
	if info.UID == "" {
		return nil, fmt.Errorf("provider returned no user id")
	}
	var acct model.OAuthAccount
	err = s.DB.WithContext(ctx).Where("provider = ? AND provider_uid = ?", provider, info.UID).Take(&acct).Error
	var user model.User
	if err == nil {
		if err := s.DB.WithContext(ctx).Take(&user, acct.UserID).Error; err != nil {
			return nil, ErrNotFound
		}
		s.DB.WithContext(ctx).Model(&model.OAuthAccount{}).Where("id = ?", acct.ID).
			Update("last_used_at", Now())
	} else if err == gorm.ErrRecordNotFound {
		user, err = s.createOAuthUser(ctx, provider, info)
		if err != nil {
			return nil, err
		}
		acct = model.OAuthAccount{UserID: user.ID, Provider: provider, ProviderUID: info.UID,
			Nickname: info.Nickname, AvatarURL: info.Avatar, RawProfile: truncate(info.Raw, 4000),
			LastUsedAt: Now()}
		if err := s.DB.WithContext(ctx).Create(&acct).Error; err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	if user.Status == model.StatusBanned || user.Status == model.StatusLocked {
		return nil, fmt.Errorf("%w: account is not permitted to sign in", ErrForbidden)
	}
	tokens, err := s.issueSession(ctx, &user, ip, ua, "")
	if err != nil {
		return nil, err
	}
	pub, _ := s.PublicUserByID(ctx, user.ID, user.ID)
	s.Audit(ctx, AuditEvent{ActorID: user.ID, Action: "auth.oauth_login", TargetType: "user",
		TargetID: user.ID, Detail: provider, IP: ip})
	return &OAuthResult{RedirectTo: st.RedirectTo, Tokens: tokens, Profile: pub}, nil
}

type oauthUserInfo struct {
	UID      string
	Nickname string
	Avatar   string
	Email    string
	Raw      string
}

func (s *Service) exchangeOAuthCode(ctx context.Context, provider string, p config.OAuthProvider, code, verifier string) (*oauthUserInfo, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("client_id", p.ClientID)
	form.Set("client_secret", p.ClientSecret)
	form.Set("redirect_uri", s.oauthCallback(provider))
	form.Set("code_verifier", verifier)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("token exchange failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("token endpoint returned %d", resp.StatusCode)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &tok); err != nil || tok.AccessToken == "" {
		return nil, fmt.Errorf("token response missing access_token")
	}

	ureq, err := http.NewRequestWithContext(ctx, http.MethodGet, p.UserInfoURL, nil)
	if err != nil {
		return nil, err
	}
	ureq.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	ureq.Header.Set("Accept", "application/json")
	uresp, err := client.Do(ureq)
	if err != nil {
		return nil, fmt.Errorf("userinfo request failed: %w", err)
	}
	defer uresp.Body.Close()
	ubody, _ := io.ReadAll(io.LimitReader(uresp.Body, 1<<20))
	if uresp.StatusCode >= 300 {
		return nil, fmt.Errorf("userinfo returned %d", uresp.StatusCode)
	}
	return parseOAuthProfile(provider, ubody)
}

// parseOAuthProfile normalises the differing provider payload shapes.
func parseOAuthProfile(provider string, body []byte) (*oauthUserInfo, error) {
	var raw map[string]interface{}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("invalid userinfo payload")
	}
	get := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := raw[k]; ok {
				switch t := v.(type) {
				case string:
					return t
				case float64:
					return fmt.Sprintf("%.0f", t)
				}
			}
		}
		return ""
	}
	info := &oauthUserInfo{Raw: string(body)}
	switch provider {
	case "github":
		info.UID = get("id", "node_id")
		info.Nickname = get("login", "name")
		info.Avatar = get("avatar_url")
		info.Email = get("email")
	case "google":
		info.UID = get("sub")
		info.Nickname = get("name", "email")
		info.Avatar = get("picture")
		info.Email = get("email")
	case "gitlab":
		info.UID = get("id", "username")
		info.Nickname = get("username", "name")
		info.Avatar = get("avatar_url")
		info.Email = get("email")
	default:
		// Generic OIDC style payload.
		info.UID = get("sub", "id", "openid", "unionid")
		info.Nickname = get("name", "nickname", "preferred_username")
		info.Avatar = get("picture", "avatar", "avatar_url")
		info.Email = get("email")
	}
	if info.UID == "" {
		return nil, fmt.Errorf("provider userinfo has no identifier")
	}
	if info.Nickname == "" {
		info.Nickname = provider + "_user"
	}
	return info, nil
}

// createOAuthUser provisions a local account for a new provider identity.
func (s *Service) createOAuthUser(ctx context.Context, provider string, info *oauthUserInfo) (model.User, error) {
	base := slugify(info.Nickname)
	if len(base) < 3 {
		base = provider + "user"
	}
	username := base
	for i := 1; i < 20; i++ {
		var n int64
		s.DB.WithContext(ctx).Model(&model.User{}).Where("username = ?", username).Count(&n)
		if n == 0 {
			break
		}
		username = fmt.Sprintf("%s%d", base, i)
	}
	var emailPtr *string
	if info.Email != "" {
		var n int64
		s.DB.WithContext(ctx).Model(&model.User{}).Where("email = ?", info.Email).Count(&n)
		if n == 0 {
			e := info.Email
			emailPtr = &e
		}
	}
	u := model.User{PublicID: NewPublicID(), Username: username, Email: emailPtr,
		Role: model.RoleUser, Status: model.StatusNormal, EmailVerified: emailPtr != nil, Level: 1}
	if err := s.DB.WithContext(ctx).Create(&u).Error; err != nil {
		return u, err
	}
	nickname := info.Nickname
	if len([]rune(nickname)) > 20 {
		nickname = string([]rune(nickname)[:20])
	}
	s.DB.WithContext(ctx).Create(&model.UserProfile{UserID: u.ID, Nickname: nickname,
		AvatarURL: info.Avatar, Modules: `["posts","about"]`})
	s.DB.WithContext(ctx).Create(&model.PointsAccount{UserID: u.ID})
	s.AwardPoints(ctx, u.ID, 20, "user.register", "user", u.ID, "")
	s.GrantBadge(ctx, u.ID, "newcomer")
	return u, nil
}

// BindOAuth attaches a provider identity to the signed-in account.
func (s *Service) BindOAuth(ctx context.Context, userID uint64, provider, code, state string) error {
	p, ok := s.Cfg.OAuth.Providers[provider]
	if !ok || !p.Enabled {
		return fmt.Errorf("%w: provider is not configured", ErrNotConfigured)
	}
	var st model.OAuthState
	if err := s.DB.WithContext(ctx).Where("state = ? AND provider = ?", state, provider).Take(&st).Error; err != nil {
		return Invalid("invalid oauth state")
	}
	s.DB.WithContext(ctx).Delete(&model.OAuthState{}, st.ID)
	info, err := s.exchangeOAuthCode(ctx, provider, p, code, st.CodeVerifier)
	if err != nil {
		return err
	}
	var n int64
	s.DB.WithContext(ctx).Model(&model.OAuthAccount{}).
		Where("provider = ? AND provider_uid = ?", provider, info.UID).Count(&n)
	if n > 0 {
		return fmt.Errorf("%w: this provider account is already linked", ErrConflict)
	}
	if err := s.DB.WithContext(ctx).Create(&model.OAuthAccount{UserID: userID, Provider: provider,
		ProviderUID: info.UID, Nickname: info.Nickname, AvatarURL: info.Avatar,
		LastUsedAt: Now()}).Error; err != nil {
		return err
	}
	s.Audit(ctx, AuditEvent{ActorID: userID, Action: "oauth.bind", TargetType: "user",
		TargetID: userID, Detail: provider})
	return nil
}

// UnbindOAuth removes a linked identity, refusing to strand the account.
func (s *Service) UnbindOAuth(ctx context.Context, userID uint64, provider string) error {
	var u model.User
	if err := s.DB.WithContext(ctx).Take(&u, userID).Error; err != nil {
		return ErrNotFound
	}
	var n int64
	s.DB.WithContext(ctx).Model(&model.OAuthAccount{}).Where("user_id = ?", userID).Count(&n)
	if n <= 1 && u.PasswordHash == "" {
		return Invalid("set a password before unlinking your last identity")
	}
	res := s.DB.WithContext(ctx).Where("user_id = ? AND provider = ?", userID, provider).
		Delete(&model.OAuthAccount{})
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	s.Audit(ctx, AuditEvent{ActorID: userID, Action: "oauth.unbind", TargetType: "user",
		TargetID: userID, Detail: provider})
	return nil
}

// OAuthAccounts lists linked providers for the settings page.
func (s *Service) OAuthAccounts(ctx context.Context, userID uint64) ([]model.OAuthAccount, error) {
	var rows []model.OAuthAccount
	if err := s.DB.WithContext(ctx).Where("user_id = ?", userID).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

var _ = rand.Read
var _ = time.Now
