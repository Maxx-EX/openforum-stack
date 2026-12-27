package model

import "time"

// SystemSetting is a key/value store for runtime configuration edited in /admin.
type SystemSetting struct {
	Base
	Key       string `gorm:"size:96;uniqueIndex;not null" json:"key"`
	Value     string `gorm:"type:text" json:"value"`
	ValueType string `gorm:"size:16;default:string" json:"value_type"`
	Group     string `gorm:"size:48;index" json:"group"`
	Public    bool   `gorm:"default:false" json:"public"`
	UpdatedBy uint64 `json:"updated_by"`
}

// AuditLog is append-only. Hash chains each row to the previous one so tampering
// is detectable (see service/audit.Verify).
type AuditLog struct {
	ID         uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	CreatedAt  time.Time `gorm:"index" json:"created_at"`
	ActorID    uint64    `gorm:"index" json:"actor_id"`
	ActorName  string    `gorm:"size:64" json:"actor_name"`
	Action     string    `gorm:"size:64;index" json:"action"`
	TargetType string    `gorm:"size:32;index" json:"target_type"`
	TargetID   uint64    `gorm:"index" json:"target_id"`
	IP         string    `gorm:"size:64" json:"ip"`
	UA         string    `gorm:"size:255" json:"ua"`
	RequestID  string    `gorm:"size:64;index" json:"request_id"`
	Detail     string    `gorm:"type:text" json:"detail"`
	PrevHash   string    `gorm:"size:64" json:"prev_hash"`
	Hash       string    `gorm:"size:64;index" json:"hash"`
}

// Role is an RBAC role; the built-in roles are seeded at boot.
type Role struct {
	Base
	Name        string `gorm:"size:48;uniqueIndex;not null" json:"name"`
	DisplayName string `gorm:"size:64" json:"display_name"`
	Description string `gorm:"size:255" json:"description"`
	Rank        int    `gorm:"default:0" json:"rank"`
	System      bool   `gorm:"default:false" json:"system"`
}

// Permission is a single capability string such as "post.delete:any".
type Permission struct {
	Base
	Name        string `gorm:"size:96;uniqueIndex;not null" json:"name"`
	Group       string `gorm:"size:48;index" json:"group"`
	Description string `gorm:"size:255" json:"description"`
}

// RolePermission links roles and permissions.
type RolePermission struct {
	Base
	RoleID       uint64 `gorm:"uniqueIndex:idx_role_perm;not null" json:"role_id"`
	PermissionID uint64 `gorm:"uniqueIndex:idx_role_perm;not null" json:"permission_id"`
}

// UserRole grants an extra role beyond the primary user.role column.
type UserRole struct {
	Base
	UserID uint64 `gorm:"uniqueIndex:idx_user_role;not null" json:"user_id"`
	RoleID uint64 `gorm:"uniqueIndex:idx_user_role;not null" json:"role_id"`
}

// APIKey authenticates third-party applications with scoped permissions.
type APIKey struct {
	Base
	UserID      uint64     `gorm:"index;not null" json:"user_id"`
	Name        string     `gorm:"size:96" json:"name"`
	Prefix      string     `gorm:"size:16;index" json:"prefix"`
	KeyHash     string     `gorm:"size:64;uniqueIndex" json:"-"`
	Scopes      string     `gorm:"size:512" json:"scopes"` // comma separated
	IPWhitelist string     `gorm:"size:512" json:"ip_whitelist"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	CallCount   int64      `gorm:"default:0" json:"call_count"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
}

// Webhook subscribes an external endpoint to platform events.
type Webhook struct {
	Base
	OwnerID   uint64 `gorm:"index" json:"owner_id"`
	URL       string `gorm:"size:512" json:"url"`
	Secret    string `gorm:"size:96" json:"-"`
	Events    string `gorm:"size:512" json:"events"` // comma separated
	Active    bool   `gorm:"default:true" json:"active"`
	FailCount int    `gorm:"default:0" json:"fail_count"`
}

// WebhookDelivery records one delivery attempt chain.
type WebhookDelivery struct {
	Base
	WebhookID      uint64     `gorm:"index" json:"webhook_id"`
	Event          string     `gorm:"size:48;index" json:"event"`
	Payload        string     `gorm:"type:text" json:"-"`
	Status         string     `gorm:"size:16;index" json:"status"` // pending|success|failed
	Attempts       int        `gorm:"default:0" json:"attempts"`
	LastError      string     `gorm:"size:512" json:"last_error"`
	DeliveredAt    *time.Time `json:"delivered_at,omitempty"`
	IdempotencyKey string     `gorm:"size:64;uniqueIndex" json:"-"`
}

