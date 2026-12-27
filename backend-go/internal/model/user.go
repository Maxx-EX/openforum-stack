// Package model holds the persistence models. They are the single source of
// truth for the schema: the store runs GORM AutoMigrate on boot, and every
// field carries the indexes / constraints required by the spec.
package model

import (
	"time"

	"gorm.io/gorm"
)

// Base is embedded in every table.
type Base struct {
	ID        uint64         `gorm:"primaryKey;autoIncrement" json:"id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

// User account status.
const (
	StatusNormal          = "normal"
	StatusUnverifiedEmail = "unverified_email"
	StatusUnverifiedPhone = "unverified_phone"
	StatusLocked          = "locked"
	StatusMuted           = "muted"
	StatusRestrictedPost  = "restricted_post"
	StatusRestrictedDM    = "restricted_dm"
	StatusBanned          = "banned"
	StatusDeleting        = "deleting"
	StatusDeleted         = "deleted"
)

// Built-in roles, ordered from least to most privileged.
const (
	RoleGuest     = "guest"
	RoleUser      = "user"
	RoleCreator   = "creator"
	RoleModerator = "moderator"
	RoleVerifier  = "verifier"
	RoleSupport   = "support"
	RoleAdmin     = "admin"
)

// RoleRank allows ordered privilege comparisons.
var RoleRank = map[string]int{
	RoleGuest: 0, RoleUser: 1, RoleCreator: 2, RoleModerator: 3,
	RoleVerifier: 4, RoleSupport: 5, RoleAdmin: 10,
}

// User is the account record. Profile data lives in UserProfile so that the
// hot authentication row stays small.
type User struct {
	Base
	PublicID       string     `gorm:"size:36;uniqueIndex;not null" json:"public_id"`
	Username       string     `gorm:"size:32;uniqueIndex;not null" json:"username"`
	Email          *string    `gorm:"size:190;uniqueIndex" json:"email,omitempty"`
	Phone          *string    `gorm:"size:32;uniqueIndex" json:"phone,omitempty"`
	PasswordHash   string     `gorm:"size:255" json:"-"`
	Role           string     `gorm:"size:24;index;not null;default:user" json:"role"`
	Status         string     `gorm:"size:32;index;not null;default:normal" json:"status"`
	StatusReason   string     `gorm:"size:255" json:"status_reason,omitempty"`
	EmailVerified  bool       `json:"email_verified"`
	PhoneVerified  bool       `json:"phone_verified"`
	TOTPSecretEnc  string     `gorm:"size:255" json:"-"`
	TOTPPending    string     `gorm:"size:255" json:"-"`
	TOTPEnabled    bool       `json:"totp_enabled"`
	BackupCodes    string     `gorm:"type:text" json:"-"` // JSON array of bcrypt hashes
	FailedLogins   int        `json:"-"`
	LockedUntil    *time.Time `json:"-"`
	LastLoginAt    *time.Time `json:"last_login_at,omitempty"`
	LastLoginIP    string     `gorm:"size:64" json:"-"`
	MutedUntil     *time.Time `json:"muted_until,omitempty"`
	BannedUntil    *time.Time `json:"banned_until,omitempty"`
	DeleteAfter    *time.Time `json:"-"`
	PostCount      int        `gorm:"default:0" json:"post_count"`
	FollowerCount  int        `gorm:"default:0" json:"follower_count"`
	FollowingCount int        `gorm:"default:0" json:"following_count"`
	Points         int64      `gorm:"default:0" json:"points"`
	Level          int        `gorm:"default:1" json:"level"`
}

// UserProfile is the public-facing identity.
type UserProfile struct {
	Base
	UserID         uint64 `gorm:"uniqueIndex;not null" json:"user_id"`
	Nickname       string `gorm:"size:64;index" json:"nickname"`
	AvatarURL      string `gorm:"size:512" json:"avatar_url"`
	BackgroundURL  string `gorm:"size:512" json:"background_url"`
	Signature      string `gorm:"size:190" json:"signature"`
	Bio            string `gorm:"type:text" json:"bio"`
	Gender         string `gorm:"size:16" json:"gender"`
	Region         string `gorm:"size:64" json:"region"`
	Birthday       string `gorm:"size:10" json:"birthday"`
	Tags           string `gorm:"type:text" json:"tags"`    // JSON array
	Links          string `gorm:"type:text" json:"links"`   // JSON array
	Modules        string `gorm:"type:text" json:"modules"` // JSON array, homepage layout
	Theme          string `gorm:"size:64" json:"theme"`
	BadgeText      string `gorm:"size:32" json:"badge_text"`
	VerifiedType   string `gorm:"size:16;index" json:"verified_type"` // personal|streamer|official|enterprise|""
	PrivacyPrivate bool   `gorm:"default:false" json:"privacy_private"`
	VisitCount     int64  `gorm:"default:0" json:"visit_count"`
	LikeCount      int64  `gorm:"default:0" json:"like_count"`
}

// UserSetting stores per-user preferences.
type UserSetting struct {
	Base
	UserID      uint64 `gorm:"uniqueIndex;not null" json:"user_id"`
	NotifyJSON  string `gorm:"type:text" json:"-"`
	PrivacyJSON string `gorm:"type:text" json:"-"`
	Locale      string `gorm:"size:16;default:zh-CN" json:"locale"`
	Timezone    string `gorm:"size:64;default:UTC" json:"timezone"`
	DMPrivacy   string `gorm:"size:16;default:everyone" json:"dm_privacy"` // everyone|followers|none
	ShowOnline  bool   `gorm:"default:true" json:"show_online"`
	// WatermarkMode is the author's default for new image uploads:
	// off | name (their display name) | id (their stable site code).
	WatermarkMode string `gorm:"size:16;default:name" json:"watermark_mode"`
}

// UserSession tracks one logged-in device. RefreshTokenHash is rotated on every
// refresh; the previous hash is retained briefly to detect replay.
type UserSession struct {
	Base
	UserID        uint64     `gorm:"index;not null" json:"user_id"`
	DeviceID      string     `gorm:"size:64;index" json:"device_id"`
	TokenID       string     `gorm:"size:36;uniqueIndex" json:"token_id"`
	AccessTID     string     `gorm:"column:access_tid;size:36;index" json:"-"`
	RefreshHash   string     `gorm:"size:64;index" json:"-"`
	PrevHash      string     `gorm:"size:64" json:"-"`
	RotatedAt     *time.Time `json:"-"`
	UserAgent     string     `gorm:"size:255" json:"user_agent"`
	IP            string     `gorm:"size:64" json:"ip"`
	ExpiresAt     time.Time  `gorm:"index" json:"expires_at"`
	RevokedAt     *time.Time `gorm:"index" json:"revoked_at,omitempty"`
	RevokedReason string     `gorm:"size:64" json:"-"`
	LastSeenAt    time.Time  `json:"last_seen_at"`
}

// OAuthAccount links an external identity to a local user.
type OAuthAccount struct {
	Base
	UserID      uint64    `gorm:"index;not null" json:"user_id"`
	Provider    string    `gorm:"size:32;uniqueIndex:idx_provider_uid;not null" json:"provider"`
	ProviderUID string    `gorm:"size:191;uniqueIndex:idx_provider_uid;not null" json:"provider_uid"`
	Nickname    string    `gorm:"size:64" json:"nickname"`
	AvatarURL   string    `gorm:"size:512" json:"avatar_url"`
	RawProfile  string    `gorm:"type:text" json:"-"`
	LastUsedAt  time.Time `json:"last_used_at"`
}

// OAuthState is the short-lived CSRF state / PKCE verifier for a login attempt.
type OAuthState struct {
	Base
	State        string    `gorm:"size:64;uniqueIndex" json:"state"`
	Provider     string    `gorm:"size:32" json:"provider"`
	CodeVerifier string    `gorm:"size:128" json:"-"`
	RedirectTo   string    `gorm:"size:255" json:"-"`
	ExpiresAt    time.Time `gorm:"index" json:"expires_at"`
}

// Follow is a directed follow edge.
type Follow struct {
	Base
	FollowerID uint64 `gorm:"uniqueIndex:idx_follow_edge;not null" json:"follower_id"`
	FolloweeID uint64 `gorm:"uniqueIndex:idx_follow_edge;index;not null" json:"followee_id"`
	Special    bool   `gorm:"default:false" json:"special"`
}

// FollowRequest is used when the target account is private.
type FollowRequest struct {
	Base
	RequesterID uint64 `gorm:"uniqueIndex:idx_follow_req;not null" json:"requester_id"`
	TargetID    uint64 `gorm:"uniqueIndex:idx_follow_req;index;not null" json:"target_id"`
	Status      string `gorm:"size:16;index;default:pending" json:"status"` // pending|approved|rejected
}

// Block covers both block and mute relationships.
type Block struct {
	Base
	UserID   uint64 `gorm:"uniqueIndex:idx_block_edge;not null" json:"user_id"`
	TargetID uint64 `gorm:"uniqueIndex:idx_block_edge;index;not null" json:"target_id"`
	Kind     string `gorm:"size:16;uniqueIndex:idx_block_edge;default:block" json:"kind"` // block|mute
}

// ProfileVisit records a homepage visit (deduplicated per day by the service).
type ProfileVisit struct {
	Base
	HostID    uint64 `gorm:"index;not null" json:"host_id"`
	VisitorID uint64 `gorm:"index;not null" json:"visitor_id"`
	Day       string `gorm:"size:10;uniqueIndex:idx_visit_day" json:"day"`
}

// SecurityEvent records authentication-relevant events for the user.
type SecurityEvent struct {
	Base
	UserID   uint64 `gorm:"index;not null" json:"user_id"`
	Kind     string `gorm:"size:48;index" json:"kind"`
	IP       string `gorm:"size:64" json:"ip"`
	UA       string `gorm:"size:255" json:"ua"`
	Detail   string `gorm:"type:text" json:"detail"`
	Notified bool   `gorm:"default:false" json:"notified"`
}

// VerificationCode is a hashed one-time code (email / sms).
type VerificationCode struct {
	Base
	Channel    string     `gorm:"size:16;index:idx_code_lookup;not null" json:"channel"`
	Target     string     `gorm:"size:190;index:idx_code_lookup;not null" json:"target"`
	Purpose    string     `gorm:"size:32;index:idx_code_lookup;not null" json:"purpose"`
	CodeHash   string     `gorm:"size:64;not null" json:"-"`
	Attempts   int        `gorm:"default:0" json:"-"`
	IP         string     `gorm:"size:64" json:"-"`
	ExpiresAt  time.Time  `gorm:"index" json:"expires_at"`
	ConsumedAt *time.Time `json:"-"`
}

// Challenge is a server-side captcha challenge (graph or slider).
type Challenge struct {
	Base
	ChallengeID string    `gorm:"size:64;uniqueIndex" json:"challenge_id"`
	Kind        string    `gorm:"size:16;index" json:"kind"`
	AnswerHash  string    `gorm:"size:64" json:"-"`
	Payload     string    `gorm:"type:text" json:"-"` // e.g. slider track image + offset
	Attempts    int       `gorm:"default:0" json:"-"`
	Solved      bool      `gorm:"default:false" json:"-"`
	IP          string    `gorm:"size:64" json:"-"`
	ExpiresAt   time.Time `gorm:"index" json:"expires_at"`
}
