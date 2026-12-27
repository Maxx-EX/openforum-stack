// Package service holds the business rules. One container (*Service) carries
// the shared dependencies; domain methods live in separate files.
package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/auth"
	"github.com/openforum/openforum/backend-go/internal/config"
	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/moderation"
	"github.com/openforum/openforum/backend-go/internal/security"
	"github.com/openforum/openforum/backend-go/internal/store"
)

// Realtime is implemented by the WebSocket hub.
type Realtime interface {
	SendToUser(userID uint64, event string, payload interface{})
	Broadcast(event string, payload interface{})
	IsOnline(userID uint64) bool
	OnlineCount() int
}

// Mailer delivers transactional email.
type Mailer interface {
	Send(ctx context.Context, to, subject, html, text string) error
	Configured() bool
	Driver() string
}

// SMSProvider delivers verification SMS.
type SMSProvider interface {
	SendCode(ctx context.Context, phone, code, purpose string) error
	Configured() bool
	Driver() string
}

// MediaStore is the object storage abstraction (local disk or MinIO).
type MediaStore interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Delete(ctx context.Context, key string) error
	URL(key string, expiry time.Duration) string
	LocalPath(key string) (string, bool)
	Driver() string
	Healthy(ctx context.Context) error
}

// Service is the business-logic container.
type Service struct {
	DB     *gorm.DB
	Cache  store.Cache
	Cfg    *config.Config
	JWT    *auth.JWTService
	Cipher *security.Cipher
	San    *security.Sanitizer
	Media  MediaStore
	Mail   Mailer
	SMS    SMSProvider
	AI     *AIClient
	Hub    Realtime
	Pepper string // HMAC pepper for verification codes

	mailMu  sync.RWMutex // guards Mail, which admins can swap at runtime
	oauthMu sync.RWMutex // guards Cfg.OAuth, which admins can edit at runtime

	filterMu      sync.RWMutex // guards the compiled word filter
	filter        *moderation.Filter
	filterVersion string

	installMu chan struct{}
}

// currentMail returns the live mailer. Administrators can reconfigure it from
// the panel, so every read goes through the lock.
func (s *Service) currentMail() Mailer {
	s.mailMu.RLock()
	defer s.mailMu.RUnlock()
	return s.Mail
}

// Options configures the container.
type Options struct {
	DB     *gorm.DB
	Cache  store.Cache
	Cfg    *config.Config
	JWT    *auth.JWTService
	Cipher *security.Cipher
	San    *security.Sanitizer
	Media  MediaStore
	Mail   Mailer
	SMS    SMSProvider
}

// New builds the service container.
func New(o Options) *Service {
	s := &Service{
		DB: o.DB, Cache: o.Cache, Cfg: o.Cfg, JWT: o.JWT,
		Cipher: o.Cipher, San: o.San, Media: o.Media, Mail: o.Mail, SMS: o.SMS,
		Pepper:    o.Cfg.Security.Secret,
		installMu: make(chan struct{}, 1),
	}
	if o.Cfg.AI.Enabled {
		s.AI = NewAIClient(o.Cfg.AI)
	}
	return s
}

// ---- shared helpers -------------------------------------------------------

// ErrNotFound is the service-level not-found error.
var ErrNotFound = errors.New("not found")

// ErrForbidden means the caller may not perform the action.
var (
	ErrForbidden = errors.New("forbidden")
	// ErrUpstream marks failures of an external dependency (identity gateway,
	// payment provider). Handlers map it to 503 instead of 500.
	ErrUpstream = errors.New("upstream unavailable")
)

// ErrConflict means a uniqueness or state conflict.
var ErrConflict = errors.New("conflict")

// Registration conflicts are split so the client can point at the right field
// instead of showing a generic "conflict" line in red.
var (
	ErrUsernameTaken = errors.New("username is already taken")
	ErrEmailTaken    = errors.New("email is already registered")
	ErrPhoneTaken    = errors.New("phone number is already registered")
)

// ErrValidation wraps input validation failures.
type ErrValidation struct{ Msg string }

func (e ErrValidation) Error() string { return e.Msg }

// Invalid builds a validation error.
func Invalid(format string, args ...interface{}) error {
	return ErrValidation{Msg: fmt.Sprintf(format, args...)}
}

// NewPublicID returns an opaque external identifier.
func NewPublicID() string { return uuid.NewString() }

// Now returns the canonical UTC timestamp.
func Now() time.Time { return time.Now().UTC() }