// PointsAccount is the running balance; PointsTransaction is the ledger.
type PointsAccount struct {
	Base
	UserID  uint64 `gorm:"uniqueIndex;not null" json:"user_id"`
	Balance int64  `gorm:"default:0" json:"balance"`
	Earned  int64  `gorm:"default:0" json:"earned"`
	Spent   int64  `gorm:"default:0" json:"spent"`
}

// PointsTransaction is an immutable ledger row.
type PointsTransaction struct {
	Base
	UserID         uint64 `gorm:"index;not null" json:"user_id"`
	Amount         int64  `json:"amount"`
	Balance        int64  `json:"balance"`
	Reason         string `gorm:"size:48;index" json:"reason"`
	RefType        string `gorm:"size:24" json:"ref_type"`
	RefID          uint64 `json:"ref_id"`
	IdempotencyKey string `gorm:"size:96;uniqueIndex" json:"-"`
	Note           string `gorm:"size:255" json:"note"`
}

// DailyRewardLimit prevents farming a single action.
type DailyRewardLimit struct {
	Base
	UserID uint64 `gorm:"uniqueIndex:idx_daily_limit;not null" json:"user_id"`
	Day    string `gorm:"size:10;uniqueIndex:idx_daily_limit" json:"day"`
	Reason string `gorm:"size:48;uniqueIndex:idx_daily_limit" json:"reason"`
	Total  int64  `gorm:"default:0" json:"total"`
	Count  int    `gorm:"default:0" json:"count"`
}

// Badge is a platform badge definition.
type Badge struct {
	Base
	Code        string `gorm:"size:48;uniqueIndex;not null" json:"code"`
	Name        string `gorm:"size:64" json:"name"`
	Description string `gorm:"size:255" json:"description"`
	IconURL     string `gorm:"size:512" json:"icon_url"`
	Category    string `gorm:"size:32;index" json:"category"` // newcomer|active|creator|contribution|official|event|honor
	Rule        string `gorm:"size:255" json:"rule"`
}

// UserBadge is an awarded badge.
type UserBadge struct {
	Base
	UserID    uint64    `gorm:"uniqueIndex:idx_user_badge;not null" json:"user_id"`
	BadgeID   uint64    `gorm:"uniqueIndex:idx_user_badge" json:"badge_id"`
	AwardedAt time.Time `json:"awarded_at"`
	Hidden    bool      `gorm:"default:false" json:"hidden"`
}

// Task is a task definition evaluated server-side.
type Task struct {
	Base
	Code        string `gorm:"size:48;uniqueIndex" json:"code"`
	Name        string `gorm:"size:96" json:"name"`
	Description string `gorm:"size:255" json:"description"`
	Kind        string `gorm:"size:16;index" json:"kind"` // newcomer|daily|weekly|community|creator|event
	Action      string `gorm:"size:48" json:"action"`     // post.create, comment.create, like.give...
	Target      int    `gorm:"default:1" json:"target"`
	Points      int64  `gorm:"default:0" json:"points"`
	Active      bool   `gorm:"default:true" json:"active"`
	SortOrder   int    `gorm:"default:0" json:"sort_order"`
}

// TaskProgress tracks a user's progress for one period.
type TaskProgress struct {
	Base
	UserID    uint64     `gorm:"uniqueIndex:idx_task_progress;not null" json:"user_id"`
	TaskCode  string     `gorm:"size:48;uniqueIndex:idx_task_progress" json:"task_code"`
	Period    string     `gorm:"size:16;uniqueIndex:idx_task_progress;not null" json:"period"`
	Progress  int        `gorm:"default:0" json:"progress"`
	Claimed   bool       `gorm:"default:false" json:"claimed"`
	ClaimedAt *time.Time `json:"claimed_at,omitempty"`
}

// MembershipPlan defines a purchasable membership tier.
type MembershipPlan struct {
	Base
	Code         string `gorm:"size:32;uniqueIndex" json:"code"`
	Name         string `gorm:"size:64" json:"name"`
	Level        int    `gorm:"default:0" json:"level"`
	PriceCents   int64  `json:"price_cents"`
	Currency     string `gorm:"size:8;default:CNY" json:"currency"`
	PeriodDays   int    `gorm:"default:30" json:"period_days"`
	Benefits     string `gorm:"type:text" json:"benefits"` // JSON
	StorageQuota int64  `json:"storage_quota"`
	VideoQuota   int    `json:"video_quota"`
	Active       bool   `gorm:"default:true" json:"active"`
}

