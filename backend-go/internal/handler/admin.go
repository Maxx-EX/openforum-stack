package handler

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/middleware"
	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/service"
)

// AdminDashboard handles GET /admin/dashboard.
func (h *Handler) AdminDashboard(c *gin.Context) {
	d, err := h.Svc.AdminDashboard(c.Request.Context())
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, d)
}

// AdminUsers handles GET /admin/users.
func (h *Handler) AdminUsers(c *gin.Context) {
	page, size := paging(c)
	// Moderators see masked addresses; revealing needs a full admin.
	reveal := queryBool(c, "reveal") && middleware.RoleRank(me(c).Role) >= middleware.RoleRank(model.RoleAdmin)
	rows, meta, err := h.Svc.AdminListUsers(c.Request.Context(), c.Query("q"),
		c.Query("status"), c.Query("role"), page, size, !reveal)
	if reveal {
		h.Svc.Audit(c.Request.Context(), service.AuditEvent{ActorID: me(c).UserID,
			Action: "admin.users.reveal", TargetType: "user", Detail: c.Query("q")})
	}
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": rows, "page": meta})
}

// AdminSetUserStatus handles POST /admin/users/:id/status.
func (h *Handler) AdminSetUserStatus(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status" binding:"required"`
		Reason string `json:"reason"`
		Until  string `json:"until"`
	}
	if !h.bind(c, &in) {
		return
	}
	var until *time.Time
	if in.Until != "" {
		if t, err := time.Parse(time.RFC3339, in.Until); err == nil {
			until = &t
		}
	}
	if err := h.Svc.SetUserStatus(c.Request.Context(), me(c).UserID, idv, in.Status, in.Reason, until); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"status": in.Status})
}

// AdminReports handles GET /admin/reports.
func (h *Handler) AdminReports(c *gin.Context) {
	page, size := paging(c)
	rows, meta, err := h.Svc.ListReports(c.Request.Context(), c.DefaultQuery("status", "pending"), page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": rows, "page": meta})
}

// AdminHandleReport handles POST /admin/reports/:id.
func (h *Handler) AdminHandleReport(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in struct {
		Accept bool   `json:"accept"`
		Action string `json:"action"`
		Result string `json:"result"`
	}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.HandleReport(c.Request.Context(), me(c).UserID, idv, in.Accept, in.Action, in.Result); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"handled": true})
}

// AdminSettings handles GET /admin/settings.
func (h *Handler) AdminSettings(c *gin.Context) {
	rows, err := h.Svc.GetSettings(c.Request.Context(), c.Query("group"), false)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// AdminOAuth handles GET /admin/oauth.
func (h *Handler) AdminOAuth(c *gin.Context) {
	httpx.OK(c, h.Svc.OAuthAdminConfig(c.Request.Context()))
}

// AdminOAuthConfigure handles POST /admin/oauth/configure.
func (h *Handler) AdminOAuthConfigure(c *gin.Context) {
	var in service.OAuthConfigInput
	if !h.bind(c, &in) {
		return
	}
	cfg, err := h.Svc.ConfigureOAuth(c.Request.Context(), me(c).UserID, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, cfg)
}

// AdminSecurityChecklist handles GET /admin/security/checklist.
func (h *Handler) AdminSecurityChecklist(c *gin.Context) {
	httpx.OK(c, h.Svc.SecurityChecklist(c.Request.Context()))
}

// PublicSettings handles GET /settings (public values only).
func (h *Handler) PublicSettings(c *gin.Context) {
	rows, err := h.Svc.GetSettings(c.Request.Context(), "", true)
	if err != nil {
		h.err(c, err)
		return
	}
	out := map[string]string{}
	for _, r := range rows {
		out[r.Key] = r.Value
	}
	httpx.OK(c, out)
}

// AdminSetSetting handles PUT /admin/settings.
func (h *Handler) AdminSetSetting(c *gin.Context) {
	var in struct {
		Key   string `json:"key" binding:"required"`
		Value string `json:"value"`
	}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.SetSetting(c.Request.Context(), me(c).UserID, in.Key, in.Value); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"saved": true})
}

// AdminAnalytics handles GET /admin/analytics.
func (h *Handler) AdminAnalytics(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "14"))
	v, err := h.Svc.Analytics(c.Request.Context(), days)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// AdminAudit handles GET /admin/audit.
