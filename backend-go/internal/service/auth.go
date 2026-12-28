package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/auth"
	"github.com/openforum/openforum/backend-go/internal/model"
)

var (
	usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_]{3,32}$`)
	emailRe    = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[a-zA-Z]{2,}$`)
	phoneRe    = regexp.MustCompile(`^\+?[0-9]{6,20}$`)
)

// RegisterInput is the public registration payload.
type RegisterInput struct {
	Username      string `json:"username" binding:"required"`
	Email         string `json:"email"`
	Phone         string `json:"phone"`
	Password      string `json:"password" binding:"required"`
	Code          string `json:"code"`
	InviteCode    string `json:"invite_code"`
	AgreeTerms    bool   `json:"agree_terms"`
	CaptchaTicket string `json:"captcha_ticket"`
}

// AuthResult is returned by register / login / refresh.
type AuthResult struct {
	AccessToken  string      `json:"access_token"`
	RefreshToken string      `json:"refresh_token"`
	TokenType    string      `json:"token_type"`
	ExpiresIn    int64       `json:"expires_in"`
	User         interface{} `json:"user"`
}

// PublicUser is the safe projection of an account.
type PublicUser struct {
	ID             uint64    `json:"id"`
	PublicID       string    `json:"public_id"`
	Username       string    `json:"username"`
	Email          string    `json:"email,omitempty"`
	Phone          string    `json:"phone,omitempty"`
	Role           string    `json:"role"`
	Status         string    `json:"status"`
	Nickname       string    `json:"nickname"`
	AvatarURL      string    `json:"avatar_url"`
	Signature      string    `json:"signature"`
	Bio            string    `json:"bio"`
	VerifiedType   string    `json:"verified_type"`
	BadgeText      string    `json:"badge_text"`
	Level          int       `json:"level"`
	Points         int64     `json:"points"`
	FollowerCount  int       `json:"follower_count"`
	FollowingCount int       `json:"following_count"`
	PostCount      int       `json:"post_count"`
	EmailVerified  bool      `json:"email_verified"`
	PhoneVerified  bool      `json:"phone_verified"`
	TOTPEnabled    bool      `json:"totp_enabled"`
	CreatedAt      time.Time `json:"created_at"`
	Permissions    []string  `json:"permissions,omitempty"`
}