// Subscription is an active membership period.
type Subscription struct {
	Base
	UserID    uint64    `gorm:"index;not null" json:"user_id"`
	PlanID    uint64    `gorm:"index" json:"plan_id"`
	Status    string    `gorm:"size:16;index;default:active" json:"status"` // active|expired|cancelled
	StartedAt time.Time `json:"started_at"`
	ExpiresAt time.Time `gorm:"index" json:"expires_at"`
	OrderID   uint64    `json:"order_id"`
	AutoRenew bool      `gorm:"default:false" json:"auto_renew"`
}

// Order status.
const (
	OrderCreated  = "created"
	OrderPaid     = "paid"
	OrderRefunded = "refunded"
	OrderClosed   = "closed"
	OrderFailed   = "failed"
)

// Order is the single source of truth for any paid product.
type Order struct {
	Base
	OrderNo        string     `gorm:"size:32;uniqueIndex;not null" json:"order_no"`
	UserID         uint64     `gorm:"index;not null" json:"user_id"`
	ProductType    string     `gorm:"size:24;index" json:"product_type"` // membership|channel|video|plugin
	ProductID      uint64     `json:"product_id"`
	Title          string     `gorm:"size:190" json:"title"`
	AmountCents    int64      `json:"amount_cents"`
	Currency       string     `gorm:"size:8;default:CNY" json:"currency"`
	Status         string     `gorm:"size:16;index;default:created" json:"status"`
	Provider       string     `gorm:"size:24;index" json:"provider"` // stripe|alipay|wechat|paypal|manual
	ProviderTxnID  string     `gorm:"size:96;index" json:"provider_txn_id"`
	IdempotencyKey string     `gorm:"size:96;uniqueIndex" json:"-"`
	Meta           string     `gorm:"type:text" json:"-"`
	PaidAt         *time.Time `json:"paid_at,omitempty"`
	RefundedAt     *time.Time `json:"refunded_at,omitempty"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
}

// PaymentRecord is the append-only payment event log.
type PaymentRecord struct {
	Base
	OrderID        uint64 `gorm:"index" json:"order_id"`
	Provider       string `gorm:"size:24;index" json:"provider"`
	Event          string `gorm:"size:48" json:"event"`
	AmountCents    int64  `json:"amount_cents"`
	SignatureOK    bool   `gorm:"default:false" json:"signature_ok"`
	IdempotencyKey string `gorm:"size:128;uniqueIndex" json:"-"`
	Payload        string `gorm:"type:text" json:"-"`
}

// Certification types and status.
const (
	CertPersonal   = "personal"
	CertStreamer   = "streamer"
	CertOfficial   = "official"
	CertEnterprise = "enterprise"
)

// CertificationRequest is a verified-identity application.
type CertificationRequest struct {
	Base
	UserID   uint64 `gorm:"index;not null" json:"user_id"`
	Type     string `gorm:"size:16;index;not null" json:"type"`
	Status   string `gorm:"size:16;index;default:pending" json:"status"` // pending|approved|rejected|expired
	RealName string `gorm:"size:64" json:"-"`
	// The masked copies exist so the review queue and the applicant can see a
	// hint without the plaintext ever leaving the encrypted column.
	RealNameMasked string     `gorm:"size:64" json:"real_name_masked"`
	IDMasked       string     `gorm:"size:32" json:"id_masked"`
	RealNameMethod string     `gorm:"size:16" json:"realname_method"`
	RealNameResult string     `gorm:"type:text" json:"-"`
	IDNumberEnc    string     `gorm:"size:512" json:"-"`
	OrgName        string     `gorm:"size:190" json:"org_name"`
	Contact        string     `gorm:"size:190" json:"contact"`
	Payload        string     `gorm:"type:text" json:"-"`
	AIPrecheck     string     `gorm:"type:text" json:"-"` // JSON from python service
	ReviewerID     uint64     `json:"reviewer_id"`
	ReviewNote     string     `gorm:"size:512" json:"review_note"`
	ReviewedAt     *time.Time `json:"reviewed_at,omitempty"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
}

// CertificationMaterial is an encrypted evidence file.
type CertificationMaterial struct {
	Base
	RequestID uint64 `gorm:"index;not null" json:"request_id"`
	Kind      string `gorm:"size:32" json:"kind"` // id_card|license|face|proof
	MediaKey  string `gorm:"size:512" json:"-"`
	SHA256    string `gorm:"size:64" json:"-"`
	Mime      string `gorm:"size:128" json:"mime"`
	Size      int64  `json:"size"`
	Encrypted bool   `gorm:"default:true" json:"-"`
}

// MaterialAccessLog records every read of sensitive certification material.
type MaterialAccessLog struct {
	Base
	MaterialID uint64 `gorm:"index" json:"material_id"`
	ViewerID   uint64 `gorm:"index" json:"viewer_id"`
	IP         string `gorm:"size:64" json:"ip"`
	Action     string `gorm:"size:32" json:"action"`
}

