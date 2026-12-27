package service

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// Official users are the accounts the operators run themselves (announcements,
// support, the site's own brand). Two things follow from that:
//
//  1. every newly registered member follows them automatically, so a fresh
//     account's home feed is not empty and announcements actually arrive;
//  2. the accounts carry the `verified.official_account` mark so the UI can show
//     the label everywhere.
//
// Membership is derived from three sources, in priority order: the explicit
// `social.official_user_ids` setting, the profile's verified type, and the
// official badge. That keeps a hand-picked list working even before any
// certification is approved.
func (s *Service) OfficialUserIDs(ctx context.Context) []uint64 {
	seen := map[uint64]bool{}
	out := make([]uint64, 0, 4)

	raw := s.settingString(ctx, "social.official_user_ids", "")
	for _, part := range strings.Split(raw, ",") {
		id := parseUint(part)
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}

	var byProfile []uint64
	s.DB.WithContext(ctx).Model(&model.UserProfile{}).
		Where("verified_type = ?", "official_account").Pluck("user_id", &byProfile)
	for _, id := range byProfile {
		if id != 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}

	var byBadge []uint64
	s.DB.WithContext(ctx).Model(&model.UserBadge{}).
		Joins("JOIN badges ON badges.id = user_badges.badge_id").
		Where("badges.code = ?", "verified.official_account").
		Pluck("user_badges.user_id", &byBadge)
	for _, id := range byBadge {
		if id != 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}

	// Drop accounts that no longer exist or are disabled.
	if len(out) > 0 {
		var alive []uint64
		s.DB.WithContext(ctx).Model(&model.User{}).
			Where("id IN ? AND status = ?", out, model.StatusNormal).Pluck("id", &alive)
		keep := map[uint64]bool{}
		for _, id := range alive {
			keep[id] = true
		}
		filtered := out[:0]
		for _, id := range out {
			if keep[id] {
				filtered = append(filtered, id)
			}
		}
		out = filtered
	}
	return out
}

// AutoFollowOfficials subscribes one user to every official account. It is
// idempotent and best-effort: a failure here must never block a registration.
func (s *Service) AutoFollowOfficials(ctx context.Context, userID uint64) int {
	if userID == 0 || !s.settingBool(ctx, "social.auto_follow_official", true) {
		return 0
	}
	officials := s.OfficialUserIDs(ctx)
	if len(officials) == 0 {
		return 0
	}
	added := 0
	for _, target := range officials {
		if target == userID {
			continue
		}
		err := s.tx(ctx, func(tx *gorm.DB) error {
			var n int64
			tx.Model(&model.Follow{}).Where("follower_id = ? AND followee_id = ?", userID, target).Count(&n)
			if n > 0 {
				return nil
			}
			// Follow counts are derived by count(*) in the social service, so
			// only the edge row itself has to be written here.
			return tx.Create(&model.Follow{FollowerID: userID, FolloweeID: target}).Error
		})
		if err == nil {
			added++
		}
	}
	if added > 0 {
		s.Notify(ctx, NotifyInput{UserID: userID, Type: "system",
			Title: "已自动关注本站官方账号", Body: "官方公告会直接出现在你的首页。",
			URL: "/"})
	}
	return added
}

// BackfillOfficialFollows makes every existing member follow the official
// accounts. Used when an operator marks an account official after launch.
func (s *Service) BackfillOfficialFollows(ctx context.Context) (int, int) {
	var ids []uint64
	s.DB.WithContext(ctx).Model(&model.User{}).
		Where("status = ?", model.StatusNormal).Pluck("id", &ids)
	users, links := 0, 0
	for _, id := range ids {
		if n := s.AutoFollowOfficials(ctx, id); n > 0 {
			users++
			links += n
		}
	}
	return users, links
}

// MarkOfficial flips an account into the official set. Marking also backfills
// follows so the new official account immediately has the whole community.
func (s *Service) MarkOfficial(ctx context.Context, actorID, userID uint64, official bool) (int, error) {
	var u model.User
	if err := s.DB.WithContext(ctx).Take(&u, userID).Error; err != nil {
		return 0, ErrNotFound
	}
	if official {
		if err := s.DB.WithContext(ctx).Model(&model.UserProfile{}).Where("user_id = ?", userID).
			Update("verified_type", "official_account").Error; err != nil {
			return 0, err
		}
		s.GrantBadge(ctx, userID, "verified.official_account")
	} else {
		if err := s.DB.WithContext(ctx).Model(&model.UserProfile{}).Where("user_id = ?", userID).
			Update("verified_type", "").Error; err != nil {
			return 0, err
		}
		s.DB.WithContext(ctx).Model(&model.UserBadge{}).
			Where("user_id = ? AND badge_id IN (SELECT id FROM badges WHERE code = ?)", userID, "verified.official_account").
			Delete(&model.UserBadge{})
	}
	// Keep the explicit list in sync so the behaviour survives a settings reset.
	raw := s.settingString(ctx, "social.official_user_ids", "")
	ids := []string{}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" || parseUint(part) == userID {
			continue
		}
		ids = append(ids, part)
	}
	if official {
		ids = append(ids, itoa64(userID))
	}
	s.SetSetting(ctx, actorID, "social.official_user_ids", strings.Join(ids, ","))

	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "official.mark." + officialWord(official),
		TargetType: "user", TargetID: userID})
	if !official {
		return 0, nil
	}
	var all []uint64
	s.DB.WithContext(ctx).Model(&model.User{}).Where("status = ?", model.StatusNormal).Pluck("id", &all)
	links := 0
	for _, id := range all {
		links += s.AutoFollowOfficials(ctx, id)
	}
	return links, nil
}

