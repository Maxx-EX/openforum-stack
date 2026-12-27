package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/service"
)

type loginRequest struct {
	Identifier    string `json:"identifier" binding:"required"`
	Password      string `json:"password" binding:"required"`
	TOTPCode      string `json:"totp_code"`
	DeviceID      string `json:"device_id"`
	CaptchaTicket string `json:"captcha_ticket"`
}

// Register handles POST /auth/register.
func (h *Handler) Register(c *gin.Context) {
	var in service.RegisterInput
	if !h.bind(c, &in) {
		return
	}
	res, err := h.Svc.Register(c.Request.Context(), in, c.ClientIP(), c.Request.UserAgent(), c.GetHeader("X-Device-ID"))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, res)
}

// Login handles POST /auth/login.
func (h *Handler) Login(c *gin.Context) {
	var in loginRequest
	if !h.bind(c, &in) {
		return
	}
	res, err := h.Svc.Login(c.Request.Context(), in.Identifier, in.Password, in.TOTPCode,
		c.ClientIP(), c.Request.UserAgent(), in.DeviceID, in.CaptchaTicket)
	if err != nil {
		if errors.Is(err, service.ErrCaptchaRequired) {
			httpx.FailWithDetails(c, httpx.CodeCaptchaRequired, "captcha required",
				gin.H{"captcha_required": true, "threshold": 5})
			return
		}
		h.err(c, err)
		return
	}
	httpx.OK(c, res)
}

// Refresh rotates the refresh token.
func (h *Handler) Refresh(c *gin.Context) {
	var in struct {
		RefreshToken string `json:"refresh_token" binding:"required"`
	}
	if !h.bind(c, &in) {
		return
	}
	res, err := h.Svc.Refresh(c.Request.Context(), in.RefreshToken, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, res)
}

// Logout revokes the current session (or all of them).
func (h *Handler) Logout(c *gin.Context) {
	id := me(c)
	all := queryBool(c, "all")
	if err := h.Svc.Logout(c.Request.Context(), id.UserID, id.TokenID, all); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"logged_out": true})
}

// Sessions lists active devices.
func (h *Handler) Sessions(c *gin.Context) {
	id := me(c)
	rows, err := h.Svc.Sessions(c.Request.Context(), id.UserID, id.TokenID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// RevokeSession signs out one device.
func (h *Handler) RevokeSession(c *gin.Context) {
	sid, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.RevokeSession(c.Request.Context(), me(c).UserID, sid); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"revoked": true})
}

// ChangePassword rotates the password and keeps the current session.
func (h *Handler) ChangePassword(c *gin.Context) {
	var in struct {
		OldPassword string `json:"old_password" binding:"required"`
		NewPassword string `json:"new_password" binding:"required"`
	}
	if !h.bind(c, &in) {
		return
	}
	id := me(c)
	if err := h.Svc.ChangePassword(c.Request.Context(), id.UserID, in.OldPassword, in.NewPassword, id.TokenID); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"changed": true})
}

// SetupTOTP returns the otpauth URI and secret for enrolment.
func (h *Handler) SetupTOTP(c *gin.Context) {
	secret, uri, err := h.Svc.SetupTOTP(c.Request.Context(), me(c).UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"secret": secret, "otpauth_url": uri})
}

// EnableTOTP confirms enrolment and returns recovery codes once.
func (h *Handler) EnableTOTP(c *gin.Context) {
	var in struct {
		Code string `json:"code" binding:"required"`
	}
	if !h.bind(c, &in) {
		return
	}
	codes, err := h.Svc.EnableTOTP(c.Request.Context(), me(c).UserID, in.Code)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"enabled": true, "recovery_codes": codes})
}

// DisableTOTP turns 2FA off after password + code verification.
func (h *Handler) DisableTOTP(c *gin.Context) {
	var in struct {
		Code     string `json:"code" binding:"required"`
		Password string `json:"password" binding:"required"`
	}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.DisableTOTP(c.Request.Context(), me(c).UserID, in.Code, in.Password); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"enabled": false})
}

// AuthConfig handles GET /auth/config, telling the web client which sign-up
// fields are required on this instance.
func (h *Handler) AuthConfig(c *gin.Context) {
	httpx.OK(c, h.Svc.AuthConfig(c.Request.Context()))
}