func (h *Handler) AdminAudit(c *gin.Context) {
	page, size := paging(c)
	rows, meta, err := h.Svc.AuditLogs(c.Request.Context(), c.Query("action"), queryUint(c, "actor_id"), page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": rows, "page": meta})
}

// AdminVerifyAudit handles GET /admin/audit/verify.
func (h *Handler) AdminVerifyAudit(c *gin.Context) {
	ok, at, err := h.Svc.VerifyAuditChain(c.Request.Context(), queryInt(c, "limit", 5000))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"valid": ok, "checked_up_to": at})
}

// ModerationQueue handles GET /admin/moderation.
func (h *Handler) ModerationQueue(c *gin.Context) {
	page, size := paging(c)
	q, err := h.Svc.ModerationQueue(c.Request.Context(), page, size, strings.TrimSpace(c.Query("hit")))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, q)
}

// ReviewContent handles POST /admin/moderation/:kind/:id.
func (h *Handler) ReviewContent(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in struct {
		Approve bool   `json:"approve"`
		Note    string `json:"note"`
	}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.ReviewContent(c.Request.Context(), me(c).UserID, c.Param("kind"), idv, in.Approve, in.Note); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"reviewed": true})
}

// SensitiveWords handles GET /admin/sensitive-words.
func (h *Handler) SensitiveWords(c *gin.Context) {
	page, size := paging(c)
	rows, meta, err := h.Svc.ListSensitiveWords(c.Request.Context(), c.Query("q"), page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": rows, "page": meta})
}

// AddSensitiveWord handles POST /admin/sensitive-words.
func (h *Handler) AddSensitiveWord(c *gin.Context) {
	var in struct {
		Word     string `json:"word" binding:"required"`
		Level    string `json:"level"`
		Category string `json:"category"`
	}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.AddSensitiveWord(c.Request.Context(), in.Word, in.Level, in.Category); err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, gin.H{"added": true})
}

// DeleteSensitiveWord handles DELETE /admin/sensitive-words/:id.
func (h *Handler) DeleteSensitiveWord(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.DeleteSensitiveWord(c.Request.Context(), idv); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"deleted": true})
}

// AdminCertifications handles GET /admin/certifications.
func (h *Handler) AdminCertifications(c *gin.Context) {
	page, size := paging(c)
	rows, meta, err := h.Svc.ListCertifications(c.Request.Context(), c.DefaultQuery("status", "pending"), page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": rows, "page": meta})
}

// CertificationCatalog handles GET /certification/types.
func (h *Handler) CertificationCatalog(c *gin.Context) {
	httpx.OK(c, h.Svc.CertificationCatalog(c.Request.Context()))
}

// SubmitCertification handles POST /certification.
func (h *Handler) SubmitCertification(c *gin.Context) {
	var in service.CertificationInput
	if !h.bind(c, &in) {
		return
	}
	req, err := h.Svc.SubmitCertification(c.Request.Context(), me(c).UserID, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, req)
}

// MyCertifications handles GET /certification.
func (h *Handler) MyCertifications(c *gin.Context) {
	rows, err := h.Svc.MyCertifications(c.Request.Context(), me(c).UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// UploadCertificationMaterial handles POST /certification/:id/materials.
func (h *Handler) UploadCertificationMaterial(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	r, size, mime, ok := readUpload(c, 10<<20)
	if !ok {
		return
	}
	m, err := h.Svc.UploadMaterial(c.Request.Context(), me(c).UserID, idv, c.DefaultPostForm("kind", "proof"), mime, size, r)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, gin.H{"id": m.ID, "kind": m.Kind})
}

// ReviewCertification handles POST /admin/certifications/:id.
func (h *Handler) ReviewCertification(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in struct {
		Approve     bool   `json:"approve"`
		Note        string `json:"note"`
		ValidMonths int    `json:"valid_months"`
	}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.ReviewCertification(c.Request.Context(), me(c).UserID, idv, in.Approve, in.Note, in.ValidMonths); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"reviewed": true})
}

