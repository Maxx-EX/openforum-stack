package model

import "time"

// Post lifecycle status.
const (
	PostDraft     = "draft"
	PostPending   = "pending"
	PostPublished = "published"
	PostRemoved   = "removed"
	PostScheduled = "scheduled"
)

// Visibility levels shared by posts, videos and channels.
const (
	VisPublic    = "public"
	VisFollowers = "followers"
	VisPrivate   = "private"
	VisPaid      = "paid"
)

// Category is a forum board.
type Category struct {
	Base
	Slug            string `gorm:"size:64;uniqueIndex;not null" json:"slug"`
	Name            string `gorm:"size:64;not null" json:"name"`
	Description     string `gorm:"size:255" json:"description"`
	CoverURL        string `gorm:"size:512" json:"cover_url"`
	Announcement    string `gorm:"type:text" json:"announcement"`
	Rules           string `gorm:"type:text" json:"rules"`
	SortOrder       int    `gorm:"default:0" json:"sort_order"`
	Visibility      string `gorm:"size:16;default:public" json:"visibility"`
	RequireApproval bool   `gorm:"default:false" json:"require_approval"`
	PostCount       int64  `gorm:"default:0" json:"post_count"`
	SubscriberCount int64  `gorm:"default:0" json:"subscriber_count"`
}

// CategoryModerator assigns a board admin.
type CategoryModerator struct {
	Base
	CategoryID uint64 `gorm:"uniqueIndex:idx_cat_mod;not null" json:"category_id"`
	UserID     uint64 `gorm:"uniqueIndex:idx_cat_mod;not null" json:"user_id"`
}

// CategorySubscription is a board subscription.
type CategorySubscription struct {
	Base
	CategoryID uint64 `gorm:"uniqueIndex:idx_cat_sub;not null" json:"category_id"`
	UserID     uint64 `gorm:"uniqueIndex:idx_cat_sub;not null" json:"user_id"`
}

// Tag is a free-form tag shared across content types.
type Tag struct {
	Base
	Name     string `gorm:"size:48;uniqueIndex;not null" json:"name"`
	UseCount int64  `gorm:"default:0" json:"use_count"`
}

// TagFollow is a member's relationship with a tag: followed tags can be shown
// as shortcuts, muted tags are removed from the personalised feed. One row per
// user+tag, so follow and mute are two flags on the same record.
type TagFollow struct {
	Base
	UserID    uint64 `gorm:"uniqueIndex:idx_tagfollow_user_tag;not null" json:"user_id"`
	Tag       string `gorm:"size:48;uniqueIndex:idx_tagfollow_user_tag;not null" json:"tag"`
	Following bool   `gorm:"default:true" json:"following"`
	Muted     bool   `gorm:"default:false" json:"muted"`
}

// Post is a forum thread. LikeCount / CommentCount are denormalised counters
// maintained inside the same transaction as the write.
type Post struct {
	Base
	PublicID      string     `gorm:"size:36;uniqueIndex" json:"public_id"`
	AuthorID      uint64     `gorm:"index;not null" json:"author_id"`
	CategoryID    uint64     `gorm:"index" json:"category_id"`
	ChannelID     uint64     `gorm:"index;default:0" json:"channel_id"`
	Title         string     `gorm:"size:190;not null" json:"title"`
	Summary       string     `gorm:"size:512" json:"summary"`
	ContentHTML   string     `gorm:"type:text" json:"content_html"`
	ContentText   string     `gorm:"type:text" json:"-"`
	CoverURL      string     `gorm:"size:512" json:"cover_url"`
	Status        string     `gorm:"size:16;index;default:draft" json:"status"`
	Visibility    string     `gorm:"size:16;default:public" json:"visibility"`
	Pinned        bool       `gorm:"default:false;index" json:"pinned"`
	Featured      bool       `gorm:"default:false;index" json:"featured"`
	AllowComment  bool       `gorm:"default:true" json:"allow_comment"`
	Nsfw          bool       `gorm:"default:false" json:"nsfw"`
	LikeCount     int64      `gorm:"default:0" json:"like_count"`
	CommentCount  int64      `gorm:"default:0" json:"comment_count"`
	ViewCount     int64      `gorm:"default:0" json:"view_count"`
	FavCount      int64      `gorm:"default:0" json:"fav_count"`
	ShareCount    int64      `gorm:"default:0" json:"share_count"`
	HotScore      float64    `gorm:"index;default:0" json:"-"`
	Tags          string     `gorm:"type:text" json:"tags"` // JSON array of tag names
	PublishedAt   *time.Time `gorm:"index" json:"published_at"`
	ScheduledAt   *time.Time `json:"scheduled_at,omitempty"`
	RemovedBy     uint64     `json:"-"`
	RemovedReason string     `gorm:"size:255" json:"-"`
}

