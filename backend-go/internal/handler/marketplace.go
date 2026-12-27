package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/middleware"
	"github.com/openforum/openforum/backend-go/internal/service"
)

// ListListings handles GET /marketplace/listings.
func (h *Handler) ListListings(c *gin.Context) {
	page, size := paging(c)
	var seller uint64
	seller = queryUint(c, "seller_id")
	items, meta, err := h.Svc.ListListings(c.Request.Context(), me(c).UserID, service.ListingQuery{
		Kind: c.Query("kind"), Seller: seller, Q: c.Query("q"), Sort: c.Query("sort"),
		Page: page, Size: size,
	})
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items, "page": meta})
}

// ListingDetail handles GET /marketplace/listings/:id (numeric or public id).
func (h *Handler) ListingDetail(c *gin.Context) {
	id, ok := middleware.ParseUintParam(c, "id")
	publicID := ""
	if !ok {
		publicID = c.Param("id")
	}
	v, err := h.Svc.ListingDetail(c.Request.Context(), me(c).UserID, id, publicID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// CreateListing handles POST /marketplace/listings.
func (h *Handler) CreateListing(c *gin.Context) {
	var in service.ListingInput
	if !h.bind(c, &in) {
		return
	}
	l, err := h.Svc.CreateListing(c.Request.Context(), me(c).UserID, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, l)
}

// UpdateListing handles PATCH /marketplace/listings/:id.
func (h *Handler) UpdateListing(c *gin.Context) {
	id, ok := middleware.ParseUintParam(c, "id")
	if !ok {
		httpx.Fail(c, httpx.CodeValidation, "invalid id")
		return
	}
	var in service.ListingInput
	if !h.bind(c, &in) {
		return
	}
	u := me(c)
	l, err := h.Svc.UpdateListing(c.Request.Context(), u.UserID, u.Role == "admin", id, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, l)
}

// DeleteListing handles DELETE /marketplace/listings/:id (archives it).
func (h *Handler) DeleteListing(c *gin.Context) {
	id, ok := middleware.ParseUintParam(c, "id")
	if !ok {
		httpx.Fail(c, httpx.CodeValidation, "invalid id")
		return
	}
	u := me(c)
	if err := h.Svc.DeleteListing(c.Request.Context(), u.UserID, u.Role == "admin", id); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"archived": true})
}

// PurchaseListing handles POST /marketplace/listings/:id/purchase.
func (h *Handler) PurchaseListing(c *gin.Context) {
	id, ok := middleware.ParseUintParam(c, "id")
	if !ok {
		httpx.Fail(c, httpx.CodeValidation, "invalid id")
		return
	}
	order, err := h.Svc.Purchase(c.Request.Context(), me(c).UserID, id)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, order)
}

// MyEntitlements handles GET /marketplace/entitlements.
func (h *Handler) MyEntitlements(c *gin.Context) {
	page, size := paging(c)
	items, meta, err := h.Svc.MyEntitlements(c.Request.Context(), me(c).UserID, page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items, "page": meta})
}

// SellerStats handles GET /marketplace/stats.
func (h *Handler) SellerStats(c *gin.Context) {
	httpx.OK(c, h.Svc.SellerStats(c.Request.Context(), me(c).UserID))
}
