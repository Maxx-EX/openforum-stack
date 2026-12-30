package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/service"
)

// ListLive handles GET /live.
func (h *Handler) ListLive(c *gin.Context) {
	page, size := paging(c)
	items, meta, err := h.Svc.ListLive(c.Request.Context(), me(c).UserID, c.DefaultQuery("status", ""), page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items, "page": meta})
}

// LiveDetail handles GET /live/:id.
func (h *Handler) LiveDetail(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	v, err := h.Svc.LiveDetail(c.Request.Context(), me(c).UserID, idv)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// CreateLive handles POST /live.
func (h *Handler) CreateLive(c *gin.Context) {
	var in service.LiveInput
	if !h.bind(c, &in) {
		return
	}
	v, err := h.Svc.CreateLive(c.Request.Context(), me(c).UserID, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, v)
}

// UpdateLive handles PATCH /live/:id.
func (h *Handler) UpdateLive(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in service.LiveInput
	if !h.bind(c, &in) {
		return
	}
	actor := me(c)
	v, err := h.Svc.UpdateLive(c.Request.Context(), actor.UserID, actor.Role, idv, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// StartLive handles POST /live/:id/start.
func (h *Handler) StartLive(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	actor := me(c)
	v, err := h.Svc.StartLive(c.Request.Context(), actor.UserID, actor.Role, idv)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// EndLive handles POST /live/:id/end.
func (h *Handler) EndLive(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	actor := me(c)
	v, err := h.Svc.EndLive(c.Request.Context(), actor.UserID, actor.Role, idv)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// LiveReminder handles POST /live/:id/reminder and DELETE on the same path.
func (h *Handler) LiveReminder(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	on := c.Request.Method != "DELETE"
	count, err := h.Svc.ToggleLiveReminder(c.Request.Context(), me(c).UserID, idv, on)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"reminded": on, "reminder_count": count})
}

// JoinLive handles POST /live/:id/join.
func (h *Handler) JoinLive(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	count, err := h.Svc.JoinLive(c.Request.Context(), me(c).UserID, idv)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"viewer_count": count})
}

// LiveMessages handles GET /live/:id/messages.
func (h *Handler) LiveMessages(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	items, err := h.Svc.LiveMessages(c.Request.Context(), idv, 80)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items})
}

// PostLiveMessage handles POST /live/:id/messages.
func (h *Handler) PostLiveMessage(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in struct {
		Content string `json:"content"`
	}
	if !h.bind(c, &in) {
		return
	}
	msg, err := h.Svc.PostLiveMessage(c.Request.Context(), me(c).UserID, idv, in.Content)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, msg)
}
