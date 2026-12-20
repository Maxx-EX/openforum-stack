package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// Daily point caps per reason prevent farming.
var dailyCaps = map[string]int64{
	"post.publish":   100,
	"comment.create": 50,
	"post.liked":     30,
	"like.give":      20,
	"checkin":        20,
	"register":       20,
}

// AwardPoints credits points with a daily cap and an idempotency key derived
// from reason+ref so retries cannot double-credit.
func (s *Service) AwardPoints(ctx context.Context, userID uint64, amount int64, reason, refType string, refID uint64, note string) {
	if userID == 0 || amount == 0 {
		return
	}
	if cap, ok := dailyCaps[reason]; ok && cap > 0 {
		day := Now().Format("2006-01-02")
		var limit model.DailyRewardLimit
		err := s.DB.WithContext(ctx).Where("user_id = ? AND day = ? AND reason = ?", userID, day, reason).
			Take(&limit).Error
		if err == nil && limit.Total+amount > cap {
			amount = cap - limit.Total
		}
		if amount <= 0 {
			return
		}
	}

	idem := fmt.Sprintf("%d:%s:%s:%d:%s", userID, reason, refType, refID, Now().Format("2006-01-02"))
	err := s.tx(ctx, func(tx *gorm.DB) error {
		var existing model.PointsTransaction
		if err := tx.Where("idempotency_key = ?", idem).Take(&existing).Error; err == nil {
			return nil // already credited
		}
		var acct model.PointsAccount
		if err := tx.Where("user_id = ?", userID).Take(&acct).Error; err != nil {
			acct = model.PointsAccount{UserID: userID}
			if err := tx.Create(&acct).Error; err != nil {
				return err
			}
		}
		newBalance := acct.Balance + amount
		if amount > 0 {
			if err := tx.Model(&model.PointsAccount{}).Where("user_id = ?", userID).
				Updates(map[string]interface{}{
					"balance": newBalance,
					"earned":  gorm.Expr("earned + ?", amount),
				}).Error; err != nil {
				return err
			}
		} else {
			if err := tx.Model(&model.PointsAccount{}).Where("user_id = ?", userID).
				Updates(map[string]interface{}{
					"balance": newBalance,
					"spent":   gorm.Expr("spent + ?", -amount),
				}).Error; err != nil {
				return err
			}
		}
		if err := tx.Create(&model.PointsTransaction{
			UserID: userID, Amount: amount, Balance: newBalance, Reason: reason,
			RefType: refType, RefID: refID, IdempotencyKey: idem, Note: note,
		}).Error; err != nil {
			return err
		}
		level := levelFor(newBalance)
		return tx.Model(&model.User{}).Where("id = ?", userID).
			Updates(map[string]interface{}{"points": newBalance, "level": level}).Error
	})
	if err != nil {
		return
	}
	// Track the daily cap counter.
	if _, ok := dailyCaps[reason]; ok {
		day := Now().Format("2006-01-02")
		var limit model.DailyRewardLimit
		if err := s.DB.WithContext(ctx).Where("user_id = ? AND day = ? AND reason = ?", userID, day, reason).
			Take(&limit).Error; err == nil {
			s.DB.Model(&model.DailyRewardLimit{}).Where("id = ?", limit.ID).
				Updates(map[string]interface{}{"total": gorm.Expr("total + ?", amount), "count": gorm.Expr("count + 1")})
		} else {
			s.DB.Create(&model.DailyRewardLimit{UserID: userID, Day: day, Reason: reason, Total: amount, Count: 1})
		}
	}
	if s.Hub != nil {
		s.Hub.SendToUser(userID, "points", map[string]interface{}{"amount": amount, "reason": reason})
	}
}

// levelFor maps points to a level using a square-root curve capped at 100.
func levelFor(points int64) int {
	if points <= 0 {
		return 1
	}
	lvl := int(math.Floor(math.Sqrt(float64(points)/50))) + 1
	if lvl > 100 {
		return 100
	}
	return lvl
}

