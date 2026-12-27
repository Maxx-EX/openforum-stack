package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// Dashboard is the admin overview payload.
type Dashboard struct {
	Users         int64 `json:"users"`
	Online        int   `json:"online"`
	NewUsers      int64 `json:"new_users_today"`
	Posts         int64 `json:"posts"`
	PostsToday    int64 `json:"posts_today"`
	Comments      int64 `json:"comments"`
	CommentsToday int64 `json:"comments_today"`
	Videos        int64 `json:"videos"`
	Groups        int64 `json:"groups"`
	Channels      int64 `json:"channels"`
	Reports       int64 `json:"open_reports"`
	Pending       int64 `json:"pending_review"`
	Banned        int64 `json:"banned_users"`
	Orders        int64 `json:"orders"`
	RevenueCents  int64 `json:"revenue_cents"`
}

// AdminDashboard collects the counters shown on /admin.
func (s *Service) AdminDashboard(ctx context.Context) (*Dashboard, error) {
	dayStart := time.Date(Now().Year(), Now().Month(), Now().Day(), 0, 0, 0, 0, time.UTC)
	d := &Dashboard{}
	db := s.DB.WithContext(ctx)
	d.Users = countRows(db, &model.User{}, "deleted_at IS NULL")
	d.NewUsers = countRows(db, &model.User{}, "created_at >= ?", dayStart)
	d.Posts = countRows(db, &model.Post{}, "status = ?", model.PostPublished)
	d.PostsToday = countRows(db, &model.Post{}, "status = ? AND created_at >= ?", model.PostPublished, dayStart)
	d.Comments = countRows(db, &model.Comment{}, "status = ?", model.CommentApproved)
	d.CommentsToday = countRows(db, &model.Comment{}, "status = ? AND created_at >= ?", model.CommentApproved, dayStart)
	d.Videos = countRows(db, &model.Video{}, "status = ?", model.VideoReady)
	d.Groups = countRows(db, &model.Conversation{}, "type = ?", model.ConvGroup)
	d.Channels = countRows(db, &model.Channel{}, "")
	d.Reports = countRows(db, &model.Report{}, "status = ?", model.ReportPending)
	d.Pending = countRows(db, &model.Post{}, "status = ?", model.PostPending) +
		countRows(db, &model.Comment{}, "status = ?", model.CommentPending)
	d.Banned = countRows(db, &model.User{}, "status = ?", model.StatusBanned)
	d.Orders = countRows(db, &model.Order{}, "status = ?", model.OrderPaid)
	db.Model(&model.Order{}).Where("status = ?", model.OrderPaid).Select("COALESCE(SUM(amount_cents),0)").Scan(&d.RevenueCents)
	if s.Hub != nil {
		d.Online = s.Hub.OnlineCount()
	}
	return d, nil
}

// AdminUserRow is a row in the user management table.
type AdminUserRow struct {
	ID        uint64     `json:"id"`
	PublicID  string     `json:"public_id"`
	Username  string     `json:"username"`
	Email     string     `json:"email"`
	Nickname  string     `json:"nickname"`
	Role      string     `json:"role"`
	Status    string     `json:"status"`
	Points    int64      `json:"points"`
	Level     int        `json:"level"`
	CreatedAt time.Time  `json:"created_at"`
	LastLogin *time.Time `json:"last_login_at"`
	PostCount int        `json:"post_count"`
}

