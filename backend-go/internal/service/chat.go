package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// ConversationView is a chat list entry.
type ConversationView struct {
	model.Conversation
	LastMessage *MessageView `json:"last_message,omitempty"`
	Unread      int64        `json:"unread"`
	Muted       bool         `json:"muted"`
	Pinned      bool         `json:"pinned"`
	Role        string       `json:"my_role"`
	Peer        *PublicUser  `json:"peer,omitempty"`
	Members     []PublicUser `json:"members,omitempty"`
}

// MessageView decorates a message with sender info.
type MessageView struct {
	model.Message
	SenderName   string `json:"sender_name"`
	SenderAvatar string `json:"sender_avatar"`
	Mine         bool   `json:"mine"`
	ClientMsgID  string `json:"client_msg_id"`
}

// OpenDirect returns (creating if needed) the direct conversation of two users.
func (s *Service) OpenDirect(ctx context.Context, userID, peerID uint64) (*model.Conversation, error) {
	if userID == peerID {
		return nil, Invalid("cannot open a direct chat with yourself")
	}
	var peer model.User
	if err := s.DB.WithContext(ctx).Take(&peer, peerID).Error; err != nil {
		return nil, ErrNotFound
	}
	if s.blockedBetween(ctx, userID, peerID) {
		return nil, ErrForbidden
	}
	var setting model.UserSetting
	if err := s.DB.WithContext(ctx).Where("user_id = ?", peerID).Take(&setting).Error; err == nil {
		switch setting.DMPrivacy {
		case "none":
			return nil, fmt.Errorf("%w: this user does not accept direct messages", ErrForbidden)
		case "followers":
			var n int64
			s.DB.WithContext(ctx).Model(&model.Follow{}).
				Where("follower_id = ? AND followee_id = ?", userID, peerID).Count(&n)
			if n == 0 {
				return nil, fmt.Errorf("%w: only followers can message this user", ErrForbidden)
			}
		}
	}

	minID, maxID := userID, peerID
	if minID > maxID {
		minID, maxID = maxID, minID
	}
	key := fmt.Sprintf("%d:%d", minID, maxID)
	var conv model.Conversation
	if err := s.DB.WithContext(ctx).Where("direct_key = ?", key).Take(&conv).Error; err != nil {
		if err != gorm.ErrRecordNotFound {
			return nil, err
		}
		conv = model.Conversation{PublicID: NewPublicID(), Type: model.ConvDirect, DirectKey: key,
			MemberCount: 2, JoinMode: "private"}
		if err := s.tx(ctx, func(tx *gorm.DB) error {
			if err := tx.Create(&conv).Error; err != nil {
				return err
			}
			for _, uid := range []uint64{userID, peerID} {
				if err := tx.Create(&model.ConversationMember{
					ConversationID: conv.ID, UserID: uid, Role: "member", JoinedAt: Now(),
				}).Error; err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return &conv, nil
}

// CreateGroup creates a group chat owned by the caller.
func (s *Service) CreateGroup(ctx context.Context, ownerID uint64, title string, memberIDs []uint64, joinMode string) (*model.Conversation, error) {
	title = strings.TrimSpace(title)
	if len([]rune(title)) < 2 || len([]rune(title)) > 48 {
		return nil, Invalid("group name must be 2-48 characters")
	}
	if len(memberIDs) > 200 {
		return nil, Invalid("too many members")
	}
	if joinMode == "" {
		joinMode = "approval"
	}
	switch joinMode {
	case "open", "approval", "private":
	default:
		return nil, Invalid("invalid join mode")
	}
	conv := model.Conversation{PublicID: NewPublicID(), Type: model.ConvGroup, Title: title,
		OwnerID: ownerID, JoinMode: joinMode, MemberCount: 1}
	err := s.tx(ctx, func(tx *gorm.DB) error {
		if err := tx.Create(&conv).Error; err != nil {
			return err
		}
		if err := tx.Create(&model.ConversationMember{ConversationID: conv.ID, UserID: ownerID,
			Role: "owner", JoinedAt: Now()}).Error; err != nil {
			return err
		}
		for _, uid := range dedupeIDs(memberIDs, ownerID) {
			if err := tx.Create(&model.ConversationMember{ConversationID: conv.ID, UserID: uid,
				Role: "member", JoinedAt: Now()}).Error; err != nil {
				continue
			}
			tx.Model(&model.Conversation{}).Where("id = ?", conv.ID).
				UpdateColumn("member_count", gorm.Expr("member_count + 1"))
		}
		return tx.Create(&model.Message{ConversationID: conv.ID, SenderID: ownerID, Type: model.MsgSystem,
			Body: "Group created", Status: model.MsgSent, Seq: 1}).Error
	})
	if err != nil {
		return nil, err
	}
	return &conv, nil
}

func dedupeIDs(ids []uint64, exclude uint64) []uint64 {
	seen := map[uint64]bool{exclude: true}
	out := make([]uint64, 0, len(ids))
	for _, id := range ids {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// Conversations lists a user's chats ordered by recent activity.
func (s *Service) Conversations(ctx context.Context, userID uint64) ([]ConversationView, error) {
	var members []model.ConversationMember
	if err := s.DB.WithContext(ctx).Where("user_id = ? AND left_at IS NULL", userID).
		Order("pinned DESC, id DESC").Limit(200).Find(&members).Error; err != nil {
		return nil, err
	}
	convIDs := make([]uint64, 0, len(members))
	memberByConv := map[uint64]model.ConversationMember{}
	for _, m := range members {
		convIDs = append(convIDs, m.ConversationID)
		memberByConv[m.ConversationID] = m
	}
	if len(convIDs) == 0 {
		return []ConversationView{}, nil
	}
	var convs []model.Conversation
	if err := s.DB.WithContext(ctx).Where("id IN ?", convIDs).Find(&convs).Error; err != nil {
		return nil, err
	}
	byID := map[uint64]model.Conversation{}
	for _, c := range convs {
		byID[c.ID] = c
	}
	out := make([]ConversationView, 0, len(convs))
	for _, c := range convs {
		m := memberByConv[c.ID]
		view := ConversationView{Conversation: c, Muted: m.Muted, Pinned: m.Pinned, Role: m.Role}
		// Unread count: messages after the read cursor not sent by the user.
		var unread int64
		s.DB.WithContext(ctx).Model(&model.Message{}).
			Where("conversation_id = ? AND id > ? AND sender_id <> ?", c.ID, m.LastReadID, userID).
			Count(&unread)
		view.Unread = unread
		if c.LastMessageID != 0 {
			if mv, err := s.messageByID(ctx, c.LastMessageID, userID); err == nil {
				view.LastMessage = mv
			}
		}
		if c.Type == model.ConvDirect {
			var peerID uint64
			s.DB.WithContext(ctx).Model(&model.ConversationMember{}).
				Where("conversation_id = ? AND user_id <> ?", c.ID, userID).Limit(1).Pluck("user_id", &peerID)
			if peerID != 0 {
				if pu, err := s.PublicUserByID(ctx, peerID, userID); err == nil {
					view.Peer = pu
					view.Title = pu.Nickname
					view.AvatarURL = pu.AvatarURL
				}
			}
		}
		out = append(out, view)
	}
	// Pinned first, then most recent activity.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		return timeOf(out[i].LastMessageAt).After(timeOf(out[j].LastMessageAt))
	})
	return out, nil
}

func timeOf(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// SendMessage persists then broadcasts a message. Persistence happens first so
// a delivery failure never loses history.
func (s *Service) SendMessage(ctx context.Context, senderID, convID uint64, msgType, body, clientMsgID string, payload map[string]interface{}, replyTo uint64, ip string) (*MessageView, error) {
	if len(body) > 20000 {
		return nil, Invalid("message too long")
	}
	switch msgType {
	case "", model.MsgText:
		msgType = model.MsgText
	case model.MsgImage, model.MsgFile, model.MsgAudio, model.MsgVideo:
		if payload == nil || payload["key"] == nil {
			return nil, Invalid("attachment payload required")
		}
	case model.MsgSystem, model.MsgNotice:
		return nil, ErrForbidden
	}
	if msgType == model.MsgText && strings.TrimSpace(body) == "" {
		return nil, Invalid("message body is required")
	}

	var conv model.Conversation
	if err := s.DB.WithContext(ctx).Take(&conv, convID).Error; err != nil {
		return nil, ErrNotFound
	}
	var member model.ConversationMember
	if err := s.DB.WithContext(ctx).Where("conversation_id = ? AND user_id = ? AND left_at IS NULL", convID, senderID).
		Take(&member).Error; err != nil {
		return nil, ErrForbidden
	}
	if member.MuteUntil != nil && Now().Before(*member.MuteUntil) {
		return nil, fmt.Errorf("%w: you are muted in this group", ErrForbidden)
	}
	if conv.Type == model.ConvDirect {
		var peerID uint64
		s.DB.WithContext(ctx).Model(&model.ConversationMember{}).
			Where("conversation_id = ? AND user_id <> ?", convID, senderID).Limit(1).Pluck("user_id", &peerID)
		if s.blockedBetween(ctx, senderID, peerID) {
			return nil, ErrForbidden
		}
	}
	// Client-side idempotency: the same client_msg_id returns the stored row.
	if clientMsgID != "" {
		var existing model.Message
		if err := s.DB.WithContext(ctx).Where("sender_id = ? AND client_msg_id = ?", senderID, clientMsgID).
			Take(&existing).Error; err == nil {
			return s.messageByID(ctx, existing.ID, senderID)
		}
	}

	var payloadStr string
	if payload != nil {
		b, _ := json.Marshal(payload)
		payloadStr = string(b)
	}
	cleanBody := body
	if msgType == model.MsgText {
		cleanBody = s.San.Text(body)
		decision, _ := s.moderate(ctx, senderID, "message", cleanBody)
		cleanBody = s.MaskText(ctx, cleanBody)
		if decision.Action == "block" {
			return nil, Invalid("message violates community rules")
		}
	}
	msg := model.Message{
		ClientMsgID: clientMsgID, ConversationID: convID, SenderID: senderID,
		Type: msgType, Body: cleanBody, Payload: payloadStr, ReplyToID: replyTo,
		Status: model.MsgSent, IP: ip,
	}
	err := s.tx(ctx, func(tx *gorm.DB) error {
		var maxSeq int64
		tx.Model(&model.Message{}).Where("conversation_id = ?", convID).Select("COALESCE(MAX(seq),0)").Scan(&maxSeq)
		msg.Seq = maxSeq + 1
		if err := tx.Create(&msg).Error; err != nil {
			return err
		}
		now := Now()
		if err := tx.Model(&model.Conversation{}).Where("id = ?", convID).Updates(map[string]interface{}{
			"last_message_id": msg.ID, "last_message_at": now,
		}).Error; err != nil {
			return err
		}
		return tx.Model(&model.ConversationMember{}).
			Where("conversation_id = ? AND user_id = ?", convID, senderID).
			Update("last_read_id", msg.ID).Error
	})
	if err != nil {
		return nil, err
	}

	view, _ := s.messageByID(ctx, msg.ID, senderID)
	s.fanoutMessage(ctx, &conv, &msg, view)
	return view, nil
}

func (s *Service) fanoutMessage(ctx context.Context, conv *model.Conversation, msg *model.Message, view *MessageView) {
	var memberIDs []uint64
	s.DB.WithContext(ctx).Model(&model.ConversationMember{}).
		Where("conversation_id = ? AND left_at IS NULL AND user_id <> ?", conv.ID, msg.SenderID).
		Pluck("user_id", &memberIDs)
	if s.Hub != nil {
		payload := map[string]interface{}{
			"conversation_id": conv.ID, "message": view,
			"conversation": map[string]interface{}{"id": conv.ID, "public_id": conv.PublicID,
				"type": conv.Type, "title": conv.Title, "avatar_url": conv.AvatarURL},
		}
		for _, uid := range memberIDs {
			s.Hub.SendToUser(uid, "message", payload)
		}
	}
	for _, uid := range memberIDs {
		if s.Hub != nil && s.Hub.IsOnline(uid) {
			continue // online users already have the realtime event
		}
		s.Notify(ctx, NotifyInput{UserID: uid, Type: "message", ActorID: msg.SenderID,
			TargetType: "conversation", TargetID: conv.ID, Title: "New message",
			Body: truncate(msg.Body, 120), URL: "/messages/" + fmt.Sprint(conv.ID)})
	}
}

func (s *Service) messageByID(ctx context.Context, id, viewerID uint64) (*MessageView, error) {
	var m model.Message
	if err := s.DB.WithContext(ctx).Take(&m, id).Error; err != nil {
		return nil, ErrNotFound
	}
	return s.decorateMessage(ctx, viewerID, m)
}

func (s *Service) decorateMessage(ctx context.Context, viewerID uint64, m model.Message) (*MessageView, error) {
	v := &MessageView{Message: m, Mine: m.SenderID == viewerID}
	var u struct {
		Username string
		Nickname string
		Avatar   string
	}
	s.DB.WithContext(ctx).Table("users").
		Select("users.username, COALESCE(user_profiles.nickname, users.username) AS nickname, COALESCE(user_profiles.avatar_url,'') AS avatar").
		Joins("LEFT JOIN user_profiles ON user_profiles.user_id = users.id").
		Where("users.id = ?", m.SenderID).Scan(&u)
	v.SenderName = u.Nickname
	if v.SenderName == "" {
		v.SenderName = u.Username
	}
	v.SenderAvatar = u.Avatar
	if m.RevokedAt != nil {
		v.Body = ""
		v.Payload = ""
	}
	return v, nil
}

// Messages returns history ordered by id, supporting "before" paging.
func (s *Service) Messages(ctx context.Context, userID, convID, beforeID uint64, limit int) ([]MessageView, bool, error) {
	var member model.ConversationMember
	if err := s.DB.WithContext(ctx).Where("conversation_id = ? AND user_id = ?", convID, userID).
		Take(&member).Error; err != nil {
		return nil, false, ErrForbidden
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	q := s.DB.WithContext(ctx).Where("conversation_id = ?", convID)
	if beforeID != 0 {
		q = q.Where("id < ?", beforeID)
	}
	var rows []model.Message
	if err := q.Order("id DESC").Limit(limit + 1).Find(&rows).Error; err != nil {
		return nil, false, err
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	// Reverse into chronological order.
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	out := make([]MessageView, 0, len(rows))
	for _, m := range rows {
		v, err := s.decorateMessage(ctx, userID, m)
		if err != nil {
			continue
		}
		out = append(out, *v)
	}
	return out, hasMore, nil
}

// MarkRead advances the read cursor and reports unread deltas.
func (s *Service) MarkRead(ctx context.Context, userID, convID, lastID uint64) error {
	var member model.ConversationMember
	if err := s.DB.WithContext(ctx).Where("conversation_id = ? AND user_id = ?", convID, userID).
		Take(&member).Error; err != nil {
		return ErrForbidden
	}
	if lastID > member.LastReadID {
		if err := s.DB.Model(&model.ConversationMember{}).Where("id = ?", member.ID).
			Update("last_read_id", lastID).Error; err != nil {
			return err
		}
	}
	if s.Hub != nil {
		var memberIDs []uint64
		s.DB.WithContext(ctx).Model(&model.ConversationMember{}).
			Where("conversation_id = ? AND user_id <> ?", convID, userID).Pluck("user_id", &memberIDs)
		for _, uid := range memberIDs {
			s.Hub.SendToUser(uid, "read", map[string]interface{}{
				"conversation_id": convID, "user_id": userID, "last_read_id": lastID,
			})
		}
	}
	return nil
}

// RevokeMessage retracts a message within the allowed window.
func (s *Service) RevokeMessage(ctx context.Context, userID, messageID uint64) error {
	var m model.Message
	if err := s.DB.WithContext(ctx).Take(&m, messageID).Error; err != nil {
		return ErrNotFound
	}
	var member model.ConversationMember
	isAdmin := false
	if err := s.DB.WithContext(ctx).Where("conversation_id = ? AND user_id = ?", m.ConversationID, userID).
		Take(&member).Error; err == nil {
		isAdmin = member.Role == "owner" || member.Role == "admin"
	}
	if m.SenderID != userID && !isAdmin {
		return ErrForbidden
	}
	if m.SenderID == userID && Now().Sub(m.CreatedAt) > 2*time.Hour && !isAdmin {
		return fmt.Errorf("%w: messages can only be recalled within 2 hours", ErrForbidden)
	}
	if err := s.DB.WithContext(ctx).Model(&model.Message{}).Where("id = ?", messageID).
		Updates(map[string]interface{}{"status": model.MsgRevoked, "revoked_at": Now(), "body": ""}).Error; err != nil {
		return err
	}
	if s.Hub != nil {
		var memberIDs []uint64
		s.DB.WithContext(ctx).Model(&model.ConversationMember{}).
			Where("conversation_id = ?", m.ConversationID).Pluck("user_id", &memberIDs)
		for _, uid := range memberIDs {
			s.Hub.SendToUser(uid, "message_revoked", map[string]interface{}{
				"conversation_id": m.ConversationID, "message_id": messageID,
			})
		}
	}
	return nil
}

// GroupMembers lists members of a group.
func (s *Service) GroupMembers(ctx context.Context, userID, convID uint64) ([]PublicUser, error) {
	var n int64
	s.DB.WithContext(ctx).Model(&model.ConversationMember{}).
		Where("conversation_id = ? AND user_id = ?", convID, userID).Count(&n)
	if n == 0 {
		return nil, ErrForbidden
	}
	var ids []uint64
	s.DB.WithContext(ctx).Model(&model.ConversationMember{}).
		Where("conversation_id = ? AND left_at IS NULL", convID).Pluck("user_id", &ids)
	return s.usersByIDs(ctx, ids, userID)
}

// AddGroupMembers invites users into a group.
func (s *Service) AddGroupMembers(ctx context.Context, actorID, convID uint64, userIDs []uint64) error {
	var conv model.Conversation
	if err := s.DB.WithContext(ctx).Take(&conv, convID).Error; err != nil {
		return ErrNotFound
	}
	if conv.Type != model.ConvGroup {
		return Invalid("not a group conversation")
	}
	var actor model.ConversationMember
	if err := s.DB.WithContext(ctx).Where("conversation_id = ? AND user_id = ?", convID, actorID).
		Take(&actor).Error; err != nil {
		return ErrForbidden
	}
	if actor.Role != "owner" && actor.Role != "admin" && conv.OwnerID != actorID {
		return ErrForbidden
	}
	for _, uid := range dedupeIDs(userIDs, 0) {
		var existing model.ConversationMember
		if err := s.DB.WithContext(ctx).Where("conversation_id = ? AND user_id = ?", convID, uid).
			Take(&existing).Error; err == nil {
			if existing.LeftAt != nil {
				s.DB.Model(&model.ConversationMember{}).Where("id = ?", existing.ID).Update("left_at", nil)
			}
			continue
		}
		if err := s.DB.Create(&model.ConversationMember{ConversationID: convID, UserID: uid,
			Role: "member", JoinedAt: Now()}).Error; err != nil {
			continue
		}
		s.DB.Model(&model.Conversation{}).Where("id = ?", convID).
			UpdateColumn("member_count", gorm.Expr("member_count + 1"))
		s.DB.Create(&model.Message{ConversationID: convID, SenderID: actorID, Type: model.MsgSystem,
			Body: "A member joined the group", Status: model.MsgSent})
		if s.Hub != nil {
			s.Hub.SendToUser(uid, "conversation_added", map[string]interface{}{"conversation_id": convID})
		}
	}
	return nil
}

// RemoveGroupMember removes (or leaves) a member.
func (s *Service) RemoveGroupMember(ctx context.Context, actorID, convID, targetID uint64, ban bool) error {
	var conv model.Conversation
	if err := s.DB.WithContext(ctx).Take(&conv, convID).Error; err != nil {
		return ErrNotFound
	}
	var actor model.ConversationMember
	if err := s.DB.WithContext(ctx).Where("conversation_id = ? AND user_id = ?", convID, actorID).
		Take(&actor).Error; err != nil {
		return ErrForbidden
	}
	isOwner := conv.OwnerID == actorID || actor.Role == "owner"
	isAdmin := actor.Role == "admin"
	if targetID != actorID && !isOwner && !isAdmin {
		return ErrForbidden
	}
	if targetID == conv.OwnerID && !isOwner {
		return ErrForbidden
	}
	if ban {
		until := Now().AddDate(0, 0, 7)
		s.DB.Model(&model.ConversationMember{}).
			Where("conversation_id = ? AND user_id = ?", convID, targetID).
			Update("mute_until", until)
	}
	s.DB.Model(&model.ConversationMember{}).
		Where("conversation_id = ? AND user_id = ?", convID, targetID).
		Update("left_at", Now())
	s.DB.Model(&model.Conversation{}).Where("id = ?", convID).
		UpdateColumn("member_count", gorm.Expr("MAX(member_count - 1, 0)"))
	return nil
}

// SetMemberRole promotes or demotes a group member.
func (s *Service) SetMemberRole(ctx context.Context, actorID, convID, targetID uint64, role string) error {
	var conv model.Conversation
	if err := s.DB.WithContext(ctx).Take(&conv, convID).Error; err != nil {
		return ErrNotFound
	}
	if conv.OwnerID != actorID {
		return ErrForbidden
	}
	if role != "admin" && role != "member" {
		return Invalid("role must be admin or member")
	}
	res := s.DB.Model(&model.ConversationMember{}).
		Where("conversation_id = ? AND user_id = ?", convID, targetID).Update("role", role)
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// SearchMessages searches within the caller's conversations.
func (s *Service) SearchMessages(ctx context.Context, userID uint64, keyword string, limit int) ([]MessageView, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return []MessageView{}, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var convIDs []uint64
	s.DB.WithContext(ctx).Model(&model.ConversationMember{}).
		Where("user_id = ?", userID).Pluck("conversation_id", &convIDs)
	if len(convIDs) == 0 {
		return []MessageView{}, nil
	}
	var rows []model.Message
	if err := s.DB.WithContext(ctx).Where("conversation_id IN ? AND LOWER(body) LIKE LOWER(?) AND status <> ?",
		convIDs, "%"+keyword+"%", model.MsgRevoked).Order("id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]MessageView, 0, len(rows))
	for _, m := range rows {
		if v, err := s.decorateMessage(ctx, userID, m); err == nil {
			out = append(out, *v)
		}
	}
	return out, nil
}

// ConversationDetail returns one conversation with members.
func (s *Service) ConversationDetail(ctx context.Context, userID, convID uint64) (*ConversationView, error) {
	var conv model.Conversation
	if err := s.DB.WithContext(ctx).Take(&conv, convID).Error; err != nil {
		return nil, ErrNotFound
	}
	var m model.ConversationMember
	if err := s.DB.WithContext(ctx).Where("conversation_id = ? AND user_id = ?", convID, userID).
		Take(&m).Error; err != nil {
		return nil, ErrForbidden
	}
	view := &ConversationView{Conversation: conv, Muted: m.Muted, Pinned: m.Pinned, Role: m.Role}
	if conv.Type == model.ConvGroup {
		members, _ := s.GroupMembers(ctx, userID, convID)
		view.Members = members
	}
	return view, nil
}