// PointsOverview returns balance, level progress and recent transactions.
func (s *Service) PointsOverview(ctx context.Context, userID uint64) (map[string]interface{}, error) {
	var acct model.PointsAccount
	if err := s.DB.WithContext(ctx).Where("user_id = ?", userID).Take(&acct).Error; err != nil {
		acct = model.PointsAccount{UserID: userID}
	}
	var tx []model.PointsTransaction
	s.DB.WithContext(ctx).Where("user_id = ?", userID).Order("id DESC").Limit(30).Find(&tx)
	level := levelFor(acct.Balance)
	currentFloor := int64(math.Pow(float64(level-1), 2) * 50)
	nextAt := int64(math.Pow(float64(level), 2) * 50)
	progress := 0
	if nextAt > currentFloor {
		progress = int(float64(acct.Balance-currentFloor) / float64(nextAt-currentFloor) * 100)
	}
	return map[string]interface{}{
		"balance": acct.Balance, "earned": acct.Earned, "spent": acct.Spent,
		"level": level, "level_floor": currentFloor, "next_level_at": nextAt,
		"progress": progress, "transactions": tx,
		"checked_in_today": s.checkedInToday(ctx, userID),
	}, nil
}

// CheckIn performs a daily check-in and returns the reward.
func (s *Service) CheckIn(ctx context.Context, userID uint64) (map[string]interface{}, error) {
	day := Now().Format("2006-01-02")
	var existing model.PointsTransaction
	err := s.DB.WithContext(ctx).Where("user_id = ? AND reason = ? AND note = ?", userID, "checkin", day).
		Take(&existing).Error
	if err == nil {
		return nil, fmt.Errorf("%w: already checked in today", ErrConflict)
	}
	streak := s.checkinStreak(ctx, userID)
	reward := int64(5)
	if streak >= 7 {
		reward = 15
	} else if streak >= 3 {
		reward = 10
	}
	s.AwardPoints(ctx, userID, reward, "checkin", "checkin", 0, day)
	s.bumpTask(ctx, userID, "checkin")
	return map[string]interface{}{"reward": reward, "streak": streak + 1, "day": day}, nil
}

func (s *Service) checkedInToday(ctx context.Context, userID uint64) bool {
	day := Now().Format("2006-01-02")
	var n int64
	s.DB.WithContext(ctx).Model(&model.PointsTransaction{}).
		Where("user_id = ? AND reason = ? AND note = ?", userID, "checkin", day).Count(&n)
	return n > 0
}

func (s *Service) checkinStreak(ctx context.Context, userID uint64) int {
	streak := 0
	for i := 0; i < 60; i++ {
		day := Now().AddDate(0, 0, -i).Format("2006-01-02")
		var n int64
		s.DB.WithContext(ctx).Model(&model.PointsTransaction{}).
			Where("user_id = ? AND reason = ? AND note = ?", userID, "checkin", day).Count(&n)
		if n == 0 {
			break
		}
		streak++
	}
	return streak
}

// CheckInLeaderboard lists the streak leaders for today.
func (s *Service) CheckInLeaderboard(ctx context.Context, limit int) ([]map[string]interface{}, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	day := Now().Format("2006-01-02")
	var rows []struct {
		UserID uint64
		TxnID  uint64
	}
	s.DB.WithContext(ctx).Table("points_transactions").
		Select("user_id, MAX(id) as txn_id").
		Where("reason = ? AND note = ?", "checkin", day).
		Group("user_id").Order("txn_id DESC").Limit(limit).Scan(&rows)
	out := make([]map[string]interface{}, 0, len(rows))
	for _, r := range rows {
		u, err := s.PublicUserByID(ctx, r.UserID, 0)
		if err != nil {
			continue
		}
		out = append(out, map[string]interface{}{"user": u, "checked_in_at": day})
	}
	return out, nil
}

// TaskView is a task with the caller's progress.
type TaskView struct {
	model.Task
	Progress int  `json:"progress"`
	Claimed  bool `json:"claimed"`
	Done     bool `json:"done"`
}

func taskPeriod(kind string) string {
	switch kind {
	case "daily":
		return Now().Format("2006-01-02")
	case "weekly":
		y, w := Now().ISOWeek()
		return fmt.Sprintf("%d-W%02d", y, w)
	default:
		return "all"
	}
}

// Tasks lists the task board for a user.
func (s *Service) Tasks(ctx context.Context, userID uint64) ([]TaskView, error) {
	var tasks []model.Task
	if err := s.DB.WithContext(ctx).Where("active = ?", true).
		Order("kind ASC, sort_order ASC, id ASC").Find(&tasks).Error; err != nil {
		return nil, err
	}
	out := make([]TaskView, 0, len(tasks))
	for _, t := range tasks {
		var p model.TaskProgress
		period := taskPeriod(t.Kind)
		_ = s.DB.WithContext(ctx).Where("user_id = ? AND task_code = ? AND period = ?", userID, t.Code, period).
			Take(&p).Error
		out = append(out, TaskView{Task: t, Progress: p.Progress, Claimed: p.Claimed,
			Done: p.Progress >= t.Target})
	}
	return out, nil
}