// CertificationMaterialURL handles GET /certification/materials/:id/url.
func (h *Handler) CertificationMaterialURL(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	url, err := h.Svc.MaterialURL(c.Request.Context(), me(c).UserID, isAdmin(c), idv)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"url": url, "expires_in": 300})
}

// AdminPlugins handles GET /admin/plugins.
func (h *Handler) AdminPlugins(c *gin.Context) {
	rows, err := h.Svc.ListPlugins(c.Request.Context(), me(c).UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// InstallPlugin handles POST /admin/plugins/install.
func (h *Handler) InstallPlugin(c *gin.Context) {
	var manifest service.PluginManifest
	if err := c.ShouldBindJSON(&manifest); err != nil {
		httpx.Fail(c, httpx.CodeValidation, "invalid manifest: "+err.Error())
		return
	}
	p, err := h.Svc.InstallPlugin(c.Request.Context(), me(c).UserID, manifest, nil)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, p)
}

// GrantPluginPermissions handles POST /admin/plugins/:id/permissions.
func (h *Handler) GrantPluginPermissions(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in struct {
		Scopes []string `json:"scopes" binding:"required"`
	}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.GrantPluginPermissions(c.Request.Context(), me(c).UserID, idv, in.Scopes); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"granted": in.Scopes})
}

// EnablePlugin handles POST /admin/plugins/:id/enable|disable.
func (h *Handler) EnablePlugin(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	enable := c.Param("action") != "disable"
	if err := h.Svc.SetPluginEnabled(c.Request.Context(), me(c).UserID, idv, enable); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"enabled": enable})
}

// UninstallPlugin handles DELETE /admin/plugins/:id.
func (h *Handler) UninstallPlugin(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.UninstallPlugin(c.Request.Context(), me(c).UserID, idv); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"uninstalled": true})
}

// AdminOfficialList handles GET /admin/official: who is an official account.
func (h *Handler) AdminOfficialList(c *gin.Context) {
	ctx := c.Request.Context()
	ids := h.Svc.OfficialUserIDs(ctx)
	rows := []gin.H{}
	for _, id := range ids {
		u, err := h.Svc.AdminUserBrief(ctx, id)
		if err != nil {
			continue
		}
		rows = append(rows, gin.H{"id": id, "username": u.Username, "nickname": u.Nickname,
			"role": u.Role, "verified_type": u.VerifiedType, "followers": u.FollowerCount})
	}
	httpx.OK(c, gin.H{"items": rows, "total": len(rows),
		"auto_follow": h.Svc.SettingBool(ctx, "social.auto_follow_official", true)})
}

// AdminMarkOfficial handles POST /admin/users/:id/official.
func (h *Handler) AdminMarkOfficial(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in struct {
		Official bool `json:"official"`
	}
	if !h.bind(c, &in) {
		return
	}
	links, err := h.Svc.MarkOfficial(c.Request.Context(), me(c).UserID, idv, in.Official)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"official": in.Official, "follows_created": links})
}

// AdminBackfillOfficial handles POST /admin/official/backfill.
// AdminBroadcastOfficial pushes one official message into every member's inbox.
func (h *Handler) AdminBroadcastOfficial(c *gin.Context) {
	var in struct {
		Title string `json:"title"`
		Body  string `json:"body"`
		Limit int    `json:"limit"`
	}
	if !h.bind(c, &in) {
		return
	}
	sent, failed, err := h.Svc.BroadcastOfficial(c.Request.Context(), me(c).UserID, in.Title, in.Body, in.Limit)
	if err != nil {
		h.err(c, err)
		return
	}
	h.Svc.Audit(c.Request.Context(), service.AuditEvent{ActorID: me(c).UserID,
		Action: "official.broadcast", TargetType: "system",
		Detail: fmt.Sprintf("sent=%d failed=%d", sent, failed)})
	httpx.OK(c, gin.H{"sent": sent, "failed": failed})
}

func (h *Handler) AdminBackfillOfficial(c *gin.Context) {
	users, links := h.Svc.BackfillOfficialFollows(c.Request.Context())
	h.Svc.Audit(c.Request.Context(), service.AuditEvent{ActorID: me(c).UserID,
		Action: "official.backfill", TargetType: "system",
		Detail: fmt.Sprintf("users=%d links=%d", users, links)})
	httpx.OK(c, gin.H{"users": users, "follows_created": links})
}
