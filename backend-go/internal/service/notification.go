package service

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// NotifyInput describes one notification.
type NotifyInput struct {
	UserID     uint64
	Type       string
	ActorID    uint64
	TargetType string
	TargetID   uint64
	Title      string
	Body       string
	Payload    map[string]interface{}
	URL        string
}

var defaultNotifyPrefs = map[string]bool{
	"like": true, "comment": true, "reply": true, "follow": true, "mention": true,
	"system": true, "moderation": true, "message": true, "certification": true, "collection": true,
	"email": false, "push": true,
}

// Notify creates an in-app notification, pushes it over WebSocket and — when
// the user opted in — sends an email. Self-notifications are dropped.
func (s *Service) Notify(ctx context.Context, in NotifyInput) {
	if in.UserID == 0 || in.UserID == in.ActorID {
		return
	}
	if s.blockedBetween(ctx, in.UserID, in.ActorID) {
		return
	}
	if !s.notifyEnabled(ctx, in.UserID, in.Type) {
		return
	}
	payload := ""
	if in.Payload != nil {
		b, _ := json.Marshal(in.Payload)
		payload = string(b)
	}
	if in.URL != "" {
		if in.Payload == nil {
			b, _ := json.Marshal(map[string]string{"url": in.URL})
			payload = string(b)
		}
	}
	n := model.Notification{
		UserID: in.UserID, Type: in.Type, ActorID: in.ActorID,
		TargetType: in.TargetType, TargetID: in.TargetID,
		Title: in.Title, Body: in.Body, Payload: payload,
	}
	if err := s.DB.WithContext(ctx).Create(&n).Error; err != nil {
		return
	}
	if s.Hub != nil {
		s.Hub.SendToUser(in.UserID, "notification", map[string]interface{}{
			"id": n.ID, "type": n.Type, "title": n.Title, "body": n.Body,
			"target_type": n.TargetType, "target_id": n.TargetID, "created_at": n.CreatedAt,
			"actor_id": n.ActorID,
		})
	}
	if mailer := s.currentMail(); s.notifyEnabled(ctx, in.UserID, "email") && mailer != nil && mailer.Configured() {
		go s.sendNotificationEmail(in)
	}
	// Browser Web Push — the only real-time channel when no tab is open.
	// There is deliberately no native app in this product.
	if s.notifyEnabled(ctx, in.UserID, "push") {
		title := in.Title
		if title == "" {
			title = "OpenForum"
		}
		go s.PushToUser(context.Background(), in.UserID, PushPayload{
			Title: title,
			Body:  in.Body,
			URL:   in.URL,
			Tag:   in.Type,
		})
	}
}

func (s *Service) sendNotificationEmail(in NotifyInput) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var u model.User
	if err := s.DB.WithContext(ctx).Select("id, email, username").Take(&u, in.UserID).Error; err != nil || u.Email == nil {
		return
	}
	subject, html := s.notifyMail(ctx, in.Title, in.Body, s.Cfg.App.BaseURL, u.Username)
	if mailer := s.currentMail(); mailer != nil {
		_ = mailer.Send(ctx, *u.Email, subject, html, in.Title+"\n"+in.Body)
	}
}

func (s *Service) notifyEnabled(ctx context.Context, userID uint64, kind string) bool {
	def, ok := defaultNotifyPrefs[kind]
	if !ok {
		def = true
	}
	var us model.UserSetting
	if err := s.DB.WithContext(ctx).Where("user_id = ?", userID).Take(&us).Error; err != nil {
		return def
	}
	if us.NotifyJSON == "" {
		return def
	}
	var prefs map[string]bool
	if json.Unmarshal([]byte(us.NotifyJSON), &prefs) != nil {
		return def
	}
	if v, ok := prefs[kind]; ok {
		return v
	}
	return def
}