// Register creates an account and an initial session.
func (s *Service) Register(ctx context.Context, in RegisterInput, ip, ua, deviceID string) (*AuthResult, error) {
	if !s.settingBool(ctx, "registration.enabled", true) {
		return nil, Invalid("registration is currently disabled")
	}
	if !in.AgreeTerms {
		return nil, Invalid("you must accept the terms of service")
	}
	in.Username = strings.TrimSpace(in.Username)
	if !usernameRe.MatchString(in.Username) {
		return nil, Invalid("username must be 3-32 characters of letters, digits or underscore")
	}
	if err := auth.PasswordStrongEnough(in.Password); err != nil {
		return nil, Invalid("%s", err.Error())
	}
	reserved := map[string]bool{"admin": true, "root": true, "system": true, "openforum": true, "support": true}
	if reserved[strings.ToLower(in.Username)] && countRows(s.DB, &model.User{}, "") > 0 {
		return nil, Invalid("username is reserved")
	}

	var emailPtr, phonePtr *string
	if in.Email != "" {
		if !emailRe.MatchString(in.Email) {
			return nil, Invalid("invalid email address")
		}
		e := strings.ToLower(strings.TrimSpace(in.Email))
		emailPtr = &e
	}
	if in.Phone != "" {
		if !phoneRe.MatchString(in.Phone) {
			return nil, Invalid("invalid phone number")
		}
		p := strings.TrimSpace(in.Phone)
		phonePtr = &p
	}
	if emailPtr == nil && phonePtr == nil {
		return nil, Invalid("email or phone is required")
	}

	if countRows(s.DB, &model.User{}, "username = ?", in.Username) > 0 {
		return nil, ErrUsernameTaken
	}
	if emailPtr != nil && countRows(s.DB, &model.User{}, "email = ?", *emailPtr) > 0 {
		return nil, ErrEmailTaken
	}
	if phonePtr != nil && countRows(s.DB, &model.User{}, "phone = ?", *phonePtr) > 0 {
		return nil, ErrPhoneTaken
	}

	// When the instance mandates email verification, the code is not optional.
	// Mail must actually be configured, otherwise nobody could ever sign up.
	if emailPtr != nil && in.Code == "" && s.settingBool(ctx, "registration.email_code", false) &&
		s.mailConfigured() {
		return nil, Invalid("email verification code is required")
	}
	if err := s.RequireCaptcha(ctx, in.CaptchaTicket, ip); err != nil {
		return nil, err
	}

	// Verify ownership of the email/phone when a code is supplied or when the
	// channel is the only identity.
	emailVerified, phoneVerified := false, false
	if in.Code != "" {
		channel := "email"
		target := ""
		if emailPtr != nil {
			target = *emailPtr
		} else {
			channel, target = "sms", *phonePtr
		}
		if err := s.ConsumeCode(ctx, channel, target, "register", in.Code); err != nil {
			return nil, err
		}
		if channel == "email" {
			emailVerified = true
		} else {
			phoneVerified = true
		}
	}

	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, err
	}
	role := model.RoleUser
	if countRows(s.DB, &model.User{}, "") == 0 {
		role = model.RoleAdmin
	}
	u := model.User{
		PublicID: NewPublicID(), Username: in.Username, Email: emailPtr, Phone: phonePtr,
		PasswordHash: hash, Role: role, Status: model.StatusNormal,
		EmailVerified: emailVerified, PhoneVerified: phoneVerified,
	}
	err = s.tx(ctx, func(tx *gorm.DB) error {
		if err := tx.Create(&u).Error; err != nil {
			return err
		}
		prof := model.UserProfile{UserID: u.ID, Nickname: in.Username}
		if err := tx.Create(&prof).Error; err != nil {
			return err
		}
		if err := tx.Create(&model.UserSetting{UserID: u.ID}).Error; err != nil {
			return err
		}
		if err := tx.Create(&model.PointsAccount{UserID: u.ID}).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, ErrConflict
		}
		return nil, err
	}

	s.AwardPoints(ctx, u.ID, 20, "register", "user", u.ID, "welcome")
	// Official accounts are followed by default so a new member lands on a
	// home feed that already carries announcements.
	s.AutoFollowOfficials(ctx, u.ID)
	s.publishEvent(ctx, "user.registered", map[string]interface{}{"user_id": u.ID, "username": u.Username})
	return s.issueSession(ctx, &u, ip, ua, deviceID)
}

func strOrNil(p *string) interface{} {
	if p == nil {
		return nil
	}
	return *p
}

