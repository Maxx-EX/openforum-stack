package service

import (
	"context"
	"strings"
	"time"

	"github.com/openforum/openforum/backend-go/internal/auth"
	"github.com/openforum/openforum/backend-go/internal/model"
)

// APIKeyInput creates a token. Scopes are permission names ("post.create") or
// wildcards ("post.*", "*"); an empty scope list means the token may only read.
type APIKeyInput struct {
	Name        string   `json:"name"`
	Scopes      []string `json:"scopes"`
	ExpiresDays int      `json:"expires_days"`
	IPWhitelist string   `json:"ip_whitelist"`
}

// APIKeyView hides the hash and only ever exposes the plaintext once, at
// creation time.
type APIKeyView struct {
	ID          uint64     `json:"id"`
	Name        string     `json:"name"`
	Prefix      string     `json:"prefix"`
	Scopes      []string   `json:"scopes"`
	IPWhitelist string     `json:"ip_whitelist"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	CallCount   int64      `json:"call_count"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	Plaintext   string     `json:"key,omitempty"`
}

const maxAPIKeysPerUser = 20

// CreateAPIKey mints a token and returns its plaintext exactly once.
func (s *Service) CreateAPIKey(ctx context.Context, userID uint64, in APIKeyInput) (*APIKeyView, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, Invalid("name is required")
	}
	if len(in.Name) > 80 {
		return nil, Invalid("name too long")
	}
	var count int64
	if err := s.DB.WithContext(ctx).Model(&model.APIKey{}).
		Where("user_id = ? AND revoked_at IS NULL", userID).Count(&count).Error; err != nil {
		return nil, err
	}
	if count >= maxAPIKeysPerUser {
		return nil, Invalid("too many active tokens, revoke one first")
	}
	scopes := make([]string, 0, len(in.Scopes))
	for _, sc := range in.Scopes {
		sc = strings.TrimSpace(sc)
		if sc != "" {
			scopes = append(scopes, sc)
		}
	}
	var expires *time.Time
	if in.ExpiresDays > 0 {
		t := time.Now().UTC().AddDate(0, 0, in.ExpiresDays)
		expires = &t
	}
	token := "ofk_" + RandomKey(24)
	prefix := token
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	key := model.APIKey{
		UserID: userID, Name: in.Name, Prefix: prefix,
		KeyHash: auth.HashToken(token), Scopes: strings.Join(scopes, ","),
		IPWhitelist: strings.TrimSpace(in.IPWhitelist), ExpiresAt: expires,
	}
	if err := s.DB.WithContext(ctx).Create(&key).Error; err != nil {
		return nil, err
	}
	return &APIKeyView{
		ID: key.ID, Name: key.Name, Prefix: key.Prefix, Scopes: scopes,
		IPWhitelist: key.IPWhitelist, ExpiresAt: key.ExpiresAt,
		CreatedAt: key.CreatedAt, Plaintext: token,
	}, nil
}

// ListAPIKeys returns the caller's tokens without any secret material.
func (s *Service) ListAPIKeys(ctx context.Context, userID uint64) ([]APIKeyView, error) {
	var rows []model.APIKey
	if err := s.DB.WithContext(ctx).Where("user_id = ?", userID).
		Order("id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]APIKeyView, 0, len(rows))
	for _, k := range rows {
		out = append(out, APIKeyView{
			ID: k.ID, Name: k.Name, Prefix: k.Prefix,
			Scopes: splitScopes(k.Scopes), IPWhitelist: k.IPWhitelist,
			ExpiresAt: k.ExpiresAt, LastUsedAt: k.LastUsedAt,
			CallCount: k.CallCount, RevokedAt: k.RevokedAt, CreatedAt: k.CreatedAt,
		})
	}
	return out, nil
}

// RevokeAPIKey marks a token dead; it cannot be undone.
func (s *Service) RevokeAPIKey(ctx context.Context, userID, id uint64) error {
	res := s.DB.WithContext(ctx).Model(&model.APIKey{}).
		Where("id = ? AND user_id = ? AND revoked_at IS NULL", id, userID).
		Update("revoked_at", time.Now().UTC())
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		var exists int64
		if err := s.DB.WithContext(ctx).Model(&model.APIKey{}).
			Where("id = ? AND user_id = ?", id, userID).Count(&exists).Error; err != nil {
			return err
		}
		if exists == 0 {
			return ErrNotFound
		}
	}
	return nil
}

func splitScopes(raw string) []string {
	out := []string{}
	for _, part := range strings.Split(raw, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}
