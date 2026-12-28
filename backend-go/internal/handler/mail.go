package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/service"
)

// MailPresets handles GET /admin/mail/presets.
func (h *Handler) MailPresets(c *gin.Context) {
	httpx.OK(c, gin.H{"presets": h.Svc.MailPresets()})
}

// MailConfigure handles POST /admin/mail/configure: one call sets every mail
// setting, swaps the live mailer and optionally sends a test message.
func (h *Handler) MailConfigure(c *gin.Context) {
	var in service.MailConfigInput
	if !h.bind(c, &in) {
		return
	}
	u := me(c)
	res, err := h.Svc.ConfigureMail(c.Request.Context(), u.UserID, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, res)
}

// MailTemplates handles GET /admin/mail/templates: live templates + shipped
// defaults, so the console can edit and restore without a reload.
func (h *Handler) MailTemplates(c *gin.Context) {
	httpx.OK(c, h.Svc.MailTemplates(c.Request.Context()))
}

// MailTemplatesSave handles POST /admin/mail/templates.
func (h *Handler) MailTemplatesSave(c *gin.Context) {
	var in service.MailTemplates
	if !h.bind(c, &in) {
		return
	}
	u := me(c)
	out, err := h.Svc.SetMailTemplates(c.Request.Context(), u.UserID, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, out)
}
