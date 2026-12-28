package service

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// Admin keys exist for one reason: a freshly installed instance must be
// recoverable without guessing what password the wizard used, and without
// shell access to the database. The server prints the key once at install and
// `openforum admin-key --rotate` can mint a new one later.
//
// Only the bcrypt hash is stored, the plaintext never touches the database.
// The key is accepted as the password for the configured administrator account
// and still requires the second factor when that account has TOTP enabled.
const (
	settingAdminKeyHash     = "admin.key_hash"
	settingAdminKeyUsername = "admin.key_username"
	settingAdminKeyCreated  = "admin.key_created_at"
)

// adminKeyAlphabet drops look-alikes (0/O, 1/l/I) so the key survives being
// read off a terminal and typed into a phone.
const adminKeyAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// AdminKeyInfo is what the console may see: never the key or its hash.
type AdminKeyInfo struct {
	Configured bool   `json:"configured"`
	Username   string `json:"username"`
	CreatedAt  string `json:"created_at"`
}

func generateAdminKey() (string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	out := make([]byte, len(raw))
	for i, b := range raw {
		out[i] = adminKeyAlphabet[int(b)%len(adminKeyAlphabet)]
	}
	// Grouped 5×4: easier to dictate, same entropy.
	return fmt.Sprintf("%s-%s-%s-%s", out[0:5], out[5:10], out[10:15], out[15:20]), nil
}

// AdminKeyInfo reports whether a key is armed and for whom.
func (s *Service) AdminKeyInfo(ctx context.Context) AdminKeyInfo {
	return AdminKeyInfo{
		Configured: s.settingString(ctx, settingAdminKeyHash, "") != "",
		Username:   s.settingString(ctx, settingAdminKeyUsername, ""),
		CreatedAt:  s.settingString(ctx, settingAdminKeyCreated, ""),
	}
}

// RotateAdminKey mints a new key for username and returns the plaintext exactly
// once. Callers must show it immediately; it cannot be read back.
func (s *Service) RotateAdminKey(ctx context.Context, actorID uint64, username string) (string, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		username = "admin"
	}
	var u model.User
	if err := s.DB.WithContext(ctx).Where("username = ?", username).Take(&u).Error; err != nil {
		return "", ErrNotFound
	}
	if u.Role != model.RoleAdmin {
		return "", Invalid("管理密钥只能绑定管理员账号")
	}
	key, err := generateAdminKey()
	if err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(key), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	for k, v := range map[string]string{
		settingAdminKeyHash:     string(hash),
		settingAdminKeyUsername: u.Username,
		settingAdminKeyCreated:  Now().Format(time.RFC3339),
	} {
		if err := s.upsertSetting(ctx, k, v, actorID); err != nil {
			return "", err
		}
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "admin.key.rotate",
		TargetType: "user", TargetID: u.ID, Detail: u.Username})
	return key, nil
}

// EnsureAdminKey generates a key only when none exists yet; used by install so
// a re-run does not silently invalidate a key the operator wrote down.
func (s *Service) EnsureAdminKey(ctx context.Context, actorID uint64, username string) (string, bool) {
	if s.settingString(ctx, settingAdminKeyHash, "") != "" {
		return "", false
	}
	key, err := s.RotateAdminKey(ctx, actorID, username)
	if err != nil {
		return "", false
	}
	return key, true
}

// CheckAdminKey reports whether candidate is the armed key for this user.
func (s *Service) CheckAdminKey(ctx context.Context, u *model.User, candidate string) bool {
	if candidate == "" || u == nil || u.Role != model.RoleAdmin {
		return false
	}
	hash := s.settingString(ctx, settingAdminKeyHash, "")
	if hash == "" {
		return false
	}
	if !strings.EqualFold(s.settingString(ctx, settingAdminKeyUsername, ""), u.Username) {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(candidate)) == nil
}

// ClearAdminKey disarms the key, e.g. after the operator set a real password.
func (s *Service) ClearAdminKey(ctx context.Context, actorID uint64) error {
	for _, k := range []string{settingAdminKeyHash, settingAdminKeyUsername, settingAdminKeyCreated} {
		if err := s.upsertSetting(ctx, k, "", actorID); err != nil {
			return err
		}
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "admin.key.clear", TargetType: "system"})
	return nil
}
