package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/auth"
	"github.com/openforum/openforum/backend-go/internal/model"
)

// InstallStep is one step in the wizard.
type InstallStep struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Status      string `json:"status"`
	Detail      string `json:"detail,omitempty"`
	Optional    bool   `json:"optional"`
}

// installSteps is the canonical ordered wizard.
var installSteps = []InstallStep{
	{Key: "requirements", Title: "Environment check", Description: "Verify version, directories and free space"},
	{Key: "database", Title: "Database", Description: "Connect and migrate the schema"},
	{Key: "admin", Title: "Administrator", Description: "Create the first administrator account"},
	{Key: "site", Title: "Site settings", Description: "Name, URL and language of the site"},
	{Key: "mail", Title: "Email delivery", Description: "SMTP or API provider for verification mail", Optional: true},
	{Key: "modules", Title: "Modules", Description: "Pick the edition and enabled modules"},
	{Key: "finish", Title: "Finish", Description: "Lock the installer and write the install state"},
}

// lockFilePath marks a completed installation.
func (s *Service) lockFilePath() string {
	return filepath.Join(s.Cfg.App.DataDir, ".installed")
}

// InstallStatus reports wizard progress. Once locked, only status is served.
func (s *Service) InstallStatus(ctx context.Context) (map[string]interface{}, error) {
	locked := s.IsInstalled()
	states := map[string]model.InstallState{}
	var rows []model.InstallState
	if err := s.DB.WithContext(ctx).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		states[r.Step] = r
	}
	steps := make([]InstallStep, 0, len(installSteps))
	for _, st := range installSteps {
		if r, ok := states[st.Key]; ok {
			st.Status = r.Status
			st.Detail = r.Detail
		} else {
			st.Status = "pending"
		}
		if locked {
			st.Status = "done"
		}
		steps = append(steps, st)
	}
	return map[string]interface{}{
		"installed": locked,
		"steps":     steps,
		"version":   s.Cfg.App.Version,
		"edition":   s.Cfg.App.Edition,
		"checks":    s.requirementChecks(),
	}, nil
}

func (s *Service) requirementChecks() map[string]interface{} {
	dir := s.Cfg.App.DataDir
	writable := true
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writable = false
	}
	if writable {
		probe := filepath.Join(dir, ".write-probe")
		if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
			writable = false
		} else {
			os.Remove(probe)
		}
	}
	total, free := readDisk(dir)
	return map[string]interface{}{
		"data_dir":       dir,
		"dir_writable":   writable,
		"disk_total_gb":  float64(total) / (1 << 30),
		"disk_free_gb":   float64(free) / (1 << 30),
		"db_driver":      s.Cfg.DB.Driver,
		"cache_driver":   cacheDriver(s.Cfg.Redis.Addr),
		"storage_driver": s.Cfg.Storage.Driver,
		"modules":        len(s.Cfg.Modules.Enabled),
	}
}

// IsInstalled reports whether the wizard has been completed.
func (s *Service) IsInstalled() bool {
	if _, err := os.Stat(s.lockFilePath()); err == nil {
		return true
	}
	return s.Cfg.App.Installed
}

func (s *Service) markStep(ctx context.Context, key, status, detail string) {
	now := Now()
	var row model.InstallState
	err := s.DB.WithContext(ctx).Where("step = ?", key).Take(&row).Error
	if err == gorm.ErrRecordNotFound {
		r := model.InstallState{Step: key, Status: status, Detail: detail, StartedAt: &now}
		if status == "done" {
			r.DoneAt = &now
		}
		s.DB.WithContext(ctx).Create(&r)
		return
	}
	updates := map[string]interface{}{"status": status, "detail": truncate(detail, 2000)}
	if status == "done" {
		updates["done_at"] = now
	}
	if status == "running" {
		updates["started_at"] = now
	}
	s.DB.WithContext(ctx).Model(&model.InstallState{}).Where("step = ?", key).Updates(updates)
}