// PostLike is a unique like edge.
type PostLike struct {
	Base
	PostID uint64 `gorm:"uniqueIndex:idx_post_like;not null" json:"post_id"`
	UserID uint64 `gorm:"uniqueIndex:idx_post_like;index;not null" json:"user_id"`
}

// PostFavorite is a bookmark.
type PostFavorite struct {
	Base
	PostID uint64 `gorm:"uniqueIndex:idx_post_fav;not null" json:"post_id"`
	UserID uint64 `gorm:"uniqueIndex:idx_post_fav;index;not null" json:"user_id"`
}

// Comment status values.
const (
	CommentPending  = "pending"
	CommentApproved = "approved"
	CommentRejected = "rejected"
	CommentDeleted  = "deleted"
)

// Comment supports multi-level replies via RootID / ParentID.
type Comment struct {
	Base
	PostID        uint64 `gorm:"index;not null" json:"post_id"`
	VideoID       uint64 `gorm:"index;default:0" json:"video_id"`
	AuthorID      uint64 `gorm:"index;not null" json:"author_id"`
	ParentID      uint64 `gorm:"index;default:0" json:"parent_id"`
	RootID        uint64 `gorm:"index;default:0" json:"root_id"`
	ReplyToUID    uint64 `gorm:"default:0" json:"reply_to_uid"`
	Content       string `gorm:"type:text" json:"content"`
	Status        string `gorm:"size:16;index;default:approved" json:"status"`
	LikeCount     int64  `gorm:"default:0" json:"like_count"`
	ReplyCount    int64  `gorm:"default:0" json:"reply_count"`
	Pinned        bool   `gorm:"default:false" json:"pinned"`
	IP            string `gorm:"size:64" json:"-"`
	RemovedReason string `gorm:"size:255" json:"-"`
}

// CommentLike is a unique like edge on a comment.
type CommentLike struct {
	Base
	CommentID uint64 `gorm:"uniqueIndex:idx_comment_like;not null" json:"comment_id"`
	UserID    uint64 `gorm:"uniqueIndex:idx_comment_like;index;not null" json:"user_id"`
}

// Video lifecycle status.
const (
	VideoUploading   = "uploading"
	VideoTranscoding = "transcoding"
	VideoReady       = "ready"
	VideoFailed      = "failed"
	VideoRemoved     = "removed"
)

// Video is a short/long video entity.
type Video struct {
	Base
	PublicID      string     `gorm:"size:36;uniqueIndex" json:"public_id"`
	AuthorID      uint64     `gorm:"index;not null" json:"author_id"`
	Title         string     `gorm:"size:190;not null" json:"title"`
	Description   string     `gorm:"type:text" json:"description"`
	Status        string     `gorm:"size:16;index;default:uploading" json:"status"`
	Visibility    string     `gorm:"size:16;default:public" json:"visibility"`
	Duration      float64    `json:"duration"`
	CoverURL      string     `gorm:"size:512" json:"cover_url"`
	SourceKey     string     `gorm:"size:255" json:"-"`
	HLSKey        string     `gorm:"size:255" json:"-"`
	Qualities     string     `gorm:"size:64" json:"qualities"`
	Size          int64      `json:"size"`
	PlayCount     int64      `gorm:"default:0" json:"play_count"`
	LikeCount     int64      `gorm:"default:0" json:"like_count"`
	CommentCount  int64      `gorm:"default:0" json:"comment_count"`
	FavCount      int64      `gorm:"default:0" json:"fav_count"`
	ShareCount    int64      `gorm:"default:0" json:"share_count"`
	HotScore      float64    `gorm:"index;default:0" json:"-"`
	AllowDownload bool       `gorm:"default:false" json:"allow_download"`
	AllowDanmaku  bool       `gorm:"default:true" json:"allow_danmaku"`
	Copyright     string     `gorm:"size:16;default:original" json:"copyright"`
	CollectionID  uint64     `gorm:"default:0;index" json:"collection_id"`
	PublishedAt   *time.Time `gorm:"index" json:"published_at"`
	RemovedReason string     `gorm:"size:255" json:"-"`
}

