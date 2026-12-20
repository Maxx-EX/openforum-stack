package handler

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/service"
)

// Profile handles GET /users/:ident (id, public id or username).
func (h *Handler) Profile(c *gin.Context) {
	v, err := h.Svc.Profile(c.Request.Context(), me(c).UserID, c.Param("id"))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// UpdateProfile handles PATCH /me/profile.
func (h *Handler) UpdateProfile(c *gin.Context) {
	var in service.ProfileInput
	if !h.bind(c, &in) {
		return
	}
	p, err := h.Svc.UpdateProfile(c.Request.Context(), me(c).UserID, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, p)
}

// Me handles GET /me.
func (h *Handler) Me(c *gin.Context) {
	id := me(c)
	u, err := h.Svc.PublicUserByID(c.Request.Context(), id.UserID, id.UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, u)
}

// Follow handles POST /users/:id/follow.
func (h *Handler) Follow(c *gin.Context) {
	target, ok := id(c, "id")
	if !ok {
		return
	}
	res, err := h.Svc.Follow(c.Request.Context(), me(c).UserID, target)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, res)
}

// Unfollow handles DELETE /users/:id/follow.
func (h *Handler) Unfollow(c *gin.Context) {
	target, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.Unfollow(c.Request.Context(), me(c).UserID, target); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"following": false})
}

// FollowList handles GET /users/:id/followers and /following.
func (h *Handler) FollowList(c *gin.Context) {
	target, ok := id(c, "id")
	if !ok {
		return
	}
	page, size := paging(c)
	rows, meta, err := h.Svc.FollowList(c.Request.Context(), me(c).UserID, target, c.Param("kind"), page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": rows, "page": meta})
}

// ResolveFollowRequest approves or rejects a pending follow request.
func (h *Handler) ResolveFollowRequest(c *gin.Context) {
	rid, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.ResolveFollowRequest(c.Request.Context(), me(c).UserID, rid, queryBool(c, "approve")); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"ok": true})
}

// Block handles POST/DELETE /users/:id/block.
func (h *Handler) Block(c *gin.Context) {
	target, ok := id(c, "id")
	if !ok {
		return
	}
	enable := c.Request.Method == "POST"
	if err := h.Svc.Block(c.Request.Context(), me(c).UserID, target, c.DefaultQuery("kind", "all"), enable); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"blocked": enable})
}

// BlockList handles GET /me/blocks.
func (h *Handler) BlockList(c *gin.Context) {
	rows, err := h.Svc.BlockList(c.Request.Context(), me(c).UserID, c.DefaultQuery("kind", "all"))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// SuggestedUsers handles GET /users/suggested.
func (h *Handler) SuggestedUsers(c *gin.Context) {
	rows, err := h.Svc.SuggestedUsers(c.Request.Context(), me(c).UserID, queryInt(c, "limit", 8))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// PointsOverview handles GET /points.
func (h *Handler) PointsOverview(c *gin.Context) {
	v, err := h.Svc.PointsOverview(c.Request.Context(), me(c).UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// CheckIn handles POST /points/checkin.
func (h *Handler) CheckIn(c *gin.Context) {
	v, err := h.Svc.CheckIn(c.Request.Context(), me(c).UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// PointsLeaderboard handles GET /points/leaderboard.
func (h *Handler) PointsLeaderboard(c *gin.Context) {
	rows, err := h.Svc.PointsLeaderboard(c.Request.Context(), queryInt(c, "limit", 20))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// Tasks handles GET /tasks.
func (h *Handler) Tasks(c *gin.Context) {
	rows, err := h.Svc.Tasks(c.Request.Context(), me(c).UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// ClaimTask handles POST /tasks/:code/claim.
func (h *Handler) ClaimTask(c *gin.Context) {
	points, err := h.Svc.ClaimTask(c.Request.Context(), me(c).UserID, c.Param("code"))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"points": points})
}

// Badges handles GET /badges (catalogue + own).
func (h *Handler) Badges(c *gin.Context) {
	cat, err := h.Svc.BadgeCatalogue(c.Request.Context())
	if err != nil {
		h.err(c, err)
		return
	}
	mine, err := h.Svc.UserBadges(c.Request.Context(), me(c).UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"catalogue": cat, "mine": mine})
}

// ToggleBadgeVisibility handles POST /badges/:code/visibility.
func (h *Handler) ToggleBadgeVisibility(c *gin.Context) {
	if err := h.Svc.ToggleBadgeVisibility(c.Request.Context(), me(c).UserID, c.Param("code"), queryBool(c, "hidden")); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"ok": true})
}

// Plans handles GET /plans.
func (h *Handler) Plans(c *gin.Context) {
	var rows []map[string]interface{}
	if err := h.Svc.DB.WithContext(c.Request.Context()).Table("membership_plans").
		Where("active = ?", true).Order("price_cents ASC").Find(&rows).Error; err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// MySubscription handles GET /me/subscription.
func (h *Handler) MySubscription(c *gin.Context) {
	sub, plan, err := h.Svc.ActiveSubscription(c.Request.Context(), me(c).UserID)
	if err != nil {
		httpx.OK(c, gin.H{"active": false})
		return
	}
	httpx.OK(c, gin.H{"active": true, "subscription": sub, "plan": plan,
		"days_left": int(time.Until(sub.ExpiresAt).Hours() / 24)})
}