// AdminListUsers searches users for the admin table.
func (s *Service) AdminListUsers(ctx context.Context, keyword, status, role string, page, size int, maskEmails bool) ([]AdminUserRow, map[string]interface{}, error) {
	q := s.DB.WithContext(ctx).Table("users").
		Select(`users.id, users.public_id, users.username, COALESCE(users.email,'') AS email,
			COALESCE(user_profiles.nickname, users.username) AS nickname, users.role, users.status,
			users.points, users.level, users.created_at, users.last_login_at, users.post_count`).
		Joins("LEFT JOIN user_profiles ON user_profiles.user_id = users.id").
		Where("users.deleted_at IS NULL")
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		like := likePattern(keyword, 64)
		q = q.Where("LOWER(users.username) LIKE LOWER(?) ESCAPE ? OR LOWER(users.email) LIKE LOWER(?) ESCAPE ? OR LOWER(user_profiles.nickname) LIKE LOWER(?) ESCAPE ?",
			like, likeEscape, like, likeEscape, like, likeEscape)
	}
	if status != "" {
		q = q.Where("users.status = ?", status)
	}
	if role != "" {
		q = q.Where("users.role = ?", role)
	}
	var total int64
	q.Count(&total)
	var rows []AdminUserRow
	if err := q.Order("users.id DESC").Scopes(paginate(page, size)).Scan(&rows).Error; err != nil {
		return nil, nil, err
	}
	if maskEmails {
		// The panel is reachable by moderators too; only a full admin can ask
		// for the plaintext address (and every reveal is audited).
		for i := range rows {
			if rows[i].Email != "" {
				rows[i].Email = MaskEmail(rows[i].Email)
			}
		}
	}
	return rows, slicePage(page, size, total), nil
}

// SetUserStatus applies a moderation state to an account.
func (s *Service) SetUserStatus(ctx context.Context, actorID, userID uint64, status, reason string, until *time.Time) error {
	switch status {
	case model.StatusNormal, model.StatusMuted, model.StatusRestrictedPost, model.StatusRestrictedDM,
		model.StatusBanned, model.StatusLocked:
	default:
		return Invalid("invalid status")
	}
	var u model.User
	if err := s.DB.WithContext(ctx).Take(&u, userID).Error; err != nil {
		return ErrNotFound
	}
	if model.RoleRank[u.Role] >= model.RoleRank[model.RoleAdmin] && status != model.StatusNormal {
		return ErrForbidden
	}
	updates := map[string]interface{}{"status": status, "status_reason": truncate(reason, 240)}
	switch status {
	case model.StatusBanned:
		updates["banned_until"] = until
	case model.StatusMuted:
		updates["muted_until"] = until
	}
	if err := s.DB.WithContext(ctx).Model(&model.User{}).Where("id = ?", userID).Updates(updates).Error; err != nil {
		return err
	}
	if status == model.StatusBanned || status == model.StatusLocked {
		s.DB.Model(&model.UserSession{}).Where("user_id = ? AND revoked_at IS NULL", userID).
			Updates(map[string]interface{}{"revoked_at": Now(), "revoked_reason": "moderation"})
		_ = s.Cache.Del(ctx, "identity:"+itoa(userID))
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "user.status." + status, TargetType: "user",
		TargetID: userID, Detail: reason})
	s.Notify(ctx, NotifyInput{UserID: userID, Type: "moderation", ActorID: actorID,
		TargetType: "user", TargetID: userID, Title: "Your account status changed",
		Body: "New status: " + status + ". " + reason})
	return nil
}

// ListReports returns reports for the moderation console.
func (s *Service) ListReports(ctx context.Context, status string, page, size int) ([]map[string]interface{}, map[string]interface{}, error) {
	q := s.DB.WithContext(ctx).Model(&model.Report{})
	if status != "" && status != "all" {
		q = q.Where("status = ?", status)
	}
	var total int64
	q.Count(&total)
	var rows []model.Report
	if err := q.Order("priority DESC, id ASC").Scopes(paginate(page, size)).Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	out := make([]map[string]interface{}, 0, len(rows))
	for _, r := range rows {
		item := map[string]interface{}{"report": r}
		if u, err := s.PublicUserByID(ctx, r.ReporterID, 0); err == nil {
			item["reporter"] = u
		}
		switch r.TargetType {
		case "post":
			var p model.Post
			if err := s.DB.WithContext(ctx).Select("id, title, author_id, status").Take(&p, r.TargetID).Error; err == nil {
				item["target"] = p
			}
		case "comment":
			var c model.Comment
			if err := s.DB.WithContext(ctx).Select("id, content, author_id, status").Take(&c, r.TargetID).Error; err == nil {
				item["target"] = c
			}
		case "user":
			if u, err := s.PublicUserByID(ctx, r.TargetID, 0); err == nil {
				item["target"] = u
			}
		case "video":
			var v model.Video
			if err := s.DB.WithContext(ctx).Select("id, title, author_id, status").Take(&v, r.TargetID).Error; err == nil {
				item["target"] = v
			}
		}
		out = append(out, item)
	}
	return out, slicePage(page, size, total), nil
}