// Plugin is an installed or available plugin.
type Plugin struct {
	Base
	Slug         string  `gorm:"size:64;uniqueIndex;not null" json:"slug"`
	Name         string  `gorm:"size:96" json:"name"`
	IconURL      string  `gorm:"size:512" json:"icon_url"`
	Description  string  `gorm:"type:text" json:"description"`
	Author       string  `gorm:"size:96" json:"author"`
	Homepage     string  `gorm:"size:512" json:"homepage"`
	Version      string  `gorm:"size:24" json:"version"`
	MinCore      string  `gorm:"size:24" json:"min_core"`
	Permissions  string  `gorm:"type:text" json:"permissions"` // JSON array
	Manifest     string  `gorm:"type:text" json:"-"`
	Installed    bool    `gorm:"default:false" json:"installed"`
	Enabled      bool    `gorm:"default:false" json:"enabled"`
	InstallCount int64   `gorm:"default:0" json:"install_count"`
	Rating       float64 `gorm:"default:0" json:"rating"`
	RatingCount  int     `gorm:"default:0" json:"rating_count"`
	Changelog    string  `gorm:"type:text" json:"changelog"`
	Checksum     string  `gorm:"size:64" json:"checksum"`
	Signature    string  `gorm:"size:255" json:"-"`
	Official     bool    `gorm:"default:false" json:"official"`
}

// PluginVersion is one published version of a plugin.
type PluginVersion struct {
	Base
	PluginID   uint64    `gorm:"index;not null" json:"plugin_id"`
	Version    string    `gorm:"size:24" json:"version"`
	MinCore    string    `gorm:"size:24" json:"min_core"`
	Changelog  string    `gorm:"type:text" json:"changelog"`
	Checksum   string    `gorm:"size:64" json:"checksum"`
	ReleasedAt time.Time `json:"released_at"`
}

// PluginPermission is a granted permission for an installed plugin.
type PluginPermission struct {
	Base
	PluginID  uint64    `gorm:"uniqueIndex:idx_plugin_perm;not null" json:"plugin_id"`
	Scope     string    `gorm:"size:64;uniqueIndex:idx_plugin_perm" json:"scope"` // db.read, net.fetch, fs.write...
	Granted   bool      `gorm:"default:false" json:"granted"`
	GrantedBy uint64    `json:"granted_by"`
	GrantedAt time.Time `json:"granted_at"`
}

// PluginLog records plugin lifecycle and runtime events.
type PluginLog struct {
	Base
	PluginID uint64 `gorm:"index" json:"plugin_id"`
	Level    string `gorm:"size:16;index" json:"level"`
	Message  string `gorm:"size:512" json:"message"`
	Detail   string `gorm:"type:text" json:"detail"`
}

// InstallState records wizard progress so installation is resumable.
type InstallState struct {
	Base
	Step      string     `gorm:"size:32;uniqueIndex" json:"step"`
	Status    string     `gorm:"size:16;index" json:"status"` // pending|running|done|failed
	Detail    string     `gorm:"type:text" json:"detail"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	DoneAt    *time.Time `json:"done_at,omitempty"`
}

// IdempotencyKey deduplicates mutating API calls that carry an Idempotency-Key.
type IdempotencyKey struct {
	Base
	Key         string    `gorm:"size:128;uniqueIndex" json:"key"`
	UserID      uint64    `gorm:"index" json:"user_id"`
	Endpoint    string    `gorm:"size:190" json:"endpoint"`
	RequestHash string    `gorm:"size:64" json:"-"`
	StatusCode  int       `json:"status_code"`
	Response    string    `gorm:"type:text" json:"-"`
	ExpiresAt   time.Time `gorm:"index" json:"expires_at"`
}

// LoginAttempt powers login brute-force protection.
type LoginAttempt struct {
	Base
	Identifier string    `gorm:"size:190;index" json:"-"`
	IP         string    `gorm:"size:64;index" json:"-"`
	Success    bool      `json:"-"`
	OccurredAt time.Time `gorm:"index" json:"-"`
}

// SensitiveWord is a moderation dictionary entry.
type SensitiveWord struct {
	Base
	Word     string `gorm:"size:190;uniqueIndex" json:"word"`
	Level    string `gorm:"size:16;index;default:block" json:"level"` // block|review|replace
	Category string `gorm:"size:48" json:"category"`
	Active   bool   `gorm:"default:true" json:"active"`
}

// BannedIP blocks an address at the application layer.
type BannedIP struct {
	Base
	IP        string     `gorm:"size:64;uniqueIndex" json:"ip"`
	Reason    string     `gorm:"size:255" json:"reason"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}
