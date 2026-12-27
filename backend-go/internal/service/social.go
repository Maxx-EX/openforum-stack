package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// FollowResult reports the resulting relationship state.
type FollowResult struct {
	Following bool   `json:"following"`
	Pending   bool   `json:"pending"`
	RequestID uint64 `json:"request_id,omitempty"`
}

// Follow creates (or re-activates) a follow edge. Private accounts produce a
// follow request instead.
func (s *Service) Follow(ctx context.Context, followerID, targetID uint64) (*FollowResult, error) {
	if followerID == 0 || targetID == 0 {
		return nil, Invalid("invalid user")
	}
	if followerID == targetID {
		return nil, Invalid("cannot follow yourself")
	}
	var target model.User
	if err := s.DB.WithContext(ctx).Take(&target, targetID).Error; err != nil {
		return nil, ErrNotFound
	}
	var profile model.UserProfile
	_ = s.DB.WithContext(ctx).Where("user_id = ?", targetID).Take(&profile).Error
	if s.blockedBetween(ctx, followerID, targetID) {
		return nil, ErrForbidden
	}

	if profile.PrivacyPrivate {
		var existing model.FollowRequest
		if err := s.DB.WithContext(ctx).Where("requester_id = ? AND target_id = ?", followerID, targetID).
			Take(&existing).Error; err == nil {
			if existing.Status == "pending" {
				return &FollowResult{Pending: true, RequestID: existing.ID}, nil
			}
		}
		req := model.FollowRequest{RequesterID: followerID, TargetID: targetID, Status: "pending"}
		if err := s.DB.WithContext(ctx).Create(&req).Error; err != nil {
			return nil, err
		}
		s.Notify(ctx, NotifyInput{UserID: targetID, Type: "follow", ActorID: followerID,
			TargetType: "user", TargetID: followerID, Title: "New follow request",
			Body: "Someone asked to follow you", URL: "/settings/follow-requests"})
		return &FollowResult{Pending: true, RequestID: req.ID}, nil
	}

	err := s.tx(ctx, func(tx *gorm.DB) error {
		var existing model.Follow
		e := tx.Where("follower_id = ? AND followee_id = ?", followerID, targetID).Take(&existing).Error
		if e == nil {
			return nil // already following
		}
		if e != gorm.ErrRecordNotFound {
			return e
		}
		if err := tx.Create(&model.Follow{FollowerID: followerID, FolloweeID: targetID}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.User{}).Where("id = ?", targetID).
			UpdateColumn("follower_count", gorm.Expr("follower_count + 1")).Error; err != nil {
			return err
		}
		return tx.Model(&model.User{}).Where("id = ?", followerID).
			UpdateColumn("following_count", gorm.Expr("following_count + 1")).Error
	})
	if err != nil {
		return nil, err
	}
	s.Notify(ctx, NotifyInput{UserID: targetID, Type: "follow", ActorID: followerID,
		TargetType: "user", TargetID: followerID, Title: "You have a new follower",
		Body: "Someone started following you", URL: "/user/" + target.PublicID})
	s.publishEvent(ctx, "user.followed", map[string]interface{}{"follower_id": followerID, "followee_id": targetID})
	s.bumpTask(ctx, followerID, "follow.create")
	return &FollowResult{Following: true}, nil
}

// Unfollow removes a follow edge.
func (s *Service) Unfollow(ctx context.Context, followerID, targetID uint64) error {
	var existing model.Follow
	if err := s.DB.WithContext(ctx).Where("follower_id = ? AND followee_id = ?", followerID, targetID).
		Take(&existing).Error; err != nil {
		return nil
	}
	return s.tx(ctx, func(tx *gorm.DB) error {
		if err := tx.Delete(&existing).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.User{}).Where("id = ?", targetID).
			UpdateColumn("follower_count", gorm.Expr("MAX(follower_count - 1, 0)")).Error; err != nil {
			return err
		}
		return tx.Model(&model.User{}).Where("id = ?", followerID).
			UpdateColumn("following_count", gorm.Expr("MAX(following_count - 1, 0)")).Error
	})
}