// CreateReport files a report and notifies moderators.
func (s *Service) CreateReport(ctx context.Context, reporterID uint64, targetType string, targetID uint64, reason, detail string) (*model.Report, error) {
	switch targetType {
	case "post", "comment", "user", "video", "message":
	default:
		return nil, Invalid("invalid target type")
	}
	if reason == "" {
		return nil, Invalid("reason is required")
	}
	var n int64
	s.DB.WithContext(ctx).Model(&model.Report{}).
		Where("reporter_id = ? AND target_type = ? AND target_id = ? AND status = ?",
			reporterID, targetType, targetID, model.ReportPending).Count(&n)
	if n > 0 {
		return nil, fmt.Errorf("%w: you already reported this content", ErrConflict)
	}
	priority := 0
	switch reason {
	case "illegal", "violence", "csam":
		priority = 10
	case "harassment", "hate":
		priority = 5
	}
	r := model.Report{ReporterID: reporterID, TargetType: targetType, TargetID: targetID,
		Reason: reason, Detail: truncate(s.San.Text(detail), 2000), Status: model.ReportPending, Priority: priority}
	if err := s.DB.WithContext(ctx).Create(&r).Error; err != nil {
		return nil, err
	}
	// Fan out to moderators.
	var mods []model.User
	s.DB.WithContext(ctx).Where("role IN ? AND status = ?",
		[]string{model.RoleModerator, model.RoleAdmin}, model.StatusNormal).Limit(20).Find(&mods)
	for _, m := range mods {
		s.Notify(ctx, NotifyInput{UserID: m.ID, Type: "moderation", ActorID: reporterID,
			TargetType: targetType, TargetID: targetID, Title: "New report",
			Body: reason + ": " + truncate(r.Detail, 100)})
	}
	return &r, nil
}

// HandleReport resolves a report and applies the chosen action.
func (s *Service) HandleReport(ctx context.Context, actorID, reportID uint64, accept bool, action, result string) error {
	var r model.Report
	if err := s.DB.WithContext(ctx).Take(&r, reportID).Error; err != nil {
		return ErrNotFound
	}
	if r.Status != model.ReportPending {
		return Invalid("report already handled")
	}
	status := model.ReportRejected
	if accept {
		status = model.ReportAccepted
	}
	if err := s.DB.WithContext(ctx).Model(&model.Report{}).Where("id = ?", reportID).Updates(map[string]interface{}{
		"status": status, "handler_id": actorID, "result": truncate(result, 240),
	}).Error; err != nil {
		return err
	}
	if accept && action != "" {
		switch action {
		case "remove":
			switch r.TargetType {
			case "post":
				_ = s.DeletePost(ctx, actorID, true, r.TargetID, "removed after report: "+result)
			case "comment":
				_ = s.DeleteComment(ctx, actorID, true, r.TargetID, "removed after report")
			case "video":
				_ = s.DeleteVideo(ctx, actorID, true, r.TargetID, "removed after report")
			}
		case "ban":
			_ = s.SetUserStatus(ctx, actorID, r.TargetID, model.StatusBanned, "banned after report", nil)
		case "mute":
			until := Now().AddDate(0, 0, 7)
			_ = s.SetUserStatus(ctx, actorID, r.TargetID, model.StatusMuted, "muted after report", &until)
		}
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "report.handle", TargetType: "report",
		TargetID: reportID, Detail: fmt.Sprintf("accepted=%v action=%s", accept, action)})
	s.Notify(ctx, NotifyInput{UserID: r.ReporterID, Type: "system", ActorID: actorID,
		TargetType: "report", TargetID: reportID, Title: "Your report was reviewed",
		Body: "Thank you for helping keep the community safe."})
	return nil
}