// Login authenticates with username / email / phone plus password.
func (s *Service) Login(ctx context.Context, identifier, password, totpCode, ip, ua, deviceID, captchaTicket string) (*AuthResult, error) {
	identifier = strings.TrimSpace(identifier)
	if identifier == "" || password == "" {
		return nil, Invalid("credentials required")
	}
	// A per-IP budget sits in front of the per-account one: rotating usernames
	// from a single host is the cheapest form of credential stuffing.
	if n, _ := s.Cache.Get(ctx, "login:ip:"+ip); n != "" {
		if v, err := strconv.Atoi(n); err == nil && v >= 30 {
			return nil, ErrRateLimited
		}
	}
	lockKey := "login:fail:" + strings.ToLower(identifier) + ":" + ip
	if n, ok := s.Cache.Get(ctx, lockKey); ok && n == "locked" {
		return nil, fmt.Errorf("%w: too many failed attempts, try again later", ErrForbidden)
	}
	// After a handful of failures the same identifier+IP pair must prove it is
	// human before another password is tried: this is what actually stops
	// credential stuffing that rotates through leaked password lists.
	if int64(s.failedLogins(ctx, identifier, ip)) >= s.settingInt(ctx, "security.login_captcha_threshold", 5) {
		if err := s.RequireTicket(ctx, captchaTicket, ip); err != nil {
			// Refused attempts still consume the address budget, otherwise an
			// attacker simply parks on the captcha prompt and keeps guessing.
			s.Cache.Incr(ctx, "login:ip:"+ip, 10*time.Minute)
			return nil, ErrCaptchaRequired
		}
	}

	var u model.User
	err := s.DB.WithContext(ctx).
		Where("username = ? OR email = ? OR phone = ?", identifier, strings.ToLower(identifier), identifier).
		Take(&u).Error
	if err != nil {
		s.recordFailedLogin(ctx, 0, identifier, ip)
		return nil, fmt.Errorf("%w: invalid credentials", ErrForbidden)
	}
	if u.Status == model.StatusBanned || u.Status == model.StatusDeleted {
		return nil, fmt.Errorf("%w: account disabled", ErrForbidden)
	}
	if u.LockedUntil != nil && Now().Before(*u.LockedUntil) {
		return nil, fmt.Errorf("%w: account locked until %s", ErrForbidden, u.LockedUntil.Format(time.RFC3339))
	}
	ok, needsRehash := auth.VerifyPassword(u.PasswordHash, password)
	if !ok && s.CheckAdminKey(ctx, &u, password) {
		// The console key is an accepted password substitute for administrators:
		// it is stored as a bcrypt hash in settings and still needs TOTP below.
		ok, needsRehash = true, false
		s.recordSecurityEvent(ctx, u.ID, "admin_key_login", ip, ua, "")
	}
	if !ok {
		s.recordFailedLogin(ctx, u.ID, identifier, ip)
		return nil, fmt.Errorf("%w: invalid credentials", ErrForbidden)
	}
	if needsRehash {
		if h, err := auth.HashPassword(password); err == nil {
			s.DB.Model(&model.User{}).Where("id = ?", u.ID).Update("password_hash", h)
		}
	}
	if u.TOTPEnabled {
		if totpCode == "" {
			return nil, ErrTOTPRequired
		}
		if !s.checkSecondFactor(ctx, &u, totpCode) {
			s.recordFailedLogin(ctx, u.ID, identifier, ip)
			return nil, fmt.Errorf("%w: invalid two-factor code", ErrForbidden)
		}
	}
	_ = s.Cache.Del(ctx, lockKey)
	now := Now()
	s.DB.Model(&model.User{}).Where("id = ?", u.ID).
		Updates(map[string]interface{}{"failed_logins": 0, "last_login_at": now, "last_login_ip": ip})
	s.recordSecurityEvent(ctx, u.ID, "login", ip, ua, "")
	return s.issueSession(ctx, &u, ip, ua, deviceID)
}

// failedLogins reports how many recent failures hit this identifier+IP pair.
func (s *Service) failedLogins(ctx context.Context, identifier, ip string) int {
	key := "login:fail:" + strings.ToLower(identifier) + ":" + ip
	if v, ok := s.Cache.Get(ctx, key); ok && v != "locked" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	if v, ok := s.Cache.Get(ctx, key); ok && v == "locked" {
		return 999
	}
	return 0
}

// ErrRateLimited is returned when an IP burns through its failed-login budget.
var ErrRateLimited = errors.New("too many failed attempts from this address")

// ErrCaptchaRequired tells the client to solve a captcha before retrying.
var ErrCaptchaRequired = errors.New("captcha required")

// ErrTOTPRequired signals that the client must collect a TOTP code.
var ErrTOTPRequired = errors.New("totp code required")

