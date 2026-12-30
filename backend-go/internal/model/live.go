package model

import "time"

// Live session status.
const (
	LiveScheduled = "scheduled"
	LiveOnAir     = "live"
	LiveEnded     = "ended"
	LiveCancelled = "cancelled"
)

// LiveSession is a scheduled or running stream. The actual video pipeline is
// deliberately external (OBS to a platform, or any embeddable player): a
// self-hosted community needs the room, the reminder and the chat far more than
// it needs to run its own transcoder.
type LiveSession struct {
	Base
	HostID        uint64     `gorm:"index;not null" json:"host_id"`
	Title         string     `gorm:"size:190;not null" json:"title"`
	Summary       string     `gorm:"size:512" json:"summary"`
	CoverURL      string     `gorm:"size:512" json:"cover_url"`
	Provider      string     `gorm:"size:32;default:custom" json:"provider"` // custom|bilibili|youtube|twitch|douyin
	EmbedURL      string     `gorm:"size:1024" json:"embed_url"`             // iframe src or watch page
	Status        string     `gorm:"size:16;index;default:scheduled" json:"status"`
	Visibility    string     `gorm:"size:16;default:public" json:"visibility"`
	ChatEnabled   bool       `gorm:"default:true" json:"chat_enabled"`
	StartsAt      *time.Time `gorm:"index" json:"starts_at,omitempty"`
	StartedAt     *time.Time `json:"started_at,omitempty"`
	EndedAt       *time.Time `json:"ended_at,omitempty"`
	ViewerCount   int64      `gorm:"default:0" json:"viewer_count"`
	ReminderCount int64      `gorm:"default:0" json:"reminder_count"`
	PostID        uint64     `gorm:"default:0" json:"post_id"` // optional recap/discussion thread
	CancelReason  string     `gorm:"size:255" json:"cancel_reason,omitempty"`
}

// LiveReminder is "remind me when this starts", one row per member.
type LiveReminder struct {
	Base
	LiveID   uint64 `gorm:"uniqueIndex:idx_live_remind;not null" json:"live_id"`
	UserID   uint64 `gorm:"uniqueIndex:idx_live_remind;not null" json:"user_id"`
	Notified bool   `gorm:"default:false" json:"notified"`
}

// LiveMessage is a line in a room's chat. Kept apart from IM: it is public,
// ephemeral in feel, and must never show up in a member's private inbox.
type LiveMessage struct {
	Base
	LiveID  uint64 `gorm:"index;not null" json:"live_id"`
	UserID  uint64 `gorm:"index;not null" json:"user_id"`
	Content string `gorm:"size:500;not null" json:"content"`
	Status  string `gorm:"size:16;default:visible" json:"status"` // visible|hidden
}