// SettingView is the wire shape of one system setting. Secret values are
// replaced by SecretMask and flagged, so the console can offer "replace" and
// "clear" without ever receiving the credential.
type SettingView struct {
	Key        string `json:"key"`
	Group      string `json:"group"`
	Value      string `json:"value"`
	Public     bool   `json:"public"`
	Secret     bool   `json:"secret"`
	Configured bool   `json:"configured"`
	UpdatedBy  uint64 `json:"updated_by"`
	UpdatedAt  string `json:"updated_at"`
}

// GetSettings returns settings, optionally only public ones.
func (s *Service) GetSettings(ctx context.Context, group string, publicOnly bool) ([]SettingView, error) {
	q := s.DB.WithContext(ctx).Model(&model.SystemSetting{})
	if group != "" {
		q = q.Where("group = ?", group)
	}
	if publicOnly {
		q = q.Where("public = ?", true)
	}
	var rows []model.SystemSetting
	// `group` is a reserved word in SQLite/PostgreSQL, so let the dialect quote it.
	order := clause.OrderBy{
		Columns: []clause.OrderByColumn{
			{Column: clause.Column{Table: "system_settings", Name: "group"}},
			{Column: clause.Column{Table: "system_settings", Name: "key"}},
		},
	}
	if err := q.Order(order).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]SettingView, 0, len(rows))
	for _, r := range rows {
		v := SettingView{Key: r.Key, Group: r.Group, Value: r.Value, Public: r.Public,
			UpdatedBy: r.UpdatedBy, UpdatedAt: r.UpdatedAt.Format(time.RFC3339)}
		if IsSecretKey(r.Key) {
			v.Secret = true
			v.Configured = strings.TrimSpace(r.Value) != ""
			v.Value = ""
			if v.Configured {
				v.Value = SecretMask
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// SetSetting upserts one setting.
func (s *Service) SetSetting(ctx context.Context, actorID uint64, key, value string) error {
	return s.SetSettingOpts(ctx, actorID, key, value, false)
}

// SetSettingOpts upserts one setting and never logs the value when the key
// holds a credential. Passing the mask back is a no-op, and clearing an already
// configured secret requires an explicit clear request, so an untouched form
// can not wipe a working mail password by accident.
func (s *Service) SetSettingOpts(ctx context.Context, actorID uint64, key, value string, clear bool) error {
	key = strings.TrimSpace(key)
	if !validSettingKey(key) || len(key) > 96 {
		return Invalid("invalid setting key: use lower case letters, digits, dot, dash or underscore")
	}
	if !validSettingValue(value) {
		return Invalid("invalid setting value: control characters or oversized input")
	}
	// Email codes are only meaningful when mail can actually deliver. Allowing
	// the switch on a site without an authorisation code silently locks every
	// new member out, so production refuses it with an actionable message.
	if key == "registration.email_code" && strings.EqualFold(strings.TrimSpace(value), "true") &&
		!s.mailConfigured() && !s.Cfg.IsDev() {
		return Invalid("请先在「站点设置 → 邮箱一键配置」填写发信邮箱与授权码并发送测试，再开启注册邮箱验证码")
	}
	secret := IsSecretKey(key)
	if secret && (value == SecretMask || strings.TrimSpace(value) == "") && !clear {
		// The console showed a mask (or an empty box): keep what is stored.
		s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "setting.keep", TargetType: "setting",
			Detail: key + " (secret unchanged)"})
		return nil
	}
	if clear && secret {
		value = ""
	}
	var existing model.SystemSetting
	err := s.DB.WithContext(ctx).Where("key = ?", key).Take(&existing).Error
	if err == nil {
		if err := s.DB.Model(&model.SystemSetting{}).Where("id = ?", existing.ID).
			Updates(map[string]interface{}{"value": value, "updated_by": actorID}).Error; err != nil {
			return err
		}
	} else {
		row := model.SystemSetting{Key: key, Value: value, UpdatedBy: actorID,
			Group: strings.Split(key, ".")[0], Public: settingIsPublic(key) && !secret}
		if err := s.DB.Create(&row).Error; err != nil {
			return err
		}
	}
	detail := key
	switch {
	case secret && clear:
		detail += " (secret cleared)"
	case secret:
		detail += " (secret replaced)"
	default:
		detail += "=" + truncate(value, 100)
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "setting.update", TargetType: "setting", Detail: detail})
	return nil
}

