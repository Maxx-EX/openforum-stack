package model

import "time"

// Conversation types.
const (
	ConvDirect = "direct"
	ConvGroup  = "group"
)

// Message types.
const (
	MsgText   = "text"
	MsgImage  = "image"
	MsgVideo  = "video"
	MsgFile   = "file"
	MsgAudio  = "audio"
	MsgSystem = "system"
	MsgReply  = "reply"
	MsgNotice = "notice"
)

// Message status values.
const (
	MsgPending   = "pending"
	MsgSent      = "sent"
	MsgDelivered = "delivered"
	MsgRead      = "read"
	MsgFailed    = "failed"
	MsgRevoked   = "revoked"
)

// Conversation is a direct chat or a group chat.
type Conversation struct {
	Base
	PublicID      string     `gorm:"size:36;uniqueIndex" json:"public_id"`
	Type          string     `gorm:"size:16;index;not null" json:"type"`
	Title         string     `gorm:"size:96" json:"title"`
	AvatarURL     string     `gorm:"size:512" json:"avatar_url"`
	OwnerID       uint64     `json:"owner_id"`
	MemberCount   int        `gorm:"default:0" json:"member_count"`
	LastMessageID uint64     `json:"last_message_id"`
	LastMessageAt *time.Time `gorm:"index" json:"last_message_at"`
	// Direct chat key: "min:max" so a pair maps to exactly one conversation.
	DirectKey    string `gorm:"size:48;uniqueIndex" json:"-"`
	JoinMode     string `gorm:"size:16;default:open" json:"join_mode"` // open|approval|private
	Announcement string `gorm:"type:text" json:"announcement"`
	Category     string `gorm:"size:48;index" json:"category"`
	MutedAll     bool   `gorm:"default:false" json:"muted_all"`
}

// ConversationMember is a membership plus read cursor.
type ConversationMember struct {
	Base
	ConversationID uint64     `gorm:"uniqueIndex:idx_conv_member;not null" json:"conversation_id"`
	UserID         uint64     `gorm:"uniqueIndex:idx_conv_member;index;not null" json:"user_id"`
	Role           string     `gorm:"size:16;default:member" json:"role"` // owner|admin|member
	LastReadID     uint64     `gorm:"default:0" json:"last_read_id"`
	Muted          bool       `gorm:"default:false" json:"muted"`
	Pinned         bool       `gorm:"default:false" json:"pinned"`
	JoinedAt       time.Time  `json:"joined_at"`
	LeftAt         *time.Time `json:"left_at,omitempty"`
	MuteUntil      *time.Time `json:"mute_until,omitempty"`
	Nickname       string     `gorm:"size:64" json:"nickname"`
}

// Message is a persisted chat message. It is always written before fan-out.
type Message struct {
	Base
	ClientMsgID    string     `gorm:"size:64;index" json:"client_msg_id"`
	ConversationID uint64     `gorm:"index;not null" json:"conversation_id"`
	SenderID       uint64     `gorm:"index;not null" json:"sender_id"`
	Type           string     `gorm:"size:16;default:text" json:"type"`
	Body           string     `gorm:"type:text" json:"body"`
	Payload        string     `gorm:"type:text" json:"-"`
	ReplyToID      uint64     `gorm:"default:0" json:"reply_to_id"`
	Status         string     `gorm:"size:16;index;default:sent" json:"status"`
	Seq            int64      `gorm:"index" json:"seq"`
	EditedAt       *time.Time `json:"edited_at,omitempty"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	IP             string     `gorm:"size:64" json:"-"`
}

// MessageReceipt tracks per-user read state for group chats.
type MessageReceipt struct {
	Base
	MessageID uint64    `gorm:"uniqueIndex:idx_receipt;not null" json:"message_id"`
	UserID    uint64    `gorm:"uniqueIndex:idx_receipt;index;not null" json:"user_id"`
	ReadAt    time.Time `json:"read_at"`
}

// GroupInvite is an invitation / join request for a group chat.
type GroupInvite struct {
	Base
	ConversationID uint64 `gorm:"index;not null" json:"conversation_id"`
	InviterID      uint64 `json:"inviter_id"`
	InviteeID      uint64 `gorm:"index;not null" json:"invitee_id"`
	Status         string `gorm:"size:16;index;default:pending" json:"status"`
}

// PresenceEntry is a cached online record (also mirrored in Redis).
type PresenceEntry struct {
	Base
	UserID    uint64    `gorm:"uniqueIndex" json:"user_id"`
	LastSeen  time.Time `json:"last_seen"`
	DeviceCnt int       `gorm:"default:0" json:"device_count"`
}
