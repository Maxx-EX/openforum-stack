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
