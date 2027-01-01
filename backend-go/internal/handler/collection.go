package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/service"
)

// ListCollections handles GET /collections.
func (h *Handler) ListCollections(c *gin.Context) {
	page, size := paging(c)
	items, meta, err := h.Svc.ListCollections(c.Request.Context(), me(c).UserID, queryUint(c, "owner_id"), page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items, "page": meta})
}

// CollectionDetail handles GET /collections/:id, where :id is the slug.
func (h *Handler) CollectionDetail(c *gin.Context) {
	actor := me(c)
	v, err := h.Svc.CollectionDetail(c.Request.Context(), actor.UserID, actor.Role, c.Param("id"))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// CreateCollection handles POST /collections.
func (h *Handler) CreateCollection(c *gin.Context) {
	var in service.CollectionInput
	if !h.bind(c, &in) {
		return
	}
	v, err := h.Svc.CreateCollection(c.Request.Context(), me(c).UserID, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, v)
}

// UpdateCollection handles PATCH /collections/:id.
func (h *Handler) UpdateCollection(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in service.CollectionInput
	if !h.bind(c, &in) {
		return
	}
	actor := me(c)
	v, err := h.Svc.UpdateCollection(c.Request.Context(), actor.UserID, actor.Role, idv, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// DeleteCollection handles DELETE /collections/:id.
func (h *Handler) DeleteCollection(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	actor := me(c)
	if err := h.Svc.DeleteCollection(c.Request.Context(), actor.UserID, actor.Role, idv); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"deleted": true})
}

// AddCollectionItem handles POST /collections/:id/items.
func (h *Handler) AddCollectionItem(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in struct {
		PostID uint64 `json:"post_id"`
		Note   string `json:"note"`
	}
	if !h.bind(c, &in) {
		return
	}
	if in.PostID == 0 {
		httpx.Fail(c, httpx.CodeValidation, "post_id is required")
		return
	}
	actor := me(c)
	v, err := h.Svc.AddCollectionItem(c.Request.Context(), actor.UserID, actor.Role, idv, in.PostID, in.Note)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// RemoveCollectionItem handles DELETE /collections/:id/items/:post_id.
func (h *Handler) RemoveCollectionItem(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	postID, ok := id(c, "post_id")
	if !ok {
		return
	}
	actor := me(c)
	if err := h.Svc.RemoveCollectionItem(c.Request.Context(), actor.UserID, actor.Role, idv, postID); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"deleted": true})
}

// ReorderCollection handles PATCH /collections/:id/order.
func (h *Handler) ReorderCollection(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in struct {
		PostIDs []uint64 `json:"post_ids"`
	}
	if !h.bind(c, &in) {
		return
	}
	actor := me(c)
	if err := h.Svc.ReorderCollection(c.Request.Context(), actor.UserID, actor.Role, idv, in.PostIDs); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"reordered": true})
}

// SubscribeCollection handles POST /collections/:id/subscribe (:id is the slug).
func (h *Handler) SubscribeCollection(c *gin.Context) {
	actor := me(c)
	v, err := h.Svc.SubscribeCollection(c.Request.Context(), actor.UserID, actor.Role, c.Param("id"))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// UnsubscribeCollection handles DELETE /collections/:id/subscribe.
func (h *Handler) UnsubscribeCollection(c *gin.Context) {
	actor := me(c)
	v, err := h.Svc.UnsubscribeCollection(c.Request.Context(), actor.UserID, actor.Role, c.Param("id"))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// MyCollectionSubscriptions handles GET /me/collection-subscriptions.
func (h *Handler) MyCollectionSubscriptions(c *gin.Context) {
	page, size := paging(c)
	actor := me(c)
	items, meta, err := h.Svc.CollectionSubscriptions(c.Request.Context(), actor.UserID, actor.Role, page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items, "page": meta})
}
