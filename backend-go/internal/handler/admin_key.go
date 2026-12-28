package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/httpx"
)

// AdminKeyInfo handles GET /admin/admin-key: armed or not, for whom, since when.
func (h *Handler) AdminKeyInfo(c *gin.Context) {
	httpx.OK(c, h.Svc.AdminKeyInfo(c.Request.Context()))
}

// AdminKeyRotate handles POST /admin/admin-key and returns the new key once.
func (h *Handler) AdminKeyRotate(c *gin.Context) {
	var in struct {
		Username string `json:"username"`
	}
	_ = c.ShouldBindJSON(&in)
	u := me(c)
	key, err := h.Svc.RotateAdminKey(c.Request.Context(), u.UserID, in.Username)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"admin_key": key, "username": in.Username})
}

// AdminKeyClear handles DELETE /admin/admin-key.
func (h *Handler) AdminKeyClear(c *gin.Context) {
	u := me(c)
	if err := h.Svc.ClearAdminKey(c.Request.Context(), u.UserID); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"cleared": true})
}