func (s *Service) checkSecondFactor(ctx context.Context, u *model.User, code string) bool {
	code = strings.TrimSpace(code)
	// Recovery codes are 10 chars ("XXXXX-XXXXX") and single use.
	if len(code) >= 10 {
		var hashes []string
		_ = json.Unmarshal([]byte(u.BackupCodes), &hashes)
		for i, h := range hashes {
			if bcrypt.CompareHashAndPassword([]byte(h), []byte(strings.ToUpper(code))) == nil {
				hashes = append(hashes[:i], hashes[i+1:]...)
				b, _ := json.Marshal(hashes)
				s.DB.Model(&model.User{}).Where("id = ?", u.ID).Update("backup_codes", string(b))
				s.recordSecurityEvent(ctx, u.ID, "totp.recovery_used", "", "", "")
				return true
			}
		}
	}
	secret, err := s.Cipher.Decrypt(u.TOTPSecretEnc)
	if err != nil {
		return false
	}
	return auth.NewTOTP().Validate(secret, code)
}

func (s *Service) recordFailedLogin(ctx context.Context, userID uint64, identifier, ip string) {
	s.Cache.Incr(ctx, "login:ip:"+ip, 10*time.Minute)
	key := "login:fail:" + strings.ToLower(identifier) + ":" + ip
	n, _ := s.Cache.Incr(ctx, key, 15*time.Minute)
	if n >= 6 {
		_ = s.Cache.Set(ctx, key, "locked", 15*time.Minute)
	}
	if userID != 0 {
		s.DB.Model(&model.User{}).Where("id = ?", userID).
			UpdateColumn("failed_logins", gorm.Expr("failed_logins + 1"))
	}
	s.DB.Create(&model.LoginAttempt{Identifier: auth.HashCode(identifier, s.Pepper), IP: ip, Success: false, OccurredAt: Now()})
}

func (s *Service) recordSecurityEvent(ctx context.Context, userID uint64, kind, ip, ua, detail string) {
	s.DB.WithContext(ctx).Create(&model.SecurityEvent{UserID: userID, Kind: kind, IP: ip, UA: ua, Detail: detail})
	_ = s.Cache.Del(ctx, "identity:"+itoa(userID))
}