// VideoFile is one renditions / artefact of a video.
type VideoFile struct {
	Base
	VideoID uint64 `gorm:"index;not null" json:"video_id"`
	Quality string `gorm:"size:16;index" json:"quality"`
	Format  string `gorm:"size:16" json:"format"` // hls|mp4
	Key     string `gorm:"size:512" json:"-"`
	Bitrate int    `json:"bitrate"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Size    int64  `json:"size"`
}

// VideoTranscode is a single transcode job row.
type VideoTranscode struct {
	Base
	VideoID    uint64     `gorm:"index;not null" json:"video_id"`
	Quality    string     `gorm:"size:16" json:"quality"`
	Status     string     `gorm:"size:16;index;default:queued" json:"status"`
	Progress   int        `gorm:"default:0" json:"progress"`
	Error      string     `gorm:"size:512" json:"error,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// VideoLike is a unique like edge.
type VideoLike struct {
	Base
	VideoID uint64 `gorm:"uniqueIndex:idx_video_like;not null" json:"video_id"`
	UserID  uint64 `gorm:"uniqueIndex:idx_video_like;index;not null" json:"user_id"`
}

// VideoPlayRecord stores resume positions and play history.
type VideoPlayRecord struct {
	Base
	VideoID  uint64  `gorm:"uniqueIndex:idx_video_play;not null" json:"video_id"`
	UserID   uint64  `gorm:"uniqueIndex:idx_video_play;index;not null" json:"user_id"`
	Position float64 `json:"position"`
	Finished bool    `json:"finished"`
}

// Channel is a subscription-based content feed.
type Channel struct {
	Base
	Slug            string `gorm:"size:64;uniqueIndex;not null" json:"slug"`
	Name            string `gorm:"size:96;not null" json:"name"`
	Description     string `gorm:"type:text" json:"description"`
	AvatarURL       string `gorm:"size:512" json:"avatar_url"`
	CoverURL        string `gorm:"size:512" json:"cover_url"`
	OwnerID         uint64 `gorm:"index;not null" json:"owner_id"`
	Visibility      string `gorm:"size:16;default:public" json:"visibility"` // public|private|paid
	Kind            string `gorm:"size:16;default:community" json:"kind"`    // community|official|enterprise
	PriceCents      int64  `gorm:"default:0" json:"price_cents"`
	Currency        string `gorm:"size:8;default:CNY" json:"currency"`
	Announcement    string `gorm:"type:text" json:"announcement"`
	SubscriberCount int64  `gorm:"default:0" json:"subscriber_count"`
	PostCount       int64  `gorm:"default:0" json:"post_count"`
	Category        string `gorm:"size:48;index" json:"category"`
	Tags            string `gorm:"type:text" json:"tags"`
}

// ChannelSubscription links a user to a channel.
type ChannelSubscription struct {
	Base
	ChannelID uint64     `gorm:"uniqueIndex:idx_chan_sub;not null" json:"channel_id"`
	UserID    uint64     `gorm:"uniqueIndex:idx_chan_sub;index;not null" json:"user_id"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Source    string     `gorm:"size:16;default:free" json:"source"` // free|order
}

// NotificationType enumerations used by the notification service.
const (
	NotifyLike          = "like"
	NotifyComment       = "comment"
	NotifyReply         = "reply"
	NotifyFollow        = "follow"
	NotifyMention       = "mention"
	NotifySystem        = "system"
	NotifyModeration    = "moderation"
	NotifyCertification = "certification"
	NotifyMessage       = "message"
	NotifyOrder         = "order"
	NotifyCollection    = "collection"
)

// Notification is an in-app notification.
type Notification struct {
	Base
	UserID     uint64     `gorm:"index:idx_notify_user;not null" json:"user_id"`
	Type       string     `gorm:"size:32;index:idx_notify_user" json:"type"`
	ActorID    uint64     `gorm:"default:0" json:"actor_id"`
	TargetType string     `gorm:"size:24" json:"target_type"`
	TargetID   uint64     `json:"target_id"`
	Title      string     `gorm:"size:190" json:"title"`
	Body       string     `gorm:"size:512" json:"body"`
	Payload    string     `gorm:"type:text" json:"-"`
	ReadAt     *time.Time `gorm:"index" json:"read_at,omitempty"`
	EmailSent  bool       `gorm:"default:false" json:"-"`
}

// Report status.
const (
	ReportPending   = "pending"
	ReportAccepted  = "accepted"
	ReportRejected  = "rejected"
	ReportDuplicate = "duplicate"
)

// Report is a user-submitted abuse report.
type Report struct {
	Base
	ReporterID uint64 `gorm:"index;not null" json:"reporter_id"`
	TargetType string `gorm:"size:24;index" json:"target_type"` // post|comment|user|video|message
	TargetID   uint64 `gorm:"index" json:"target_id"`
	Reason     string `gorm:"size:64;index" json:"reason"`
	Detail     string `gorm:"type:text" json:"detail"`
	Status     string `gorm:"size:16;index;default:pending" json:"status"`
	HandlerID  uint64 `json:"handler_id"`
	Result     string `gorm:"size:255" json:"result"`
	Priority   int    `gorm:"default:0" json:"priority"`
}

// MediaObject records one uploaded file.
type MediaObject struct {
	Base
	OwnerID uint64 `gorm:"index" json:"owner_id"`
	Key     string `gorm:"size:512;uniqueIndex" json:"key"`
	Bucket  string `gorm:"size:64" json:"bucket"`
	Mime    string `gorm:"size:128" json:"mime"`
	Size    int64  `json:"size"`
	SHA256  string `gorm:"size:64;index" json:"sha256"`
	Kind    string `gorm:"size:16;index" json:"kind"` // image|video|file|cert
	Public  bool   `gorm:"default:true" json:"public"`
	// Watermark records which mark was baked in, so support can explain a
	// visible plate without guessing. Empty means none.
	Watermark string `gorm:"size:16" json:"watermark"`
	RefCount  int    `gorm:"default:0" json:"ref_count"`
}

// UploadSession tracks a chunked upload for resumability.
type UploadSession struct {
	Base
	UploadID      string    `gorm:"size:64;uniqueIndex" json:"upload_id"`
	UserID        uint64    `gorm:"index" json:"user_id"`
	Filename      string    `gorm:"size:255" json:"filename"`
	Mime          string    `gorm:"size:128" json:"mime"`
	TotalSize     int64     `json:"total_size"`
	ChunkSize     int64     `json:"chunk_size"`
	TotalParts    int       `json:"total_parts"`
	ReceivedParts string    `gorm:"type:text" json:"-"` // JSON array of part numbers
	Kind          string    `gorm:"size:16" json:"kind"`
	Status        string    `gorm:"size:16;index;default:active" json:"status"`
	ExpiresAt     time.Time `gorm:"index" json:"expires_at"`
}

// PushSubscription is a browser Web Push endpoint. There is no native app in
// OpenForum, so this table is the only push channel besides email and the
// in-page WebSocket.
type PushSubscription struct {
	Base
	UserID    uint64     `gorm:"index:idx_push_user;not null" json:"user_id"`
	Endpoint  string     `gorm:"size:512;uniqueIndex" json:"endpoint"`
	P256DH    string     `gorm:"size:200" json:"p256dh"`
	Auth      string     `gorm:"size:100" json:"auth"`
	UserAgent string     `gorm:"size:255" json:"user_agent"`
	FailCount int        `gorm:"default:0" json:"fail_count"`
	LastError string     `gorm:"size:255" json:"last_error"`
	LastSeen  *time.Time `json:"last_seen_at"`
}

// Listing is a paid item sold on the marketplace. OpenForum deliberately keeps
// the catalogue tied to existing content instead of shipping physical goods:
// a listing points at a post or a channel and unlocks it after purchase.
type Listing struct {
	Base
	PublicID     string     `gorm:"size:36;uniqueIndex" json:"public_id"`
	SellerID     uint64     `gorm:"index;not null" json:"seller_id"`
	Title        string     `gorm:"size:190;not null" json:"title"`
	Summary      string     `gorm:"size:512" json:"summary"`
	CoverURL     string     `gorm:"size:512" json:"cover_url"`
	Kind         string     `gorm:"size:16;index;not null" json:"kind"` // post|channel
	TargetID     uint64     `gorm:"index;not null" json:"target_id"`
	PriceCents   int64      `gorm:"default:0" json:"price_cents"`
	Currency     string     `gorm:"size:8;default:CNY" json:"currency"`
	Status       string     `gorm:"size:16;index;default:draft" json:"status"` // draft|active|archived
	Sales        int64      `gorm:"default:0" json:"sales"`
	RevenueCents int64      `gorm:"default:0" json:"revenue_cents"`
	SoldAt       *time.Time `json:"sold_at,omitempty"`
}

// Marketplace listing status values.
const (
	ListingDraft    = "draft"
	ListingActive   = "active"
	ListingArchived = "archived"
)

// Entitlement grants a user access to a paid target after a completed order.
// The unique key makes fulfilment idempotent, so a replayed payment webhook
// cannot create duplicates.
type Entitlement struct {
	Base
	UserID    uint64     `gorm:"uniqueIndex:idx_ent_user_target;not null" json:"user_id"`
	Kind      string     `gorm:"size:16;uniqueIndex:idx_ent_user_target;not null" json:"kind"`
	TargetID  uint64     `gorm:"uniqueIndex:idx_ent_user_target;not null" json:"target_id"`
	ListingID uint64     `gorm:"index" json:"listing_id"`
	OrderID   uint64     `gorm:"index" json:"order_id"`
	GrantedAt time.Time  `json:"granted_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}