// SendVerificationCode handles POST /verification/send.
func (h *Handler) SendVerificationCode(c *gin.Context) {
	var in struct {
		Channel string `json:"channel" binding:"required"`
		Target  string `json:"target" binding:"required"`
		Purpose string `json:"purpose" binding:"required"`
		Captcha string `json:"captcha_ticket"`
	}
	if !h.bind(c, &in) {
		return
	}
	ctx := c.Request.Context()
	// Anonymous sends must present a captcha ticket whenever one is required.
	if me(c).UserID == 0 {
		if err := h.Svc.RequireCaptcha(ctx, in.Captcha, c.ClientIP()); err != nil {
			h.err(c, err)
			return
		}
	}
	devCode, err := h.Svc.SendCode(ctx, in.Channel, in.Target, in.Purpose, c.ClientIP())
	if err != nil {
		h.err(c, err)
		return
	}
	out := gin.H{"sent": true, "expires_in": 300}
	if devCode != "" {
		// Development instances without a mail provider echo the code so the
		// flow stays testable. Never populated in production.
		out["dev_code"] = devCode
	}
	httpx.OK(c, out)
}

// VerifyCode consumes a code for a non-session action (e.g. email change).
func (h *Handler) VerifyCode(c *gin.Context) {
	var in struct {
		Channel string `json:"channel" binding:"required"`
		Target  string `json:"target" binding:"required"`
		Purpose string `json:"purpose" binding:"required"`
		Code    string `json:"code" binding:"required"`
	}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.ConsumeCode(c.Request.Context(), in.Channel, in.Target, in.Purpose, in.Code); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"verified": true})
}

// NewCaptcha issues a captcha challenge.
func (h *Handler) NewCaptcha(c *gin.Context) {
	kind := c.DefaultQuery("kind", "slider")
	ch, err := h.Svc.NewChallenge(c.Request.Context(), kind, c.ClientIP())
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, ch)
}

// SolveCaptcha checks the answer and returns a one-shot ticket.
func (h *Handler) SolveCaptcha(c *gin.Context) {
	var in struct {
		ChallengeID string `json:"challenge_id" binding:"required"`
		Answer      string `json:"answer" binding:"required"`
	}
	if !h.bind(c, &in) {
		return
	}
	ticket, err := h.Svc.SolveChallenge(c.Request.Context(), in.ChallengeID, in.Answer, c.ClientIP())
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"ticket": ticket, "expires_in": 300})
}

// OAuthProviders lists configured social logins.
func (h *Handler) OAuthProviders(c *gin.Context) {
	httpx.OK(c, h.Svc.OAuthProviders(c.Request.Context()))
}

// OAuthStart redirects to the provider.
func (h *Handler) OAuthStart(c *gin.Context) {
	url, err := h.Svc.StartOAuth(c.Request.Context(), c.Param("provider"), c.Query("redirect"))
	if err != nil {
		h.err(c, err)
		return
	}
	c.Redirect(http.StatusFound, url)
}

// OAuthCallback completes the flow and redirects back to the SPA.
func (h *Handler) OAuthCallback(c *gin.Context) {
	if e := c.Query("error"); e != "" {
		c.Redirect(http.StatusFound, "/login?oauth_error="+e)
		return
	}
	res, err := h.Svc.CompleteOAuth(c.Request.Context(), c.Param("provider"),
		c.Query("code"), c.Query("state"), c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		c.Redirect(http.StatusFound, "/login?oauth_error=1")
		return
	}
	// The SPA picks up the tokens from the fragment and stores them in memory.
	c.Redirect(http.StatusFound, res.RedirectTo+"#access_token="+res.Tokens.AccessToken+
		"&refresh_token="+res.Tokens.RefreshToken)
}

// BindOAuth links a provider to the signed-in account.
func (h *Handler) BindOAuth(c *gin.Context) {
	if err := h.Svc.BindOAuth(c.Request.Context(), me(c).UserID, c.Param("provider"),
		c.Query("code"), c.Query("state")); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"bound": true})
}

// UnbindOAuth removes a link.
func (h *Handler) UnbindOAuth(c *gin.Context) {
	if err := h.Svc.UnbindOAuth(c.Request.Context(), me(c).UserID, c.Param("provider")); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"bound": false})
}

// OAuthAccounts lists links.
func (h *Handler) OAuthAccounts(c *gin.Context) {
	rows, err := h.Svc.OAuthAccounts(c.Request.Context(), me(c).UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// UsernameAvailability handles GET /auth/available.
func (h *Handler) UsernameAvailability(c *gin.Context) {
	name := c.Query("username")
	ok, reason := h.Svc.UsernameAvailability(c.Request.Context(), name)
	httpx.OK(c, gin.H{"username": name, "available": ok, "reason": reason})
}
