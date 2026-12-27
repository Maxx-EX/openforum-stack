package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/middleware"
	"github.com/openforum/openforum/backend-go/internal/model"
)

// ChannelInput is the create/update payload for a channel.
type ChannelInput struct {
	Slug         string   `json:"slug"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	AvatarURL    string   `json:"avatar_url"`
	CoverURL     string   `json:"cover_url"`
	Visibility   string   `json:"visibility"`
	Kind         string   `json:"kind"`
	PriceCents   int64    `json:"price_cents"`
	Currency     string   `json:"currency"`
	Category     string   `json:"category"`
	Tags         []string `json:"tags"`
	Announcement string   `json:"announcement"`
}

// ChannelRequirements tells the client why the create button may be locked.
// Channels are a distribution tool, so the instance only hands them out once an
// account actually has an audience: 100k followers by default.
type ChannelRequirements struct {
	RequiredFollowers int64  `json:"required_followers"`
	Followers         int64  `json:"followers"`
	Allowed           bool   `json:"allowed"`
	Staff             bool   `json:"staff"`
	Reason            string `json:"reason,omitempty"`
}

// ChannelGateError carries the numbers so the UI can render a progress bar
// instead of a bare "forbidden".
type ChannelGateError struct {
	Required  int64
	Followers int64
}

func (e *ChannelGateError) Error() string {
	return fmt.Sprintf("creating a channel needs %d followers, you have %d", e.Required, e.Followers)
}

// RequireChannelCreator is the single source of truth for the follower gate.
func (s *Service) RequireChannelCreator(ctx context.Context, userID uint64) error {
	req := s.ChannelCreateRequirements(ctx, userID)
	if req.Allowed {
		return nil
	}
	return &ChannelGateError{Required: req.RequiredFollowers, Followers: req.Followers}
}

func (s *Service) ChannelCreateRequirements(ctx context.Context, userID uint64) ChannelRequirements {
	required := s.settingInt(ctx, "channel.create_min_followers", 100000)
	staff := middleware.RoleRank(s.userRole(ctx, userID)) >= 5
	var u model.User
	followers := int64(0)
	if err := s.DB.WithContext(ctx).Select("follower_count").Take(&u, userID).Error; err == nil {
		followers = int64(u.FollowerCount)
	}
	req := ChannelRequirements{RequiredFollowers: required, Followers: followers, Staff: staff}
	switch {
	case staff:
		req.Allowed, req.Reason = true, "staff"
	case followers >= required:
		req.Allowed = true
	case required <= 0:
		req.Allowed = true
	default:
		req.Reason = "followers"
	}
	return req
}

// CreateChannel creates a subscription feed owned by the caller.
func (s *Service) CreateChannel(ctx context.Context, ownerID uint64, in ChannelInput) (*model.Channel, error) {
	if err := s.RequireChannelCreator(ctx, ownerID); err != nil {
		return nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	if len([]rune(in.Name)) < 2 || len([]rune(in.Name)) > 48 {
		return nil, Invalid("channel name must be 2-48 characters")
	}
	slug := strings.ToLower(strings.TrimSpace(in.Slug))
	if slug == "" {
		slug = slugify(in.Name)
	}
	if countRows(s.DB, &model.Channel{}, "slug = ?", slug) > 0 {
		return nil, ErrConflict
	}
	if in.Visibility == "" {
		in.Visibility = model.VisPublic
	}
	if in.Visibility == model.VisPaid && in.PriceCents <= 0 {
		return nil, Invalid("paid channels require a price")
	}
	if in.Currency == "" {
		in.Currency = "CNY"
	}
	c := model.Channel{
		Slug: slug, Name: in.Name, Description: s.San.Text(in.Description),
		AvatarURL: in.AvatarURL, CoverURL: in.CoverURL, OwnerID: ownerID,
		Visibility: in.Visibility, Kind: orDefault(in.Kind, "community"),
		PriceCents: in.PriceCents, Currency: in.Currency, Category: in.Category,
		Tags: mustJSON(in.Tags), Announcement: s.San.Text(in.Announcement),
	}
	if err := s.DB.WithContext(ctx).Create(&c).Error; err != nil {
		return nil, err
	}
	// Owners are implicit subscribers.
	s.DB.WithContext(ctx).Create(&model.ChannelSubscription{ChannelID: c.ID, UserID: ownerID, Source: "owner"})
	s.Audit(ctx, AuditEvent{ActorID: ownerID, Action: "channel.create", TargetType: "channel", TargetID: c.ID, Detail: c.Name})
	return &c, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func slugify(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case r == ' ' || r == '-' || r == '_' || r == '.':
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = NewPublicID()[:8]
	}
	return out
}

// UpdateChannel edits channel metadata (owner or admin).
func (s *Service) UpdateChannel(ctx context.Context, actorID uint64, isAdmin bool, id uint64, in ChannelInput) error {
	var c model.Channel
	if err := s.DB.WithContext(ctx).Take(&c, id).Error; err != nil {
		return ErrNotFound
	}
	if c.OwnerID != actorID && !isAdmin {
		return ErrForbidden
	}
	updates := map[string]interface{}{}
	if in.Name != "" {
		updates["name"] = truncate(in.Name, 48)
	}
	if in.Description != "" {
		updates["description"] = s.San.Text(in.Description)
	}
	if in.AvatarURL != "" {
		updates["avatar_url"] = in.AvatarURL
	}
	if in.CoverURL != "" {
		updates["cover_url"] = in.CoverURL
	}
	if in.Visibility != "" {
		updates["visibility"] = in.Visibility
	}
	if in.PriceCents >= 0 {
		updates["price_cents"] = in.PriceCents
	}
	if in.Category != "" {
		updates["category"] = in.Category
	}
	if in.Tags != nil {
		updates["tags"] = mustJSON(in.Tags)
	}
	if in.Announcement != "" {
		updates["announcement"] = s.San.Text(in.Announcement)
	}
	if len(updates) == 0 {
		return Invalid("nothing to update")
	}
	if err := s.DB.WithContext(ctx).Model(&model.Channel{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return err
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "channel.update", TargetType: "channel", TargetID: id})
	return nil
}

// DeleteChannel removes an owned channel.
func (s *Service) DeleteChannel(ctx context.Context, actorID uint64, isAdmin bool, id uint64) error {
	var c model.Channel
	if err := s.DB.WithContext(ctx).Take(&c, id).Error; err != nil {
		return ErrNotFound
	}
	if c.OwnerID != actorID && !isAdmin {
		return ErrForbidden
	}
	if err := s.DB.WithContext(ctx).Delete(&model.Channel{}, id).Error; err != nil {
		return err
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "channel.delete", TargetType: "channel", TargetID: id})
	return nil
}

// MyChannels lists the channels a user owns, including private ones.
func (s *Service) MyChannels(ctx context.Context, ownerID uint64) ([]model.Channel, error) {
	var rows []model.Channel
	if err := s.DB.WithContext(ctx).Where("owner_id = ?", ownerID).
		Order("subscriber_count DESC, id DESC").Limit(50).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListChannels lists public channels by popularity.
func (s *Service) ListChannels(ctx context.Context, viewerID uint64, category, keyword string, page, size int) ([]map[string]interface{}, map[string]interface{}, error) {
	q := s.DB.WithContext(ctx).Model(&model.Channel{}).Where("visibility IN ?", []string{model.VisPublic, model.VisPaid})
	if category != "" {
		q = q.Where("category = ?", category)
	}
	if keyword != "" {
		q = q.Where("LOWER(name) LIKE LOWER(?) OR LOWER(description) LIKE LOWER(?)", "%"+keyword+"%", "%"+keyword+"%")
	}
	var total int64
	q.Count(&total)
	var rows []model.Channel
	if err := q.Order("subscriber_count DESC, id DESC").Scopes(paginate(page, size)).Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	subs := map[uint64]bool{}
	if viewerID != 0 && len(rows) > 0 {
		ids := make([]uint64, 0, len(rows))
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		var list []model.ChannelSubscription
		s.DB.WithContext(ctx).Where("user_id = ? AND channel_id IN ?", viewerID, ids).Find(&list)
		for _, l := range list {
			subs[l.ChannelID] = true
		}
	}
	out := make([]map[string]interface{}, 0, len(rows))
	for _, r := range rows {
		out = append(out, map[string]interface{}{"channel": r, "subscribed": subs[r.ID]})
	}
	return out, slicePage(page, size, total), nil
}

// ChannelDetail loads a channel plus the caller's subscription state.
func (s *Service) ChannelDetail(ctx context.Context, viewerID uint64, slug string) (map[string]interface{}, error) {
	var c model.Channel
	if err := s.DB.WithContext(ctx).Where("slug = ?", slug).Take(&c).Error; err != nil {
		return nil, ErrNotFound
	}
	var sub model.ChannelSubscription
	subscribed := false
	var expires *time.Time
	if viewerID != 0 {
		if err := s.DB.WithContext(ctx).Where("channel_id = ? AND user_id = ?", c.ID, viewerID).Take(&sub).Error; err == nil {
			subscribed = true
			expires = sub.ExpiresAt
		}
	}
	if c.Visibility == model.VisPrivate && c.OwnerID != viewerID {
		return nil, ErrForbidden
	}
	owner, _ := s.PublicUserByID(ctx, c.OwnerID, viewerID)
	return map[string]interface{}{"channel": c, "owner": owner, "subscribed": subscribed,
		"expires_at": expires}, nil
}

// SubscribeChannel subscribes to a free channel or returns the order needed for
// a paid one. Subscription state is never granted from the client side.
func (s *Service) SubscribeChannel(ctx context.Context, userID, channelID uint64) (map[string]interface{}, error) {
	var c model.Channel
	if err := s.DB.WithContext(ctx).Take(&c, channelID).Error; err != nil {
		return nil, ErrNotFound
	}
	if c.Visibility == model.VisPrivate {
		return nil, ErrForbidden
	}
	if c.Visibility == model.VisPaid {
		order, err := s.CreateOrder(ctx, userID, "channel", c.ID, c.Name, c.PriceCents, c.Currency, nil)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"requires_payment": true, "order": order}, nil
	}
	var existing model.ChannelSubscription
	if err := s.DB.WithContext(ctx).Where("channel_id = ? AND user_id = ?", channelID, userID).
		Take(&existing).Error; err == nil {
		return map[string]interface{}{"subscribed": true}, nil
	}
	err := s.tx(ctx, func(tx *gorm.DB) error {
		if err := tx.Create(&model.ChannelSubscription{ChannelID: channelID, UserID: userID, Source: "free"}).Error; err != nil {
			return err
		}
		return tx.Model(&model.Channel{}).Where("id = ?", channelID).
			UpdateColumn("subscriber_count", gorm.Expr("subscriber_count + 1")).Error
	})
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"subscribed": true}, nil
}

// UnsubscribeChannel removes a subscription.
func (s *Service) UnsubscribeChannel(ctx context.Context, userID, channelID uint64) error {
	res := s.DB.WithContext(ctx).Where("channel_id = ? AND user_id = ?", channelID, userID).
		Delete(&model.ChannelSubscription{})
	if res.RowsAffected == 0 {
		return nil
	}
	s.DB.Model(&model.Channel{}).Where("id = ?", channelID).
		UpdateColumn("subscriber_count", gorm.Expr("MAX(subscriber_count - 1, 0)"))
	return nil
}

// ChannelPosts lists posts published into a channel, enforcing paywalls.
func (s *Service) ChannelPosts(ctx context.Context, viewerID, channelID uint64, page, size int) ([]PostView, map[string]interface{}, error) {
	var c model.Channel
	if err := s.DB.WithContext(ctx).Take(&c, channelID).Error; err != nil {
		return nil, nil, ErrNotFound
	}
	subscribed := c.OwnerID == viewerID
	if !subscribed && viewerID != 0 {
		var n int64
		s.DB.WithContext(ctx).Model(&model.ChannelSubscription{}).
			Where("channel_id = ? AND user_id = ?", channelID, viewerID).Count(&n)
		subscribed = n > 0
	}
	if c.Visibility == model.VisPaid && !subscribed {
		return nil, nil, fmt.Errorf("%w: subscription required", ErrForbidden)
	}
	views, meta, err := s.ListPosts(ctx, viewerID, PostQuery{AuthorID: 0, Page: page, Size: size,
		Statuses: []string{model.PostPublished}})
	if err != nil {
		return nil, nil, err
	}
	// Filter to this channel only (kept separate from ListPosts for clarity).
	filtered := make([]PostView, 0, len(views))
	for _, v := range views {
		if v.ChannelID == channelID {
			filtered = append(filtered, v)
		}
	}
	return filtered, meta, nil
}
