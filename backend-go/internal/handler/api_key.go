package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/service"
)

// ListAPIKeys handles GET /me/api-keys.
func (h *Handler) ListAPIKeys(c *gin.Context) {
	items, err := h.Svc.ListAPIKeys(c.Request.Context(), me(c).UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items})
}

// CreateAPIKey handles POST /me/api-keys. The plaintext token is in the
// response and never stored, so the client must show it once.
func (h *Handler) CreateAPIKey(c *gin.Context) {
	var in service.APIKeyInput
	if !h.bind(c, &in) {
		return
	}
	key, err := h.Svc.CreateAPIKey(c.Request.Context(), me(c).UserID, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, key)
}

// RevokeAPIKey handles DELETE /me/api-keys/:id.
func (h *Handler) RevokeAPIKey(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.RevokeAPIKey(c.Request.Context(), me(c).UserID, idv); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"revoked": true})
}