// ResolveFollowRequest approves or rejects a pending request.
func (s *Service) ResolveFollowRequest(ctx context.Context, ownerID, requestID uint64, approve bool) error {
	var req model.FollowRequest
	if err := s.DB.WithContext(ctx).Where("id = ? AND target_id = ?", requestID, ownerID).Take(&req).Error; err != nil {
		return ErrNotFound
	}
	if req.Status != "pending" {
		return Invalid("request already resolved")
	}
	status := "rejected"
	if approve {
		status = "approved"
	}
	if err := s.DB.WithContext(ctx).Model(&model.FollowRequest{}).Where("id = ?", requestID).
		Update("status", status).Error; err != nil {
		return err
	}
	if approve {
		_, err := s.Follow(ctx, req.RequesterID, ownerID)
		return err
	}
	return nil
}

// FollowList returns followers or following with profile data.
func (s *Service) FollowList(ctx context.Context, viewerID, userID uint64, kind string, page, size int) ([]PublicUser, map[string]interface{}, error) {
	var ids []uint64
	q := s.DB.WithContext(ctx).Model(&model.Follow{})
	if kind == "followers" {
		q = q.Where("followee_id = ?", userID)
		var total int64
		q.Count(&total)
		if err := q.Order("id DESC").Scopes(paginate(page, size)).Pluck("follower_id", &ids).Error; err != nil {
			return nil, nil, err
		}
		out, err := s.usersByIDs(ctx, ids, viewerID)
		return out, slicePage(page, size, total), err
	}
	q = q.Where("follower_id = ?", userID)
	var total int64
	q.Count(&total)
	if err := q.Order("id DESC").Scopes(paginate(page, size)).Pluck("followee_id", &ids).Error; err != nil {
		return nil, nil, err
	}
	out, err := s.usersByIDs(ctx, ids, viewerID)
	return out, slicePage(page, size, total), err
}