// ListNotifications returns a page of notifications.
func (s *Service) ListNotifications(ctx context.Context, userID uint64, onlyUnread bool, kind string, page, size int) ([]NotificationView, map[string]interface{}, error) {
	q := s.DB.WithContext(ctx).Model(&model.Notification{}).Where("user_id = ?", userID)
	if onlyUnread {
		q = q.Where("read_at IS NULL")
	}
	if kind != "" && kind != "all" {
		q = q.Where("type = ?", kind)
	}
	var total int64
	q.Count(&total)
	var rows []model.Notification
	err := q.Order("id DESC").Scopes(paginate(page, size)).Find(&rows).Error
	if err != nil {
		return nil, nil, err
	}
	// Decorate with actor names in a single query.
	actorIDs := make([]uint64, 0, len(rows))
	for _, r := range rows {
		if r.ActorID != 0 {
			actorIDs = append(actorIDs, r.ActorID)
		}
	}
	names := map[uint64]string{}
	if len(actorIDs) > 0 {
		var actors []struct {
			ID       uint64
			Username string
			Nickname string
		}
		s.DB.WithContext(ctx).Table("users").
			Select("users.id, users.username, COALESCE(user_profiles.nickname, users.username) AS nickname").
			Joins("LEFT JOIN user_profiles ON user_profiles.user_id = users.id").
			Where("users.id IN ?", actorIDs).Scan(&actors)
		for _, a := range actors {
			if a.Nickname != "" {
				names[a.ID] = a.Nickname
			} else {
				names[a.ID] = a.Username
			}
		}
	}
	out := make([]NotificationView, 0, len(rows))
	for _, r := range rows {
		v := NotificationView{Notification: r, ActorName: names[r.ActorID]}
		if r.Payload != "" {
			var p struct {
				URL string `json:"url"`
			}
			if json.Unmarshal([]byte(r.Payload), &p) == nil {
				v.URL = p.URL
			}
		}
		out = append(out, v)
	}
	return out, map[string]interface{}{
		"page": slicePage(page, size, total),
		"unread": s.UnreadCount(ctx, userID),
	}, nil
}

// NotificationView is a notification as the client sees it: the opaque payload
// is reduced to the one field a click needs, the destination URL.
type NotificationView struct {
	model.Notification
	ActorName string `json:"actor_name,omitempty"`
	URL       string `json:"url,omitempty"`
}

// UnreadCount returns the badge count.
func (s *Service) UnreadCount(ctx context.Context, userID uint64) int64 {
	var n int64
	s.DB.WithContext(ctx).Model(&model.Notification{}).
		Where("user_id = ? AND read_at IS NULL", userID).Count(&n)
	return n
}

// MarkRead marks specific notifications (or all) as read.
func (s *Service) MarkNotificationsRead(ctx context.Context, userID uint64, ids []uint64, all bool) error {
	q := s.DB.WithContext(ctx).Model(&model.Notification{}).Where("user_id = ? AND read_at IS NULL", userID)
	if !all {
		if len(ids) == 0 {
			return Invalid("no notification ids supplied")
		}
		q = q.Where("id IN ?", ids)
	}
	return q.Update("read_at", Now()).Error
}

// DeleteNotifications removes notifications owned by the user.
func (s *Service) DeleteNotifications(ctx context.Context, userID uint64, ids []uint64) error {
	if len(ids) == 0 {
		return Invalid("no notification ids supplied")
	}
	return s.DB.WithContext(ctx).Where("user_id = ? AND id IN ?", userID, ids).
		Delete(&model.Notification{}).Error
}

// NotificationPrefs returns the effective preferences.
func (s *Service) NotificationPrefs(ctx context.Context, userID uint64) map[string]bool {
	out := map[string]bool{}
	for k, v := range defaultNotifyPrefs {
		out[k] = v
	}
	var us model.UserSetting
	if err := s.DB.WithContext(ctx).Where("user_id = ?", userID).Take(&us).Error; err == nil && us.NotifyJSON != "" {
		var prefs map[string]bool
		if json.Unmarshal([]byte(us.NotifyJSON), &prefs) == nil {
			for k, v := range prefs {
				// Security-critical notifications cannot be fully disabled.
				if k == "moderation" || k == "system" {
					out[k] = true
					continue
				}
				out[k] = v
			}
		}
	}
	out["moderation"] = true
	out["system"] = true
	return out
}

// SetNotificationPrefs stores preferences, keeping mandatory channels on.
func (s *Service) SetNotificationPrefs(ctx context.Context, userID uint64, prefs map[string]bool) error {
	for k := range prefs {
		if _, ok := defaultNotifyPrefs[k]; !ok {
			return Invalid("unknown notification type %q", k)
		}
	}
	prefs["moderation"] = true
	prefs["system"] = true
	b, _ := json.Marshal(prefs)
	return s.DB.WithContext(ctx).Model(&model.UserSetting{}).Where("user_id = ?", userID).
		Update("notify_json", string(b)).Error
}

// recordAuditFor is a convenience used by handlers that already have a context.
func (s *Service) recordAuditFor(ctx context.Context, action string, userID, targetID uint64, detail string) {
	s.Audit(ctx, AuditEvent{ActorID: userID, Action: action, TargetType: "user", TargetID: targetID, Detail: detail})
}

var _ = gorm.ErrRecordNotFound