// bumpTask advances progress for tasks bound to an action.
func (s *Service) bumpTask(ctx context.Context, userID uint64, action string) {
	var tasks []model.Task
	if err := s.DB.WithContext(ctx).Where("action = ? AND active = ?", action, true).Find(&tasks).Error; err != nil {
		return
	}
	for _, t := range tasks {
		period := taskPeriod(t.Kind)
		var p model.TaskProgress
		if err := s.DB.WithContext(ctx).Where("user_id = ? AND task_code = ? AND period = ?", userID, t.Code, period).
			Take(&p).Error; err != nil {
			s.DB.Create(&model.TaskProgress{UserID: userID, TaskCode: t.Code, Period: period, Progress: 1})
			continue
		}
		if p.Progress >= t.Target {
			continue
		}
		s.DB.Model(&model.TaskProgress{}).Where("id = ?", p.ID).
			UpdateColumn("progress", gorm.Expr("progress + 1"))
	}
}

// ClaimTask credits a completed task exactly once per period.
func (s *Service) ClaimTask(ctx context.Context, userID uint64, code string) (int64, error) {
	var t model.Task
	if err := s.DB.WithContext(ctx).Where("code = ? AND active = ?", code, true).Take(&t).Error; err != nil {
		return 0, ErrNotFound
	}
	period := taskPeriod(t.Kind)
	var p model.TaskProgress
	if err := s.DB.WithContext(ctx).Where("user_id = ? AND task_code = ? AND period = ?", userID, code, period).
		Take(&p).Error; err != nil {
		return 0, Invalid("task progress not found")
	}
	if p.Progress < t.Target {
		return 0, Invalid("task is not complete yet")
	}
	if p.Claimed {
		return 0, fmt.Errorf("%w: reward already claimed", ErrConflict)
	}
	if err := s.DB.WithContext(ctx).Model(&model.TaskProgress{}).Where("id = ?", p.ID).
		Update("claimed", true).Error; err != nil {
		return 0, err
	}
	s.AwardPoints(ctx, userID, t.Points, "task.claim", "task", t.ID, code+":"+period)
	s.checkBadges(ctx, userID)
	return t.Points, nil
}

// checkBadges awards badges whose rules the user now satisfies.
func (s *Service) checkBadges(ctx context.Context, userID uint64) {
	var u model.User
	if err := s.DB.WithContext(ctx).Take(&u, userID).Error; err != nil {
		return
	}
	rules := map[string]bool{
		"newcomer":    u.CreatedAt.Add(7*24*time.Hour).After(Now()) || countRows(s.DB, &model.User{}, "") < 100,
		"active":      u.Level >= 5,
		"creator":     u.PostCount >= 10,
		"contributor": u.FollowerCount >= 100,
	}
	for code, ok := range rules {
		if !ok {
			continue
		}
		var b model.Badge
		if err := s.DB.WithContext(ctx).Where("code = ?", code).Take(&b).Error; err != nil {
			continue
		}
		var n int64
		s.DB.WithContext(ctx).Model(&model.UserBadge{}).
			Where("user_id = ? AND badge_id = ?", userID, b.ID).Count(&n)
		if n == 0 {
			s.DB.WithContext(ctx).Create(&model.UserBadge{UserID: userID, BadgeID: b.ID, AwardedAt: Now()})
			s.Notify(ctx, NotifyInput{UserID: userID, Type: "system", Title: "New badge unlocked",
				Body: b.Name})
		}
	}
}

// UserBadges lists the badges of a user.
func (s *Service) UserBadges(ctx context.Context, userID uint64) ([]map[string]interface{}, error) {
	var badges []model.Badge
	s.DB.WithContext(ctx).Table("badges").
		Select("badges.*").Joins("JOIN user_badges ub ON ub.badge_id = badges.id").
		Where("ub.user_id = ?", userID).Order("ub.awarded_at DESC").Scan(&badges)
	out := make([]map[string]interface{}, 0, len(badges))
	for _, b := range badges {
		out = append(out, map[string]interface{}{"code": b.Code, "name": b.Name,
			"description": b.Description, "icon_url": b.IconURL, "category": b.Category})
	}
	return out, nil
}