// usersByIDs hydrates a list of users preserving order.
func (s *Service) usersByIDs(ctx context.Context, ids []uint64, viewerID uint64) ([]PublicUser, error) {
	if len(ids) == 0 {
		return []PublicUser{}, nil
	}
	type row struct {
		ID        uint64
		PublicID  string
		Username  string
		Nickname  string
		Avatar    string
		Bio       string
		Verified  string
		Level     int
		Followers int
	}
	var rows []row
	s.DB.WithContext(ctx).Table("users").
		Select(`users.id, users.public_id, users.username,
			COALESCE(user_profiles.nickname, users.username) AS nickname,
			COALESCE(user_profiles.avatar_url,'') AS avatar,
			COALESCE(user_profiles.bio,'') AS bio,
			COALESCE(user_profiles.verified_type,'') AS verified,
			users.level, users.follower_count AS followers`).
		Joins("LEFT JOIN user_profiles ON user_profiles.user_id = users.id").
		Where("users.id IN ?", ids).Scan(&rows)
	byID := map[uint64]row{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	out := make([]PublicUser, 0, len(ids))
	for _, id := range ids {
		if r, ok := byID[id]; ok {
			out = append(out, PublicUser{ID: r.ID, PublicID: r.PublicID, Username: r.Username,
				Nickname: r.Nickname, AvatarURL: r.Avatar, Bio: r.Bio, VerifiedType: r.Verified,
				Level: r.Level, FollowerCount: r.Followers})
		}
	}
	return out, nil
}

// Block adds or removes a block/mute edge.
func (s *Service) Block(ctx context.Context, userID, targetID uint64, kind string, enable bool) error {
	if kind != "block" && kind != "mute" {
		return Invalid("kind must be block or mute")
	}
	if userID == targetID {
		return Invalid("cannot block yourself")
	}
	if enable {
		var existing model.Block
		if err := s.DB.WithContext(ctx).Where("user_id = ? AND target_id = ? AND kind = ?", userID, targetID, kind).
			Take(&existing).Error; err == nil {
			return nil
		}
		if err := s.DB.WithContext(ctx).Create(&model.Block{UserID: userID, TargetID: targetID, Kind: kind}).Error; err != nil {
			return err
		}
		if kind == "block" {
			// Blocking also severs follows in both directions.
			s.Unfollow(ctx, userID, targetID)
			s.Unfollow(ctx, targetID, userID)
		}
		return nil
	}
	return s.DB.WithContext(ctx).Where("user_id = ? AND target_id = ? AND kind = ?", userID, targetID, kind).
		Delete(&model.Block{}).Error
}

// BlockList returns the blocked/muted users.
func (s *Service) BlockList(ctx context.Context, userID uint64, kind string) ([]PublicUser, error) {
	var ids []uint64
	if err := s.DB.WithContext(ctx).Model(&model.Block{}).
		Where("user_id = ? AND kind = ?", userID, kind).Pluck("target_id", &ids).Error; err != nil {
		return nil, err
	}
	return s.usersByIDs(ctx, ids, userID)
}

// ProfileView is the public profile payload.
type ProfileView struct {
	PublicUser
	BackgroundURL string   `json:"background_url"`
	Gender        string   `json:"gender"`
	Region        string   `json:"region"`
	Birthday      string   `json:"birthday"`
	Tags          []string `json:"tags"`
	Links         []string `json:"links"`
	Modules       []string `json:"modules"`
	Theme         string   `json:"theme"`
	VisitCount    int64    `json:"visit_count"`
	LikeCount     int64    `json:"like_count"`
	IsSelf        bool     `json:"is_self"`
	IsFollowing   bool     `json:"is_following"`
	IsFollowedBy  bool     `json:"is_followed_by"`
	FollowPending bool     `json:"follow_pending"`
	Blocked       bool     `json:"blocked"`
	Private       bool     `json:"private"`
	Badges        []string `json:"badges"`
}

// Profile loads a profile by username or public id and records a visit.
func (s *Service) Profile(ctx context.Context, viewerID uint64, ident string) (*ProfileView, error) {
	var u model.User
	q := s.DB.WithContext(ctx).Where("public_id = ?", ident)
	if !looksLikeUUID(ident) {
		q = s.DB.WithContext(ctx).Where("username = ?", ident)
	}
	if err := q.Take(&u).Error; err != nil {
		return nil, ErrNotFound
	}
	pu, err := s.PublicUserByID(ctx, u.ID, viewerID)
	if err != nil {
		return nil, err
	}
	var p model.UserProfile
	_ = s.DB.WithContext(ctx).Where("user_id = ?", u.ID).Take(&p).Error
	pv := &ProfileView{PublicUser: *pu}
	pv.BackgroundURL = p.BackgroundURL
	pv.Gender, pv.Region, pv.Birthday = p.Gender, p.Region, p.Birthday
	pv.Theme, pv.VisitCount, pv.LikeCount = p.Theme, p.VisitCount, p.LikeCount
	pv.Private = p.PrivacyPrivate
	_ = json.Unmarshal([]byte(p.Tags), &pv.Tags)
	_ = json.Unmarshal([]byte(p.Links), &pv.Links)
	_ = json.Unmarshal([]byte(p.Modules), &pv.Modules)

	if viewerID != 0 && viewerID != u.ID {
		var n int64
		s.DB.WithContext(ctx).Model(&model.Follow{}).
			Where("follower_id = ? AND followee_id = ?", viewerID, u.ID).Count(&n)
		pv.IsFollowing = n > 0
		s.DB.WithContext(ctx).Model(&model.Follow{}).
			Where("follower_id = ? AND followee_id = ?", u.ID, viewerID).Count(&n)
		pv.IsFollowedBy = n > 0
		s.DB.WithContext(ctx).Model(&model.FollowRequest{}).
			Where("requester_id = ? AND target_id = ? AND status = ?", viewerID, u.ID, "pending").Count(&n)
		pv.FollowPending = n > 0
		pv.Blocked = s.blockedBetween(ctx, viewerID, u.ID)
		s.recordVisit(ctx, viewerID, u.ID)
	}
	pv.IsSelf = viewerID == u.ID
	var badges []model.Badge
	s.DB.WithContext(ctx).Table("badges").
		Select("badges.*").Joins("JOIN user_badges ub ON ub.badge_id = badges.id").
		Where("ub.user_id = ? AND ub.hidden = ?", u.ID, false).Limit(12).Scan(&badges)
	for _, b := range badges {
		pv.Badges = append(pv.Badges, b.Code)
	}
	return pv, nil
}

func looksLikeUUID(s string) bool { return len(s) == 36 && strings.Count(s, "-") == 4 }

func (s *Service) recordVisit(ctx context.Context, visitorID, hostID uint64) {
	day := Now().Format("2006-01-02")
	var visit model.ProfileVisit
	if err := s.DB.WithContext(ctx).Where("host_id = ? AND visitor_id = ? AND day = ?", hostID, visitorID, day).
		Take(&visit).Error; err == nil {
		return
	}
	s.DB.WithContext(ctx).Create(&model.ProfileVisit{HostID: hostID, VisitorID: visitorID, Day: day})
	s.DB.Model(&model.UserProfile{}).Where("user_id = ?", hostID).
		UpdateColumn("visit_count", gorm.Expr("visit_count + 1"))
}

// ProfileInput is the editable profile payload.
type ProfileInput struct {
	Nickname       *string   `json:"nickname"`
	AvatarURL      *string   `json:"avatar_url"`
	BackgroundURL  *string   `json:"background_url"`
	Signature      *string   `json:"signature"`
	Bio            *string   `json:"bio"`
	Gender         *string   `json:"gender"`
	Region         *string   `json:"region"`
	Birthday       *string   `json:"birthday"`
	Tags           *[]string `json:"tags"`
	Links          *[]string `json:"links"`
	Modules        *[]string `json:"modules"`
	Theme          *string   `json:"theme"`
	PrivacyPrivate *bool     `json:"privacy_private"`
}

// UpdateProfile applies an owner's profile edit.
func (s *Service) UpdateProfile(ctx context.Context, userID uint64, in ProfileInput) (*model.UserProfile, error) {
	updates := map[string]interface{}{}
	if in.Nickname != nil {
		n := strings.TrimSpace(*in.Nickname)
		if len([]rune(n)) < 1 || len([]rune(n)) > 32 {
			return nil, Invalid("nickname must be 1-32 characters")
		}
		updates["nickname"] = s.MaskText(ctx, s.San.Text(n))
	}
	if in.AvatarURL != nil {
		updates["avatar_url"] = *in.AvatarURL
	}
	if in.BackgroundURL != nil {
		updates["background_url"] = *in.BackgroundURL
	}
	if in.Signature != nil {
		updates["signature"] = s.MaskText(ctx, truncate(s.San.Text(*in.Signature), 180))
	}
	if in.Bio != nil {
		updates["bio"] = s.MaskText(ctx, truncate(s.San.Text(*in.Bio), 2000))
	}
	if in.Gender != nil {
		if *in.Gender != "male" && *in.Gender != "female" && *in.Gender != "other" && *in.Gender != "" {
			return nil, Invalid("invalid gender")
		}
		updates["gender"] = *in.Gender
	}
	if in.Region != nil {
		updates["region"] = truncate(*in.Region, 60)
	}
	if in.Birthday != nil {
		updates["birthday"] = truncate(*in.Birthday, 10)
	}
	if in.Tags != nil {
		if len(*in.Tags) > 10 {
			return nil, Invalid("at most 10 tags")
		}
		updates["tags"] = mustJSON(*in.Tags)
	}
	if in.Links != nil {
		if len(*in.Links) > 6 {
			return nil, Invalid("at most 6 links")
		}
		for _, l := range *in.Links {
			if l != "" && !strings.HasPrefix(l, "http://") && !strings.HasPrefix(l, "https://") {
				return nil, Invalid("links must be absolute http(s) urls")
			}
		}
		updates["links"] = mustJSON(*in.Links)
	}
	if in.Modules != nil {
		allowed := map[string]bool{"posts": true, "videos": true, "badges": true, "about": true, "channels": true}
		for _, m := range *in.Modules {
			if !allowed[m] {
				return nil, Invalid("unknown profile module %q", m)
			}
		}
		updates["modules"] = mustJSON(*in.Modules)
	}
	if in.Theme != nil {
		updates["theme"] = truncate(*in.Theme, 60)
	}
	if in.PrivacyPrivate != nil {
		updates["privacy_private"] = *in.PrivacyPrivate
	}
	if len(updates) == 0 {
		return nil, Invalid("nothing to update")
	}
	if err := s.DB.WithContext(ctx).Model(&model.UserProfile{}).Where("user_id = ?", userID).
		Updates(updates).Error; err != nil {
		return nil, err
	}
	var p model.UserProfile
	s.DB.WithContext(ctx).Where("user_id = ?", userID).Take(&p)
	return &p, nil
}

// FeedKind enumerates the feed variants.
const (
	FeedFollowing   = "following"
	FeedRecommended = "recommended"
	FeedLatest      = "latest"
	FeedHot         = "hot"
)

// Feed returns a page of posts for the requested stream.
func (s *Service) Feed(ctx context.Context, viewerID uint64, kind string, page, size int) ([]PostView, map[string]interface{}, error) {
	if kind == "" {
		kind = FeedRecommended
	}
	switch kind {
	case FeedFollowing:
		if viewerID == 0 {
			return nil, nil, fmt.Errorf("%w: login required for the following feed", ErrForbidden)
		}
		var ids []uint64
		s.DB.WithContext(ctx).Model(&model.Follow{}).
			Where("followee_id <> ?", viewerID).Where("follower_id = ?", viewerID).
			Limit(2000).Pluck("followee_id", &ids)
		ids = append(ids, viewerID)
		db := s.DB.WithContext(ctx).Model(&model.Post{}).
			Where("author_id IN ? AND status = ?", ids, model.PostPublished).
			Where("visibility IN ?", []string{model.VisPublic, model.VisFollowers})
		for _, tag := range s.MutedTags(ctx, viewerID) {
			db = db.Where("tags NOT LIKE ?", "%"+tag+"%")
		}
		var total int64
		db.Count(&total)
		var posts []model.Post
		if err := db.Order("published_at DESC, id DESC").Scopes(paginate(page, size)).Find(&posts).Error; err != nil {
			return nil, nil, err
		}
		views, err := s.decoratePostList(ctx, viewerID, posts)
		return views, slicePage(page, size, total), err
	case FeedLatest:
		return s.ListPosts(ctx, viewerID, PostQuery{Sort: "new", Page: page, Size: size})
	case FeedHot:
		return s.ListPosts(ctx, viewerID, PostQuery{Sort: "hot", Page: page, Size: size})
	default:
		return s.recommendedFeed(ctx, viewerID, page, size)
	}
}

func (s *Service) recommendedFeed(ctx context.Context, viewerID uint64, page, size int) ([]PostView, map[string]interface{}, error) {
	blocked := map[uint64]bool{}
	if viewerID != 0 {
		var ids []uint64
		s.DB.WithContext(ctx).Model(&model.Block{}).
			Where("user_id = ? AND kind = ?", viewerID, "block").Pluck("target_id", &ids)
		for _, id := range ids {
			blocked[id] = true
		}
	}
	var candidates []model.Post
	err := s.DB.WithContext(ctx).
		Where("status = ? AND visibility = ? AND author_id <> ?", model.PostPublished, model.VisPublic, viewerID).
		Where("published_at IS NOT NULL").
		Order("id DESC").Limit(300).Find(&candidates).Error
	if err != nil {
		return nil, nil, err
	}
	muted := map[string]bool{}
	for _, tag := range s.MutedTags(ctx, viewerID) {
		muted[tag] = true
	}
	filtered := make([]model.Post, 0, len(candidates))
	for _, p := range candidates {
		if blocked[p.AuthorID] {
			continue
		}
		if len(muted) > 0 && postHasMutedTag(p.Tags, muted) {
			continue
		}
		filtered = append(filtered, p)
	}
	sortByScore(filtered)
	start := (page - 1) * size
	if start > len(filtered) {
		start = len(filtered)
	}
	end := start + size
	if end > len(filtered) {
		end = len(filtered)
	}
	views, err := s.decoratePostList(ctx, viewerID, filtered[start:end])
	if err != nil {
		return nil, nil, err
	}
	return views, slicePage(page, size, int64(len(filtered))), nil
}

// SuggestedUsers returns follow recommendations (most followed, not yet followed).
func (s *Service) SuggestedUsers(ctx context.Context, viewerID uint64, limit int) ([]PublicUser, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	q := s.DB.WithContext(ctx).Model(&model.User{}).
		Where("status = ? AND deleted_at IS NULL", model.StatusNormal)
	if viewerID != 0 {
		q = q.Where("id <> ?", viewerID).
			Where("id NOT IN (?)", s.DB.Model(&model.Follow{}).Select("followee_id").Where("follower_id = ?", viewerID))
	}
	var ids []uint64
	if err := q.Order("follower_count DESC, id ASC").Limit(limit).Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	return s.usersByIDs(ctx, ids, viewerID)
}

// postHasMutedTag reports whether a post carries any muted tag. Tags are stored
// as a JSON array in one column, so this is a decoded containment check rather
// than a LIKE that could match a substring of another tag.
func postHasMutedTag(raw string, muted map[string]bool) bool {
	if raw == "" || len(muted) == 0 {
		return false
	}
	var tags []string
	if err := json.Unmarshal([]byte(raw), &tags); err != nil {
		return false
	}
	for _, t := range tags {
		if muted[t] {
			return true
		}
	}
	return false
}
