package middleware

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/auth"
	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/store"
)

// Context keys shared by middleware and handlers.
const (
	CtxUserID    = "auth.user_id"
	CtxSessionID = "auth.session_id"
	CtxTokenID   = "auth.token_id"
	CtxRole      = "auth.role"
	CtxScopes    = "auth.scopes"
	CtxIdentity  = "auth.identity"
	CtxDeviceID  = "auth.device_id"
)

// Identity is the authenticated principal for one request.
type Identity struct {
	UserID    uint64   `json:"user_id"`
	PublicID  string   `json:"public_id"`
	Username  string   `json:"username"`
	Role      string   `json:"role"`
	Status    string   `json:"status"`
	SessionID string   `json:"session_id"`
	TokenID   string   `json:"token_id"`
	DeviceID  string   `json:"device_id"`
	Scopes    []string `json:"scopes,omitempty"`
	APIKeyID  uint64   `json:"api_key_id,omitempty"`
}

// IdentityFrom returns the identity attached by Auth, or a zero identity.
func IdentityFrom(c *gin.Context) Identity {
	if v, ok := c.Get(CtxIdentity); ok {
		if id, ok := v.(Identity); ok {
			return id
		}
	}
	return Identity{}
}

// Loader resolves identities from tokens with a short-lived cache.
type Loader struct {
	DB    *gorm.DB
	Cache store.Cache
	JWT   *auth.JWTService
}

// NewLoader builds an identity loader.
func NewLoader(db *gorm.DB, cache store.Cache, jwtSvc *auth.JWTService) *Loader {
	return &Loader{DB: db, Cache: cache, JWT: jwtSvc}
}

type cachedIdentity struct {
	ID        Identity  `json:"id"`
	TokenHash string    `json:"token_hash"`
	Expires   time.Time `json:"expires"`
}

// Resolve validates a bearer token and loads the account.
func (l *Loader) Resolve(token string) (Identity, error) {
	claims, err := l.JWT.Parse(token)
	if err != nil {
		if errors.Is(err, auth.ErrExpired) {
			return Identity{}, auth.ErrExpired
		}
		return Identity{}, auth.ErrInvalidToken
	}

	cacheKey := "identity:" + claims.TokenID
	if v, ok := l.Cache.Get(ctxBackground(), cacheKey); ok {
		var ci cachedIdentity
		if json.Unmarshal([]byte(v), &ci) == nil && ci.TokenHash == auth.HashToken(token) {
			return ci.ID, nil
		}
	}

	var user struct {
		ID       uint64
		PublicID string
		Username string
		Role     string
		Status   string
	}
	if err := l.DB.Model(&model.User{}).
		Select("id, public_id, username, role, status").
		Where("id = ? AND deleted_at IS NULL", claims.UserID).Take(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Identity{}, auth.ErrInvalidToken
		}
		return Identity{}, err
	}
	switch user.Status {
	case model.StatusBanned, model.StatusDeleted:
		return Identity{}, auth.ErrAccountDisabled
	case model.StatusLocked:
		return Identity{}, auth.ErrAccountLocked
	}

	var sess model.UserSession
	if claims.SessionID != "" {
		if err := l.DB.Select("id, revoked_at, expires_at, device_id, access_tid").
			Where("token_id = ?", claims.SessionID).Take(&sess).Error; err != nil {
			return Identity{}, auth.ErrSessionRevoked
		}
		if sess.RevokedAt != nil || time.Now().UTC().After(sess.ExpiresAt) {
			return Identity{}, auth.ErrSessionRevoked
		}
		if sess.AccessTID != "" && sess.AccessTID != claims.TokenID {
			// A refresh happened; this access token is superseded.
			return Identity{}, auth.ErrSessionRevoked
		}
	}

	id := Identity{
		UserID:    user.ID,
		PublicID:  user.PublicID,
		Username:  user.Username,
		Role:      user.Role,
		Status:    user.Status,
		SessionID: claims.SessionID,
		TokenID:   claims.TokenID,
		DeviceID:  sess.DeviceID,
		Scopes:    claims.Scopes,
	}
	if b, err := json.Marshal(cachedIdentity{ID: id, TokenHash: auth.HashToken(token), Expires: time.Now().Add(30 * time.Second)}); err == nil {
		_ = l.Cache.Set(ctxBackground(), cacheKey, string(b), 30*time.Second)
	}
	return id, nil
}

// Attach stores an identity in the request context.
func Attach(c *gin.Context, id Identity) {
	c.Set(CtxIdentity, id)
	c.Set(CtxUserID, id.UserID)
	c.Set(CtxSessionID, id.SessionID)
	c.Set(CtxTokenID, id.TokenID)
	c.Set(CtxRole, id.Role)
	c.Set(CtxScopes, id.Scopes)
}