// Analytics returns a 14 day activity series for the admin charts (real data).
func (s *Service) Analytics(ctx context.Context, days int) (map[string]interface{}, error) {
	if days <= 0 || days > 90 {
		days = 14
	}
	type point struct {
		Day      string `json:"day"`
		Users    int64  `json:"users"`
		Posts    int64  `json:"posts"`
		Comments int64  `json:"comments"`
	}
	out := make([]point, 0, days)
	for i := days - 1; i >= 0; i-- {
		start := time.Date(Now().Year(), Now().Month(), Now().Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -i)
		end := start.AddDate(0, 0, 1)
		out = append(out, point{
			Day:      start.Format("2006-01-02"),
			Users:    countRows(s.DB, &model.User{}, "created_at >= ? AND created_at < ?", start, end),
			Posts:    countRows(s.DB, &model.Post{}, "created_at >= ? AND created_at < ?", start, end),
			Comments: countRows(s.DB, &model.Comment{}, "created_at >= ? AND created_at < ?", start, end),
		})
	}
	return map[string]interface{}{"series": out}, nil
}

// AuditLogs lists the tamper-evident log.
func (s *Service) AuditLogs(ctx context.Context, action string, actorID uint64, page, size int) ([]model.AuditLog, map[string]interface{}, error) {
	q := s.DB.WithContext(ctx).Model(&model.AuditLog{})
	if action = strings.TrimSpace(action); action != "" {
		q = q.Where("action LIKE ? ESCAPE ?", escapeLike(truncate(action, 64))+"%", likeEscape)
	}
	if actorID != 0 {
		q = q.Where("actor_id = ?", actorID)
	}
	var total int64
	q.Count(&total)
	var rows []model.AuditLog
	if err := q.Order("id DESC").Scopes(paginate(page, size)).Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	return rows, slicePage(page, size, total), nil
}

// GrantsFor returns the resolved benefits of a member (used by handlers).
func (s *Service) ActiveSubscription(ctx context.Context, userID uint64) (*model.Subscription, *model.MembershipPlan, error) {
	var sub model.Subscription
	if err := s.DB.WithContext(ctx).Where("user_id = ? AND status = ? AND expires_at > ?", userID, "active", Now()).
		Order("id DESC").Take(&sub).Error; err != nil {
		return nil, nil, ErrNotFound
	}
	var plan model.MembershipPlan
	_ = s.DB.WithContext(ctx).Take(&plan, sub.PlanID).Error
	return &sub, &plan, nil
}

var _ = json.Marshal
var _ = gorm.ErrRecordNotFound

// SettingPublic reads a public setting with a fallback.
func (s *Service) SettingPublic(ctx context.Context, key, def string) string {
	return s.settingString(ctx, key, def)
}