func parseUint(s string) uint64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	var n uint64
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + uint64(r-'0')
	}
	return n
}

func itoa64(n uint64) string {
	if n == 0 {
		return "0"
	}
	buf := make([]byte, 0, 20)
	for n > 0 {
		buf = append([]byte{byte('0' + n%10)}, buf...)
		n /= 10
	}
	return string(buf)
}

// userRole returns the stored role of a user, empty when unknown. Used by the
// moderation policy so staff posts are not held for review in "review all" mode.
func (s *Service) userRole(ctx context.Context, userID uint64) string {
	if userID == 0 {
		return ""
	}
	var role string
	s.DB.WithContext(ctx).Model(&model.User{}).Where("id = ?", userID).Pluck("role", &role)
	return role
}

// OfficialUserBrief is the small admin view of a user used by the official list.
type OfficialUserBrief struct {
	Username      string `json:"username"`
	Nickname      string `json:"nickname"`
	Role          string `json:"role"`
	VerifiedType  string `json:"verified_type"`
	FollowerCount int64  `json:"followers"`
}

// AdminUserBrief loads the fields the official-account panel needs.
func (s *Service) AdminUserBrief(ctx context.Context, userID uint64) (*OfficialUserBrief, error) {
	var u model.User
	if err := s.DB.WithContext(ctx).Take(&u, userID).Error; err != nil {
		return nil, ErrNotFound
	}
	var p model.UserProfile
	_ = s.DB.WithContext(ctx).Where("user_id = ?", userID).Take(&p).Error
	var followers int64
	s.DB.WithContext(ctx).Model(&model.Follow{}).Where("followee_id = ?", userID).Count(&followers)
	return &OfficialUserBrief{Username: u.Username, Nickname: p.Nickname, Role: u.Role,
		VerifiedType: p.VerifiedType, FollowerCount: followers}, nil
}

// SettingBool exposes the boolean setting reader to handlers.
func (s *Service) SettingBool(ctx context.Context, key string, def bool) bool {
	return s.settingBool(ctx, key, def)
}

func officialWord(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

// BroadcastOfficial sends one message from an official account to every member
// via direct message. Official announcements are supposed to live in the inbox
// (not only on a bulletin page), so a member who never visits the site still
// gets a badge on 「私信」.
//
// It is deliberately simple and bounded: the message is written to each
// member's direct conversation with the official account, so it shows up in the
// normal IM list with unread counts, and each write is independent — one
// failure does not abort the whole broadcast.
func (s *Service) BroadcastOfficial(ctx context.Context, actorID uint64, title, body string, limit int) (sent int, failed int, err error) {
	title = strings.TrimSpace(title)
	body = strings.TrimSpace(body)
	if body == "" {
		return 0, 0, Invalid("消息内容不能为空")
	}
	officials := s.OfficialUserIDs(ctx)
	var sender uint64
	if len(officials) == 0 {
		// No account is marked official yet: the operator's own account still
		// works as the sender, otherwise the feature is dead on a fresh install.
		sender = actorID
		if sender == 0 {
			return 0, 0, Invalid("还没有官方账号，请先在认证或后台把某个账号标为官方")
		}
	} else {
		sender = officials[0]
	}
	if actorID != 0 && actorID != sender {
		// Prefer the operator's own account when it is official, so replies land
		// with the person who actually sent the broadcast.
		for _, id := range officials {
			if id == actorID {
				sender = actorID
				break
			}
		}
	}
	if limit <= 0 || limit > 20000 {
		limit = 20000
	}
	var users []uint64
	if err := s.DB.WithContext(ctx).Model(&model.User{}).
		Where("status = ? AND id <> ?", model.StatusNormal, sender).
		Order("id ASC").Limit(limit).Pluck("id", &users).Error; err != nil {
		return 0, 0, err
	}
	text := body
	if title != "" {
		text = title + "\n" + body
	}
	for _, uid := range users {
		conv, e := s.OpenDirect(ctx, sender, uid)
		if e != nil {
			failed++
			continue
		}
		if _, e = s.SendMessage(ctx, sender, conv.ID, "text", text, "", nil, 0, ""); e != nil {
			failed++
			continue
		}
		sent++
	}
	return sent, failed, nil
}