// Auth requires a valid token.
func (l *Loader) Auth() gin.HandlerFunc {
	return func(c *gin.Context) {
		// APIKeyAuth runs earlier on the /api group; a key identity already
		// satisfies "signed in" without a bearer token.
		if existing := IdentityFrom(c); existing.UserID != 0 {
			c.Next()
			return
		}
		token := httpx.Bearer(c)
		if token == "" {
			httpx.Fail(c, httpx.CodeUnauthorized, "missing authorization token")
			return
		}
		id, err := l.Resolve(token)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrExpired):
				httpx.Fail(c, httpx.CodeTokenExpired, "access token expired")
			case errors.Is(err, auth.ErrAccountDisabled):
				httpx.Fail(c, httpx.CodeAccountLocked, "account disabled")
			case errors.Is(err, auth.ErrAccountLocked):
				httpx.Fail(c, httpx.CodeAccountLocked, "account temporarily locked")
			case errors.Is(err, auth.ErrSessionRevoked):
				httpx.Fail(c, httpx.CodeUnauthorized, "session revoked")
			default:
				httpx.Fail(c, httpx.CodeUnauthorized, "invalid token")
			}
			return
		}
		Attach(c, id)
		c.Next()
	}
}

// Optional attaches an identity when a token is present but never rejects.
func (l *Loader) Optional() gin.HandlerFunc {
	return func(c *gin.Context) {
		if token := httpx.Bearer(c); token != "" {
			if id, err := l.Resolve(token); err == nil {
				Attach(c, id)
			}
		}
		c.Next()
	}
}

// APIKeyAuth accepts an X-API-Key header as an alternative to JWT.
func (l *Loader) APIKeyAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := c.GetHeader("X-API-Key")
		if raw == "" {
			c.Next()
			return
		}
		prefix := raw
		if len(raw) > 12 {
			prefix = raw[:12]
		}
		var key model.APIKey
		if err := l.DB.Where("prefix = ?", prefix).Take(&key).Error; err != nil {
			httpx.Fail(c, httpx.CodeUnauthorized, "invalid api key")
			return
		}
		if auth.HashToken(raw) != key.KeyHash {
			httpx.Fail(c, httpx.CodeUnauthorized, "invalid api key")
			return
		}
		if key.RevokedAt != nil || (key.ExpiresAt != nil && time.Now().UTC().After(*key.ExpiresAt)) {
			httpx.Fail(c, httpx.CodeUnauthorized, "api key expired or revoked")
			return
		}
		if key.IPWhitelist != "" && !ipAllowed(c.ClientIP(), key.IPWhitelist) {
			httpx.Fail(c, httpx.CodeForbidden, "api key not allowed from this address")
			return
		}
		var user model.User
		if err := l.DB.Select("id, public_id, username, role, status").Take(&user, key.UserID).Error; err != nil {
			httpx.Fail(c, httpx.CodeUnauthorized, "api key owner missing")
			return
		}
		id := Identity{
			UserID: user.ID, PublicID: user.PublicID, Username: user.Username,
			Role: user.Role, Status: user.Status, APIKeyID: key.ID,
			Scopes: strings.Split(key.Scopes, ","),
		}
		Attach(c, id)
		// Best-effort usage accounting; a failed update must not block the call.
		now := time.Now().UTC()
		_ = l.DB.Model(&model.APIKey{}).Where("id = ?", key.ID).Updates(map[string]interface{}{
			"last_used_at": now,
			"call_count":   gorm.Expr("call_count + 1"),
		}).Error
		c.Next()
	}
}

func ipAllowed(ip, whitelist string) bool {
	for _, entry := range strings.Split(whitelist, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if entry == ip {
			return true
		}
		if strings.HasSuffix(entry, "*") && strings.HasPrefix(ip, strings.TrimSuffix(entry, "*")) {
			return true
		}
	}
	return false
}

// RequireStatus blocks muted/restricted accounts from writing content.
func RequireStatus(statuses ...string) gin.HandlerFunc {
	allowed := map[string]bool{}
	for _, s := range statuses {
		allowed[s] = true
	}
	return func(c *gin.Context) {
		id := IdentityFrom(c)
		if id.UserID == 0 {
			httpx.Fail(c, httpx.CodeUnauthorized, "authentication required")
			return
		}
		if len(allowed) > 0 && !allowed[id.Status] {
			httpx.Fail(c, httpx.CodeAccountLocked, "account is not allowed to perform this action")
			return
		}
		c.Next()
	}
}