// BadgeCatalogue returns all badge definitions.
func (s *Service) BadgeCatalogue(ctx context.Context) ([]model.Badge, error) {
	var out []model.Badge
	err := s.DB.WithContext(ctx).Order("category ASC, id ASC").Find(&out).Error
	return out, err
}

// ToggleBadgeVisibility hides or shows a badge on the profile.
func (s *Service) ToggleBadgeVisibility(ctx context.Context, userID uint64, code string, hidden bool) error {
	var b model.Badge
	if err := s.DB.WithContext(ctx).Where("code = ?", code).Take(&b).Error; err != nil {
		return ErrNotFound
	}
	res := s.DB.WithContext(ctx).Model(&model.UserBadge{}).
		Where("user_id = ? AND badge_id = ?", userID, b.ID).Update("hidden", hidden)
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// SeedGamification inserts task and badge definitions.
func (s *Service) SeedGamification(ctx context.Context) error {
	tasks := []model.Task{
		{Code: "daily.checkin", Name: "Daily check-in", Kind: "daily", Action: "checkin", Target: 1, Points: 5, Active: true},
		{Code: "daily.post", Name: "Publish a post", Kind: "daily", Action: "post.create", Target: 1, Points: 10, Active: true},
		{Code: "daily.comment", Name: "Write 3 comments", Kind: "daily", Action: "comment.create", Target: 3, Points: 8, Active: true},
		{Code: "weekly.posts", Name: "Publish 5 posts this week", Kind: "weekly", Action: "post.create", Target: 5, Points: 50, Active: true},
		{Code: "newcomer.profile", Name: "Complete your profile", Kind: "newcomer", Action: "profile.update", Target: 1, Points: 20, Active: true},
	}
	for _, t := range tasks {
		var existing model.Task
		if err := s.DB.WithContext(ctx).Where("code = ?", t.Code).Take(&existing).Error; err != nil {
			if err := s.DB.WithContext(ctx).Create(&t).Error; err != nil {
				return err
			}
		}
	}
	badges := []model.Badge{
		{Code: "newcomer", Name: "Newcomer", Category: "newcomer", Description: "Joined the community"},
		{Code: "active", Name: "Active member", Category: "active", Description: "Reached level 5"},
		{Code: "creator", Name: "Creator", Category: "creator", Description: "Published 10 posts"},
		{Code: "contributor", Name: "Community pillar", Category: "contribution", Description: "Reached 100 followers"},
		{Code: "verified", Name: "Verified", Category: "official", Description: "Passed identity verification"},
	}
	for _, b := range badges {
		var existing model.Badge
		if err := s.DB.WithContext(ctx).Where("code = ?", b.Code).Take(&existing).Error; err != nil {
			if err := s.DB.WithContext(ctx).Create(&b).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// InternalLeaderboard returns the global points leaderboard.
func (s *Service) PointsLeaderboard(ctx context.Context, limit int) ([]PublicUser, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var ids []uint64
	if err := s.DB.WithContext(ctx).Model(&model.PointsAccount{}).
		Order("balance DESC").Limit(limit).Pluck("user_id", &ids).Error; err != nil {
		return nil, err
	}
	return s.usersByIDs(ctx, ids, 0)
}

var _ = json.Marshal
var _ = strings.TrimSpace

// GrantBadge awards a badge by code, creating the badge definition on first use.
func (s *Service) GrantBadge(ctx context.Context, userID uint64, code string) {
	var b model.Badge
	err := s.DB.WithContext(ctx).Where("code = ?", code).Take(&b).Error
	if err != nil {
		b = model.Badge{Code: code, Name: code, Category: "honor", Description: "Automatic badge"}
		if err := s.DB.WithContext(ctx).Create(&b).Error; err != nil {
			return
		}
	}
	var n int64
	s.DB.WithContext(ctx).Model(&model.UserBadge{}).Where("user_id = ? AND badge_id = ?", userID, b.ID).Count(&n)
	if n > 0 {
		return
	}
	s.DB.WithContext(ctx).Create(&model.UserBadge{UserID: userID, BadgeID: b.ID, AwardedAt: Now()})
	if s.Hub != nil {
		s.Hub.SendToUser(userID, "badge_granted", map[string]interface{}{"badge": b.Code, "name": b.Name})
	}
}
