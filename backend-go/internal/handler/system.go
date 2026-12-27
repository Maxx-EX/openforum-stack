package handler

import (
	"io"

	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/service"
)

// Health handles GET /healthz.
func (h *Handler) Health(c *gin.Context) {
	rep := h.Svc.Health(c.Request.Context())
	if rep.Status == "down" {
		c.JSON(503, rep)
		return
	}
	httpx.OK(c, rep)
}

// SystemStats handles GET /admin/system/stats.
func (h *Handler) SystemStats(c *gin.Context) {
	httpx.OK(c, h.Svc.SystemStats(c.Request.Context()))
}

// SystemLogs handles GET /admin/system/logs.
func (h *Handler) SystemLogs(c *gin.Context) {
	httpx.OK(c, gin.H{"lines": h.Svc.RecentLogs(queryInt(c, "lines", 200))})
}

// Modules handles GET /modules.
func (h *Handler) Modules(c *gin.Context) {
	httpx.OK(c, h.Svc.EnabledModules(c.Request.Context()))
}

// TranscodeStats handles GET /admin/system/transcode.
func (h *Handler) TranscodeStats(c *gin.Context) {
	httpx.OK(c, h.Svc.TranscodeStats(c.Request.Context()))
}

// InstallStatus handles GET /install/status.
func (h *Handler) InstallStatus(c *gin.Context) {
	st, err := h.Svc.InstallStatus(c.Request.Context())
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, st)
}

// InstallRun handles POST /install.
func (h *Handler) InstallRun(c *gin.Context) {
	var in service.InstallInput
	if !h.bind(c, &in) {
		return
	}
	res, err := h.Svc.RunInstall(c.Request.Context(), in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, res)
}

// CreateOrder handles POST /orders.
func (h *Handler) CreateOrder(c *gin.Context) {
	var in struct {
		ProductType string `json:"product_type" binding:"required"`
		ProductID   uint64 `json:"product_id" binding:"required"`
		Title       string `json:"title"`
		AmountCents int64  `json:"amount_cents"`
		Currency    string `json:"currency"`
	}
	if !h.bind(c, &in) {
		return
	}
	// Purchasable products use server-side prices only.
	switch in.ProductType {
	case "membership":
		order, err := h.Svc.BuyMembership(c.Request.Context(), me(c).UserID, in.ProductID)
		if err != nil {
			h.err(c, err)
			return
		}
		httpx.Created(c, order)
	case "channel":
		res, err := h.Svc.SubscribeChannel(c.Request.Context(), me(c).UserID, in.ProductID)
		if err != nil {
			h.err(c, err)
			return
		}
		httpx.Created(c, res)
	default:
		httpx.Fail(c, httpx.CodeValidation, "this product cannot be purchased directly")
	}
}

// PayOrder handles POST /orders/:order_no/pay.
func (h *Handler) PayOrder(c *gin.Context) {
	var in struct {
		Provider string `json:"provider"`
	}
	_ = c.ShouldBindJSON(&in)
	res, err := h.Svc.PayOrder(c.Request.Context(), me(c).UserID, c.Param("order_no"), in.Provider)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, res)
}

// MyOrders handles GET /orders.
func (h *Handler) MyOrders(c *gin.Context) {
	page, size := paging(c)
	rows, meta, err := h.Svc.ListOrders(c.Request.Context(), me(c).UserID, c.Query("status"), page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": rows, "page": meta})
}

// StripeWebhook handles POST /webhooks/stripe.
func (h *Handler) StripeWebhook(c *gin.Context) {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if err != nil {
		httpx.Fail(c, httpx.CodeBadRequest, "cannot read payload")
		return
	}
	// The signature is mandatory: an unsigned webhook is never trusted.
	if err := h.Svc.VerifyStripeSignature(body, c.GetHeader("Stripe-Signature"), 0); err != nil {
		httpx.Fail(c, httpx.CodeForbidden, err.Error())
		return
	}
	if err := h.Svc.HandleStripeEvent(c.Request.Context(), body); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"received": true})
}

// AdminMarkOrderPaid handles POST /admin/orders/:order_no/paid.
func (h *Handler) AdminMarkOrderPaid(c *gin.Context) {
	var in struct {
		Note string `json:"note"`
	}
	_ = c.ShouldBindJSON(&in)
	if err := h.Svc.MarkOrderPaidManual(c.Request.Context(), me(c).UserID, c.Param("order_no"), in.Note); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"paid": true})
}

// Robots handles GET /robots.txt.
func (h *Handler) Robots(c *gin.Context) {
	c.String(200, "User-agent: *\nDisallow: /admin\nDisallow: /api/\nSitemap: %s/sitemap.xml\n",
		h.Cfg.App.BaseURL)
}

// Manifest handles GET /manifest.webmanifest (PWA, served dynamically so the
// site name follows the instance settings).
func (h *Handler) Manifest(c *gin.Context) {
	name := h.Svc.SettingPublic(c.Request.Context(), "site.name", "OpenForum")
	desc := h.Svc.SettingPublic(c.Request.Context(), "site.description", "An open community")
	c.Header("Content-Type", "application/manifest+json")
	c.JSON(200, gin.H{
		"name": name, "short_name": name, "description": desc,
		"start_url": "/", "scope": "/", "display": "standalone",
		"background_color": "#0b0f14", "theme_color": "#0b0f14",
		"orientation": "any",
		"icons": []gin.H{
			{"src": "/icons/icon-192.png", "sizes": "192x192", "type": "image/png", "purpose": "any"},
			{"src": "/icons/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "any"},
			{"src": "/icons/maskable-512.png", "sizes": "512x512", "type": "image/png", "purpose": "maskable"},
			{"src": "/icons/apple-touch-icon.png", "sizes": "180x180", "type": "image/png"},
		},
	})
}

// PushKey exposes the VAPID public key so browsers can subscribe.
func (h *Handler) PushKey(c *gin.Context) {
	httpx.OK(c, h.Svc.PushPublicKey(c.Request.Context()))
}

// PushSubscribe stores a browser subscription for the current user.
func (h *Handler) PushSubscribe(c *gin.Context) {
	var in struct {
		Subscription struct {
			Endpoint string `json:"endpoint"`
			Keys     struct {
				P256dh string `json:"p256dh"`
				Auth   string `json:"auth"`
			} `json:"keys"`
		} `json:"subscription"`
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if !h.bind(c, &in) {
		return
	}
	endpoint, p256dh, auth := in.Endpoint, in.Keys.P256dh, in.Keys.Auth
	if endpoint == "" {
		endpoint = in.Subscription.Endpoint
		p256dh = in.Subscription.Keys.P256dh
		auth = in.Subscription.Keys.Auth
	}
	if err := h.Svc.SubscribePush(c.Request.Context(), me(c).UserID, endpoint, p256dh, auth,
		c.GetHeader("User-Agent")); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"subscribed": true})
}

// PushUnsubscribe removes a browser subscription.
func (h *Handler) PushUnsubscribe(c *gin.Context) {
	endpoint := c.Query("endpoint")
	var in struct {
		Endpoint string `json:"endpoint"`
	}
	if endpoint == "" {
		_ = c.ShouldBindJSON(&in)
		endpoint = in.Endpoint
	}
	if endpoint == "" {
		httpx.Fail(c, httpx.CodeValidation, "endpoint is required")
		return
	}
	if err := h.Svc.UnsubscribePush(c.Request.Context(), me(c).UserID, endpoint); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"subscribed": false})
}
