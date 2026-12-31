package handler

import (
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/httpx"
)

type webhookIn struct {
	URL    string   `json:"url"`
	Events []string `json:"events"`
	Active *bool    `json:"active"`
}

// ListWebhooks handles GET /me/webhooks.
func (h *Handler) ListWebhooks(c *gin.Context) {
	rows, err := h.Svc.ListWebhooks(c.Request.Context(), me(c).UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": rows, "catalogue": h.Svc.WebhookEvents()})
}

// CreateWebhook handles POST /me/webhooks and reveals the signing secret once.
func (h *Handler) CreateWebhook(c *gin.Context) {
	var in webhookIn
	if !h.bind(c, &in) {
		return
	}
	events := strings.Join(in.Events, ",")
	if events == "" {
		httpx.Fail(c, httpx.CodeValidation, "pick at least one event")
		return
	}
	wh, err := h.Svc.CreateWebhook(c.Request.Context(), me(c).UserID, strings.TrimSpace(in.URL), events)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, gin.H{"webhook": wh, "secret": wh.Secret})
}

// UpdateWebhook handles PATCH /me/webhooks/:id.
func (h *Handler) UpdateWebhook(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in webhookIn
	if !h.bind(c, &in) {
		return
	}
	wh, err := h.Svc.UpdateWebhook(c.Request.Context(), me(c).UserID, idv,
		strings.TrimSpace(in.URL), strings.Join(in.Events, ","), in.Active)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, wh)
}

// DeleteWebhook handles DELETE /me/webhooks/:id.
func (h *Handler) DeleteWebhook(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.DeleteWebhook(c.Request.Context(), me(c).UserID, idv); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"deleted": true})
}

// TestWebhook handles POST /me/webhooks/:id/test.
func (h *Handler) TestWebhook(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.TestWebhook(c.Request.Context(), me(c).UserID, idv); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"delivered": true})
}

// WebhookDeliveries handles GET /me/webhooks/:id/deliveries.
func (h *Handler) WebhookDeliveries(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	rows, err := h.Svc.WebhookDeliveries(c.Request.Context(), me(c).UserID, idv, 30)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": rows})
}