// RandomKey returns a base64url secret with n bytes of entropy.
func RandomKey(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return uuid.NewString()
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// paginate applies offset/limit with clamping.
func paginate(page, size int) func(*gorm.DB) *gorm.DB {
	if page < 1 {
		page = 1
	}
	if size <= 0 || size > 100 {
		size = 20
	}
	return func(db *gorm.DB) *gorm.DB { return db.Offset((page - 1) * size).Limit(size) }
}

// settingString reads a system setting with a fallback.
func (s *Service) settingString(ctx context.Context, key, def string) string {
	var row model.SystemSetting
	if err := s.DB.WithContext(ctx).Where("key = ?", key).Take(&row).Error; err != nil {
		return def
	}
	if row.Value == "" {
		return def
	}
	return row.Value
}

// settingBool reads a boolean system setting.
// settingIsPublic marks settings that any anonymous visitor may read. They are
// all feature flags or branding, never credentials.
func settingIsPublic(key string) bool {
	for _, prefix := range []string{"site.", "registration.", "captcha.", "features."} {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

// CaptchaRequired reports whether anonymous write endpoints must present a
// solved captcha ticket.
func (s *Service) CaptchaRequired(ctx context.Context) bool {
	return s.settingBool(ctx, "captcha.required", true)
}

// RequireCaptcha consumes a captcha ticket when the instance requires one.
func (s *Service) RequireCaptcha(ctx context.Context, ticket, ip string) error {
	if !s.CaptchaRequired(ctx) {
		return nil
	}
	return s.RequireTicket(ctx, ticket, ip)
}

func (s *Service) settingBool(ctx context.Context, key string, def bool) bool {
	switch strings.ToLower(s.settingString(ctx, key, fmt.Sprint(def))) {
	case "true", "1", "yes", "on", "开":
		return true
	case "false", "0", "no", "off", "关":
		return false
	}
	return def
}

// settingInt reads an integer system setting.
func (s *Service) settingInt(ctx context.Context, key string, def int64) int64 {
	raw := s.settingString(ctx, key, fmt.Sprint(def))
	var n int64
	if _, err := fmt.Sscan(raw, &n); err != nil {
		return def
	}
	return n
}

// maintenanceMode blocks non-admin writes when enabled.
func (s *Service) maintenanceMode(ctx context.Context) bool {
	return s.settingBool(ctx, "system.maintenance", false)
}

// blockedBetween reports whether a block edge exists in either direction.
func (s *Service) blockedBetween(ctx context.Context, a, b uint64) bool {
	if a == 0 || b == 0 || a == b {
		return false
	}
	var n int64
	s.DB.WithContext(ctx).Model(&model.Block{}).
		Where("kind = ? AND ((user_id = ? AND target_id = ?) OR (user_id = ? AND target_id = ?))",
			"block", a, b, b, a).Count(&n)
	return n > 0
}

// visibleTo reports whether viewer may see content owned by author with the
// given visibility setting.
func (s *Service) visibleTo(ctx context.Context, viewer, author uint64, visibility string) bool {
	if visibility == "" || visibility == model.VisPublic {
		return true
	}
	if viewer != 0 && viewer == author {
		return true
	}
	switch visibility {
	case model.VisPrivate:
		return false
	case model.VisFollowers:
		if viewer == 0 {
			return false
		}
		var n int64
		s.DB.WithContext(ctx).Model(&model.Follow{}).
			Where("follower_id = ? AND followee_id = ?", viewer, author).Count(&n)
		return n > 0
	}
	return false
}

// tx runs fn in a transaction.
func (s *Service) tx(ctx context.Context, fn func(tx *gorm.DB) error) error {
	return s.DB.WithContext(ctx).Transaction(fn)
}

// countRows is a small helper for COUNT queries.
func countRows(db *gorm.DB, m interface{}, where string, args ...interface{}) int64 {
	var n int64
	q := db.Model(m)
	if where != "" {
		q = q.Where(where, args...)
	}
	q.Count(&n)
	return n
}

// slicePage converts a page descriptor.
func slicePage(page, size int, total int64) map[string]interface{} {
	pages := int64(0)
	if size > 0 {
		pages = (total + int64(size) - 1) / int64(size)
	}
	return map[string]interface{}{
		"page": page, "page_size": size, "total": total,
		"total_pages": pages, "has_more": int64(page*size) < total,
	}
}

// Migrate applies the schema (GORM AutoMigrate is the single schema source).
func (s *Service) Migrate(ctx context.Context) error {
	return s.DB.WithContext(ctx).AutoMigrate(model.AllModels()...)
}

// cacheDriver names the cache backend for diagnostics.
func cacheDriver(addr string) string {
	if addr == "" {
		return "memory"
	}
	return "redis"
}

// Itoa exposes the unsigned integer formatter to sibling packages.
func Itoa(n uint64) string { return itoa(n) }