// InstallInput is the wizard submission.
type InstallInput struct {
	SiteName  string   `json:"site_name"`
	SiteURL   string   `json:"site_url"`
	Locale    string   `json:"locale"`
	Edition   string   `json:"edition"`
	Modules   []string `json:"modules"`
	AdminUser string   `json:"admin_username"`
	AdminMail string   `json:"admin_email"`
	AdminPass string   `json:"admin_password"`
	MailHost  string   `json:"mail_host"`
	MailPort  int      `json:"mail_port"`
	MailUser  string   `json:"mail_user"`
	MailPass  string   `json:"mail_password"`
	MailFrom  string   `json:"mail_from"`
	DemoData  bool     `json:"demo_data"`
}

// RunInstall executes the wizard. It is idempotent per step and refuses to run
// twice.
func (s *Service) RunInstall(ctx context.Context, in InstallInput) (map[string]interface{}, error) {
	select {
	case s.installMu <- struct{}{}:
		defer func() { <-s.installMu }()
	default:
		return nil, fmt.Errorf("%w: another installation is in progress", ErrConflict)
	}
	if s.IsInstalled() {
		return nil, fmt.Errorf("%w: already installed", ErrConflict)
	}
	if err := s.installValidate(in); err != nil {
		return nil, err
	}

	s.markStep(ctx, "requirements", "running", "")
	checks := s.requirementChecks()
	if checks["dir_writable"] != true {
		s.markStep(ctx, "requirements", "failed", "data directory is not writable")
		return nil, Invalid("data directory %s is not writable", s.Cfg.App.DataDir)
	}
	s.markStep(ctx, "requirements", "done", fmt.Sprintf("%v", checks))

	s.markStep(ctx, "database", "running", "")
	if err := s.Migrate(ctx); err != nil {
		s.markStep(ctx, "database", "failed", err.Error())
		return nil, fmt.Errorf("migration failed: %w", err)
	}
	s.markStep(ctx, "database", "done", s.Cfg.DB.Driver)

	s.markStep(ctx, "admin", "running", "")
	admin, err := s.createInstallAdmin(ctx, in)
	if err != nil {
		s.markStep(ctx, "admin", "failed", err.Error())
		return nil, err
	}
	s.markStep(ctx, "admin", "done", admin.Username)

	s.markStep(ctx, "site", "running", "")
	siteSettings := map[string]string{
		"site.name":            in.SiteName,
		"site.url":             strings.TrimRight(in.SiteURL, "/"),
		"site.locale":          orDefault(in.Locale, "zh-CN"),
		"site.edition":         orDefault(in.Edition, s.Cfg.App.Edition),
		"registration.enabled": "true",
		// Human verification is on by default for anonymous registrations.
		"captcha.required": "true",
		// Medium: readable at a glance, still useless to a naive bot.
		"captcha.difficulty": "medium",
		// Demand an email code only when mail actually works.
		"registration.email_code": boolSetting(in.MailHost != "" || in.MailFrom != ""),
		"site.installed_at":       Now().Format(time.RFC3339),
	}
	for k, v := range siteSettings {
		if err := s.upsertSetting(ctx, k, v, admin.ID); err != nil {
			s.markStep(ctx, "site", "failed", err.Error())
			return nil, err
		}
	}
	s.markStep(ctx, "site", "done", in.SiteName)

	// Web Push is the mobile notification channel (no native app exists), so a
	// fresh install gets a VAPID pair automatically.
	if _, err := s.EnsureVAPIDKeys(ctx); err == nil {
		_ = s.upsertSetting(ctx, "push.enabled", "true", admin.ID)
	}

	if in.MailHost != "" {
		s.markStep(ctx, "mail", "running", "")
		for k, v := range map[string]string{
			"mail.host": in.MailHost, "mail.port": itoa(uint64(in.MailPort)),
			"mail.user": in.MailUser, "mail.from": orDefault(in.MailFrom, in.MailUser),
		} {
			if v != "" {
				s.upsertSetting(ctx, k, v, admin.ID)
			}
		}
		s.markStep(ctx, "mail", "done", in.MailHost)
	} else {
		s.markStep(ctx, "mail", "done", "skipped")
	}

	s.markStep(ctx, "modules", "running", "")
	modules := in.Modules
	if len(modules) == 0 {
		modules = s.Cfg.Modules.Enabled
	}
	if err := s.upsertSetting(ctx, "modules.enabled", mustJSON(modules), admin.ID); err != nil {
		s.markStep(ctx, "modules", "failed", err.Error())
		return nil, err
	}
	s.markStep(ctx, "modules", "done", fmt.Sprintf("%d modules", len(modules)))

	if in.DemoData {
		s.SeedDemo(ctx)
	}
	s.SeedBaseline(ctx)

	// Arm a console key so the operator can always get back in, even if the
	// password is lost and mail is down. Plaintext is returned exactly once.
	adminKey, keyCreated := s.EnsureAdminKey(ctx, admin.ID, admin.Username)
	if keyCreated {
		s.markStep(ctx, "admin_key", "done", "generated")
	} else {
		s.markStep(ctx, "admin_key", "done", "existing")
	}

	s.markStep(ctx, "finish", "running", "")
	if err := os.MkdirAll(s.Cfg.App.DataDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(s.lockFilePath(), []byte(Now().Format(time.RFC3339)), 0o600); err != nil {
		s.markStep(ctx, "finish", "failed", err.Error())
		return nil, err
	}
	s.markStep(ctx, "finish", "done", "installed")
	s.Audit(ctx, AuditEvent{ActorID: admin.ID, Action: "system.install", TargetType: "system",
		Detail: in.SiteName})
	out := map[string]interface{}{"installed": true, "admin": admin.Username,
		"site": in.SiteName, "modules": modules}
	if keyCreated {
		out["admin_key"] = adminKey
	}
	return out, nil
}

func (s *Service) installValidate(in InstallInput) error {
	if len(in.SiteName) < 2 {
		return Invalid("site name is required")
	}
	if !strings.HasPrefix(in.SiteURL, "http://") && !strings.HasPrefix(in.SiteURL, "https://") {
		return Invalid("site url must start with http:// or https://")
	}
	if !auth.ValidUsername(in.AdminUser) {
		return Invalid("username must be 3-32 letters, digits or underscores")
	}
	if in.AdminMail != "" && !auth.ValidEmail(in.AdminMail) {
		return Invalid("invalid administrator email")
	}
	if err := auth.ValidatePasswordStrength(in.AdminPass); err != nil {
		return Invalid("%s", err.Error())
	}
	for _, m := range in.Modules {
		found := false
		for _, known := range s.Cfg.Modules.Enabled {
			if known == m {
				found = true
				break
			}
		}
		if !found {
			return Invalid("module %s is not available in this build", m)
		}
	}
	return nil
}

func (s *Service) createInstallAdmin(ctx context.Context, in InstallInput) (*model.User, error) {
	var existing model.User
	if err := s.DB.WithContext(ctx).Where("username = ?", in.AdminUser).Take(&existing).Error; err == nil {
		// Re-running an interrupted install: promote the same account.
		s.DB.Model(&model.User{}).Where("id = ?", existing.ID).Update("role", model.RoleAdmin)
		return &existing, nil
	}
	hash, err := auth.HashPassword(in.AdminPass)
	if err != nil {
		return nil, err
	}
	var email *string
	if in.AdminMail != "" {
		e := strings.ToLower(in.AdminMail)
		email = &e
	}
	u := model.User{PublicID: NewPublicID(), Username: in.AdminUser, Email: email,
		PasswordHash: hash, Role: model.RoleAdmin, Status: model.StatusNormal,
		EmailVerified: email != nil, Level: 10}
	if err := s.DB.WithContext(ctx).Create(&u).Error; err != nil {
		return nil, err
	}
	s.DB.WithContext(ctx).Create(&model.UserProfile{UserID: u.ID, Nickname: in.AdminUser,
		Modules: `["posts","about"]`})
	s.DB.WithContext(ctx).Create(&model.PointsAccount{UserID: u.ID})
	return &u, nil
}

func (s *Service) upsertSetting(ctx context.Context, key, value string, actorID uint64) error {
	var row model.SystemSetting
	err := s.DB.WithContext(ctx).Where("key = ?", key).Take(&row).Error
	if err == gorm.ErrRecordNotFound {
		return s.DB.WithContext(ctx).Create(&model.SystemSetting{Key: key, Value: value,
			Group: strings.Split(key, ".")[0], Public: settingIsPublic(key),
			UpdatedBy: actorID}).Error
	}
	if err != nil {
		return err
	}
	return s.DB.WithContext(ctx).Model(&model.SystemSetting{}).Where("id = ?", row.ID).
		Updates(map[string]interface{}{"value": value, "updated_by": actorID}).Error
}

// boolSetting renders a boolean as the "true"/"false" string settings use.
func boolSetting(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

// SeedBaseline inserts the settings and reference data every instance needs.
func (s *Service) SeedBaseline(ctx context.Context) {
	defaults := map[string]string{
		"site.name": "OpenForum", "site.description": "An open community for builders",
		"site.tagline": "开放 · 协作 · 共享",
		"site.locale":  "zh-CN", "site.theme": "system",
		"registration.enabled": "true", "registration.require_email": "true",
		"registration.email_code": "false", "captcha.required": "true",
		"post.max_length": "50000", "comment.max_length": "5000",
		"moderation.mode": "ai_assist", "upload.max_size_mb": "32",
		"moderation.post_mode": "risk", "moderation.comment_mode": "risk",
		"social.auto_follow_official": "true", "social.official_user_ids": "",
		"feed.hot_half_life_hours": "24", "features.pwa": "true",
	}
	for k, v := range defaults {
		var n int64
		s.DB.WithContext(ctx).Model(&model.SystemSetting{}).Where("key = ?", k).Count(&n)
		if n == 0 {
			s.DB.WithContext(ctx).Create(&model.SystemSetting{Key: k, Value: v,
				Group: strings.Split(k, ".")[0], Public: settingIsPublic(k)})
		}
	}
	var catCount int64
	s.DB.WithContext(ctx).Model(&model.Category{}).Count(&catCount)
	if catCount == 0 {
		cats := []model.Category{
			{Slug: "general", Name: "General", Description: "Anything goes", SortOrder: 1},
			{Slug: "tech", Name: "Technology", Description: "Code, tools and hardware", SortOrder: 2},
			{Slug: "showcase", Name: "Showcase", Description: "Share what you built", SortOrder: 3},
			{Slug: "help", Name: "Help", Description: "Ask and answer", SortOrder: 4},
		}
		for i := range cats {
			s.DB.WithContext(ctx).Create(&cats[i])
		}
	}
	s.SeedDefaultPlans(ctx)
	s.seedBadges(ctx)
	s.seedRoles(ctx)
}

func (s *Service) seedBadges(ctx context.Context) {
	badges := []model.Badge{
		{Code: "newcomer", Name: "Newcomer", Description: "Joined the community", Category: "newcomer", Rule: "register"},
		{Code: "verified", Name: "Verified", Description: "Identity verified", Category: "official", Rule: "certification"},
		{Code: "first_post", Name: "First Post", Description: "Published a first post", Category: "active", Rule: "post.count>=1"},
		{Code: "helper", Name: "Helper", Description: "Accepted answers in help", Category: "contribution", Rule: "answer.accepted>=10"},
		{Code: "creator", Name: "Creator", Description: "Published 10 posts", Category: "creator", Rule: "post.count>=10"},
	}
	for _, b := range badges {
		var n int64
		s.DB.WithContext(ctx).Model(&model.Badge{}).Where("code = ?", b.Code).Count(&n)
		if n == 0 {
			s.DB.WithContext(ctx).Create(&b)
		}
	}
}

// seedRoles installs the default role/permission matrix when the tables are
// empty. Custom roles are additive and never remove the built-ins.
func (s *Service) seedRoles(ctx context.Context) {
	var n int64
	s.DB.WithContext(ctx).Model(&model.Permission{}).Count(&n)
	if n > 0 {
		return
	}
	perms := []model.Permission{
		{Name: "post.create", Description: "Create posts", Group: "content"},
		{Name: "post.delete.any", Description: "Delete any post", Group: "moderation"},
		{Name: "comment.delete.any", Description: "Delete any comment", Group: "moderation"},
		{Name: "user.ban", Description: "Ban users", Group: "moderation"},
		{Name: "user.mute", Description: "Mute users", Group: "moderation"},
		{Name: "report.handle", Description: "Handle reports", Group: "moderation"},
		{Name: "certification.review", Description: "Review certifications", Group: "moderation"},
		{Name: "admin.dashboard", Description: "View dashboard", Group: "admin"},
		{Name: "admin.users", Description: "Manage users", Group: "admin"},
		{Name: "admin.settings", Description: "Change settings", Group: "admin"},
		{Name: "admin.audit", Description: "Read audit log", Group: "admin"},
		{Name: "admin.plugins", Description: "Manage plugins", Group: "admin"},
		{Name: "admin.system", Description: "System operations", Group: "admin"},
		{Name: "video.upload", Description: "Upload video", Group: "content"},
		{Name: "channel.create", Description: "Create channel", Group: "content"},
	}
	ids := map[string]uint64{}
	for i := range perms {
		if err := s.DB.WithContext(ctx).Create(&perms[i]).Error; err != nil {
			continue
		}
		ids[perms[i].Name] = perms[i].ID
	}
	roles := []struct {
		Code  string
		Name  string
		Rank  int
		Perms []string
	}{
		{Code: model.RoleUser, Name: "User", Rank: 1, Perms: []string{"post.create", "video.upload", "channel.create"}},
		{Code: model.RoleCreator, Name: "Creator", Rank: 2, Perms: []string{"post.create", "video.upload", "channel.create"}},
		{Code: model.RoleModerator, Name: "Moderator", Rank: 3, Perms: []string{"post.create", "post.delete.any",
			"comment.delete.any", "user.mute", "report.handle", "admin.dashboard"}},
		{Code: model.RoleVerifier, Name: "Verifier", Rank: 4, Perms: []string{"certification.review", "admin.dashboard"}},
		{Code: model.RoleSupport, Name: "Support", Rank: 5, Perms: []string{"admin.dashboard", "admin.users"}},
		{Code: model.RoleAdmin, Name: "Administrator", Rank: 10, Perms: []string{}},
	}
	for _, r := range roles {
		role := model.Role{Name: r.Code, DisplayName: r.Name, Rank: r.Rank, System: true}
		if err := s.DB.WithContext(ctx).Create(&role).Error; err != nil {
			continue
		}
		var codes []string
		if r.Code == model.RoleAdmin {
			for code := range ids {
				codes = append(codes, code)
			}
		} else {
			codes = r.Perms
		}
		for _, c := range codes {
			if pid, ok := ids[c]; ok {
				s.DB.WithContext(ctx).Create(&model.RolePermission{RoleID: role.ID, PermissionID: pid})
			}
		}
	}
}

// SeedDemo creates a small, clearly labelled demo dataset for screenshots.
func (s *Service) SeedDemo(ctx context.Context) {
	var n int64
	s.DB.WithContext(ctx).Model(&model.Post{}).Count(&n)
	if n > 0 {
		return
	}
	var admin model.User
	if err := s.DB.WithContext(ctx).Where("role = ?", model.RoleAdmin).Take(&admin).Error; err != nil {
		return
	}
	for i, t := range []string{"Welcome to OpenForum", "How we built the PWA", "Community guidelines draft"} {
		p := model.Post{PublicID: NewPublicID(), AuthorID: admin.ID, Title: t,
			ContentHTML: "<p>This is demo content. Feel free to delete it.</p>",
			ContentText: "This is demo content. Feel free to delete it.",
			Status:      model.PostPublished, Visibility: model.VisPublic, CategoryID: uint64(i%4 + 1)}
		now := Now()
		p.PublishedAt = &now
		s.DB.WithContext(ctx).Create(&p)
	}
}

var _ = errors.Is