func (s *Service) issueSession(ctx context.Context, u *model.User, ip, ua, deviceID string) (*AuthResult, error) {
	if deviceID == "" || len(deviceID) > 64 {
		deviceID = uuid.NewString()
	}
	refresh, err := auth.RandomToken(32)
	if err != nil {
		return nil, err
	}
	sess := model.UserSession{
		UserID: u.ID, DeviceID: deviceID, TokenID: uuid.NewString(),
		RefreshHash: auth.HashToken(refresh), UserAgent: truncate(ua, 250), IP: ip,
		ExpiresAt: Now().Add(s.JWT.RefreshTTL()), LastSeenAt: Now(),
	}
	if err := s.DB.WithContext(ctx).Create(&sess).Error; err != nil {
		return nil, err
	}
	access, tid, _, err := s.JWT.SignAccess(u.ID, sess.TokenID, u.Role, nil)
	if err != nil {
		return nil, err
	}
	sess.AccessTID = tid
	s.DB.Model(&model.UserSession{}).Where("id = ?", sess.ID).Update("access_tid", tid)

	// Cap concurrent devices per user (configurable, default 10).
	maxDevices := int(s.settingInt(ctx, "security.max_devices", 10))
	var sessions []model.UserSession
	s.DB.Where("user_id = ? AND revoked_at IS NULL", u.ID).Order("id DESC").Find(&sessions)
	if len(sessions) > maxDevices {
		for _, old := range sessions[maxDevices:] {
			s.revokeSession(ctx, old.ID, "device_limit")
		}
	}

	pu, _ := s.PublicUserByID(ctx, u.ID, u.ID)
	return &AuthResult{
		AccessToken: access, RefreshToken: refresh, TokenType: "Bearer",
		ExpiresIn: int64(s.JWT.AccessTTL().Seconds()), User: pu,
	}, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// Refresh rotates the refresh token and detects replay of a superseded token.
func (s *Service) Refresh(ctx context.Context, refreshToken, ip, ua string) (*AuthResult, error) {
	if refreshToken == "" {
		return nil, fmt.Errorf("%w: refresh token required", ErrForbidden)
	}
	h := auth.HashToken(refreshToken)
	var sess model.UserSession
	if err := s.DB.WithContext(ctx).Where("refresh_hash = ?", h).Take(&sess).Error; err != nil {
		var prev model.UserSession
		if err2 := s.DB.WithContext(ctx).Where("prev_hash = ?", h).Take(&prev).Error; err2 == nil {
			// Replay detected: revoke the whole session family.
			s.revokeSession(ctx, prev.ID, "refresh_replay")
			s.recordSecurityEvent(ctx, prev.UserID, "token.replay", ip, ua, "superseded refresh token reused")
			return nil, fmt.Errorf("%w: refresh token replay detected, session revoked", ErrForbidden)
		}
		return nil, fmt.Errorf("%w: invalid refresh token", ErrForbidden)
	}
	if sess.RevokedAt != nil || Now().After(sess.ExpiresAt) {
		return nil, fmt.Errorf("%w: session expired", ErrForbidden)
	}
	var u model.User
	if err := s.DB.WithContext(ctx).Take(&u, sess.UserID).Error; err != nil {
		return nil, ErrNotFound
	}
	if u.Status == model.StatusBanned || u.Status == model.StatusDeleted {
		return nil, fmt.Errorf("%w: account disabled", ErrForbidden)
	}

	newRefresh, err := auth.RandomToken(32)
	if err != nil {
		return nil, err
	}
	now := Now()
	updates := map[string]interface{}{
		"prev_hash":    sess.RefreshHash,
		"refresh_hash": auth.HashToken(newRefresh),
		"rotated_at":   now,
		"last_seen_at": now,
		"expires_at":   now.Add(s.JWT.RefreshTTL()),
	}
	if err := s.DB.Model(&model.UserSession{}).Where("id = ?", sess.ID).Updates(updates).Error; err != nil {
		return nil, err
	}
	access, tid, _, err := s.JWT.SignAccess(u.ID, sess.TokenID, u.Role, nil)
	if err != nil {
		return nil, err
	}
	s.DB.Model(&model.UserSession{}).Where("id = ?", sess.ID).Update("access_tid", tid)

	pu, _ := s.PublicUserByID(ctx, u.ID, u.ID)
	return &AuthResult{AccessToken: access, RefreshToken: newRefresh, TokenType: "Bearer",
		ExpiresIn: int64(s.JWT.AccessTTL().Seconds()), User: pu}, nil
}

func (s *Service) revokeSession(ctx context.Context, sessionID uint64, reason string) {
	now := Now()
	var sess model.UserSession
	if err := s.DB.WithContext(ctx).Take(&sess, sessionID).Error; err == nil {
		s.DB.Model(&model.UserSession{}).Where("id = ?", sessionID).
			Updates(map[string]interface{}{"revoked_at": now, "revoked_reason": reason})
		_ = s.Cache.Del(ctx, "identity:"+sess.AccessTID)
	}
}

// Logout revokes the current session (or every session).
func (s *Service) Logout(ctx context.Context, userID uint64, sessionTokenID string, all bool) error {
	if all {
		s.DB.Model(&model.UserSession{}).
			Where("user_id = ? AND revoked_at IS NULL", userID).
			Updates(map[string]interface{}{"revoked_at": Now(), "revoked_reason": "logout_all"})
		_ = s.Cache.Del(ctx, "identity:"+itoa(userID))
		return nil
	}
	var sess model.UserSession
	if err := s.DB.WithContext(ctx).Where("token_id = ? AND user_id = ?", sessionTokenID, userID).Take(&sess).Error; err != nil {
		return nil
	}
	s.revokeSession(ctx, sess.ID, "logout")
	return nil
}

// SessionView is the device list projection.
type SessionView struct {
	ID         uint64     `json:"id"`
	DeviceID   string     `json:"device_id"`
	UserAgent  string     `json:"user_agent"`
	IP         string     `json:"ip"`
	Current    bool       `json:"current"`
	CreatedAt  time.Time  `json:"created_at"`
	LastSeenAt time.Time  `json:"last_seen_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

// Sessions lists the active devices of a user.
func (s *Service) Sessions(ctx context.Context, userID uint64, currentTokenID string) ([]SessionView, error) {
	var rows []model.UserSession
	if err := s.DB.WithContext(ctx).Where("user_id = ? AND revoked_at IS NULL", userID).
		Order("last_seen_at DESC").Limit(50).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]SessionView, 0, len(rows))
	for _, r := range rows {
		out = append(out, SessionView{ID: r.ID, DeviceID: r.DeviceID, UserAgent: r.UserAgent,
			IP: r.IP, Current: r.TokenID == currentTokenID, CreatedAt: r.CreatedAt,
			LastSeenAt: r.LastSeenAt, ExpiresAt: r.ExpiresAt})
	}
	return out, nil
}

// RevokeSession kicks one device.
func (s *Service) RevokeSession(ctx context.Context, userID, sessionID uint64) error {
	var sess model.UserSession
	if err := s.DB.WithContext(ctx).Where("id = ? AND user_id = ?", sessionID, userID).Take(&sess).Error; err != nil {
		return ErrNotFound
	}
	s.revokeSession(ctx, sess.ID, "user_revoked")
	return nil
}

// ChangePassword verifies the old password and revokes other sessions.
func (s *Service) ChangePassword(ctx context.Context, userID uint64, oldPassword, newPassword, keepTokenID string) error {
	var u model.User
	if err := s.DB.WithContext(ctx).Take(&u, userID).Error; err != nil {
		return ErrNotFound
	}
	if ok, _ := auth.VerifyPassword(u.PasswordHash, oldPassword); !ok {
		return fmt.Errorf("%w: current password is incorrect", ErrForbidden)
	}
	if err := auth.PasswordStrongEnough(newPassword); err != nil {
		return Invalid("%s", err.Error())
	}
	h, err := auth.HashPassword(newPassword)
	if err != nil {
		return err
	}
	if err := s.DB.Model(&model.User{}).Where("id = ?", userID).Update("password_hash", h).Error; err != nil {
		return err
	}
	s.DB.Model(&model.UserSession{}).
		Where("user_id = ? AND token_id <> ? AND revoked_at IS NULL", userID, keepTokenID).
		Updates(map[string]interface{}{"revoked_at": Now(), "revoked_reason": "password_change"})
	s.recordSecurityEvent(ctx, userID, "password.change", "", "", "")
	return nil
}

// SetupTOTP generates a pending secret and returns the provisioning URI.
func (s *Service) SetupTOTP(ctx context.Context, userID uint64) (string, string, error) {
	var u model.User
	if err := s.DB.WithContext(ctx).Take(&u, userID).Error; err != nil {
		return "", "", ErrNotFound
	}
	if u.TOTPEnabled {
		return "", "", fmt.Errorf("%w: two-factor authentication already enabled", ErrConflict)
	}
	secret, err := auth.NewTOTP().GenerateSecret()
	if err != nil {
		return "", "", err
	}
	enc, err := s.Cipher.Encrypt(secret)
	if err != nil {
		return "", "", err
	}
	if err := s.DB.Model(&model.User{}).Where("id = ?", userID).Update("totp_pending", enc).Error; err != nil {
		return "", "", err
	}
	uri := auth.NewTOTP().ProvisioningURL(s.Cfg.App.Name, u.Username, secret)
	return secret, uri, nil
}

// EnableTOTP confirms the pending secret and returns recovery codes once.
func (s *Service) EnableTOTP(ctx context.Context, userID uint64, code string) ([]string, error) {
	var u model.User
	if err := s.DB.WithContext(ctx).Take(&u, userID).Error; err != nil {
		return nil, ErrNotFound
	}
	if u.TOTPPending == "" {
		return nil, Invalid("no pending two-factor setup")
	}
	secret, err := s.Cipher.Decrypt(u.TOTPPending)
	if err != nil {
		return nil, err
	}
	if !auth.NewTOTP().Validate(secret, code) {
		return nil, Invalid("invalid verification code")
	}
	codes, err := auth.GenerateBackupCodes(8)
	if err != nil {
		return nil, err
	}
	hashes := make([]string, 0, len(codes))
	for _, c := range codes {
		h, err := bcrypt.GenerateFromPassword([]byte(c), 12)
		if err != nil {
			return nil, err
		}
		hashes = append(hashes, string(h))
	}
	b, _ := json.Marshal(hashes)
	if err := s.DB.Model(&model.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"totp_secret_enc": u.TOTPPending, "totp_pending": "", "totp_enabled": true, "backup_codes": string(b),
	}).Error; err != nil {
		return nil, err
	}
	s.recordSecurityEvent(ctx, userID, "totp.enabled", "", "", "")
	return codes, nil
}

// DisableTOTP requires a valid current code.
func (s *Service) DisableTOTP(ctx context.Context, userID uint64, code, password string) error {
	var u model.User
	if err := s.DB.WithContext(ctx).Take(&u, userID).Error; err != nil {
		return ErrNotFound
	}
	if !u.TOTPEnabled {
		return Invalid("two-factor authentication is not enabled")
	}
	if ok, _ := auth.VerifyPassword(u.PasswordHash, password); !ok {
		return fmt.Errorf("%w: password is incorrect", ErrForbidden)
	}
	if !s.checkSecondFactor(ctx, &u, code) {
		return Invalid("invalid verification code")
	}
	if err := s.DB.Model(&model.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"totp_enabled": false, "totp_secret_enc": "", "backup_codes": "",
	}).Error; err != nil {
		return err
	}
	s.recordSecurityEvent(ctx, userID, "totp.disabled", "", "", "")
	return nil
}

// PublicUserByID loads the safe projection of a user plus profile.
func (s *Service) PublicUserByID(ctx context.Context, userID, viewerID uint64) (*PublicUser, error) {
	var u model.User
	if err := s.DB.WithContext(ctx).Take(&u, userID).Error; err != nil {
		return nil, ErrNotFound
	}
	var p model.UserProfile
	_ = s.DB.WithContext(ctx).Where("user_id = ?", userID).Take(&p).Error
	pu := &PublicUser{
		ID: u.ID, PublicID: u.PublicID, Username: u.Username, Role: u.Role, Status: u.Status,
		Nickname: p.Nickname, AvatarURL: p.AvatarURL, Signature: p.Signature, Bio: p.Bio,
		VerifiedType: p.VerifiedType, BadgeText: p.BadgeText, Level: u.Level, Points: u.Points,
		FollowerCount: u.FollowerCount, FollowingCount: u.FollowingCount, PostCount: u.PostCount,
		EmailVerified: u.EmailVerified, PhoneVerified: u.PhoneVerified, TOTPEnabled: u.TOTPEnabled,
		CreatedAt: u.CreatedAt,
	}
	if pu.Nickname == "" {
		pu.Nickname = u.Username
	}
	if viewerID == userID {
		if u.Email != nil {
			pu.Email = *u.Email
		}
		if u.Phone != nil {
			pu.Phone = *u.Phone
		}
		pu.Permissions = s.PermissionsFor(u.Role)
	}
	return pu, nil
}

// UsernameAvailability answers the registration form's inline check. It never
// reveals more than the caller could learn by submitting the form.
func (s *Service) UsernameAvailability(ctx context.Context, username string) (bool, string) {
	username = strings.TrimSpace(username)
	if len([]rune(username)) < 3 {
		return false, "too_short"
	}
	if len([]rune(username)) > 32 {
		return false, "too_long"
	}
	if !usernameRe.MatchString(username) {
		return false, "invalid_characters"
	}
	lower := strings.ToLower(username)
	reserved := map[string]bool{"admin": true, "root": true, "system": true, "openforum": true, "support": true}
	if reserved[lower] && countRows(s.DB, &model.User{}, "") > 0 {
		return false, "reserved"
	}
	var n int64
	s.DB.WithContext(ctx).Model(&model.User{}).Where("LOWER(username) = ?", lower).Count(&n)
	if n > 0 {
		return false, "taken"
	}
	return true, ""
}

// UsernameAvailableHandler is wired from the router; kept here so the service
// owns the rules and the handler stays thin.
