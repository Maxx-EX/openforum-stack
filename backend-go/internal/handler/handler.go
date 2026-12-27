// Package handler maps HTTP onto the service layer. Handlers stay thin: bind,
// authorise, call one service method, shape the response.
package handler

import (
	"errors"
	"github.com/rs/zerolog/log"
	"io"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/config"
	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/middleware"
	"github.com/openforum/openforum/backend-go/internal/service"
)

// Handler carries shared dependencies.
type Handler struct {
	Svc *service.Service
	Cfg *config.Config
}

// New builds the handler set.
func New(svc *service.Service, cfg *config.Config) *Handler {
	return &Handler{Svc: svc, Cfg: cfg}
}

// channelGate reports whether err is the follower gate on channel creation.
func channelGate(err error) bool {
	var gate *service.ChannelGateError
	return errors.As(err, &gate)
}

// err maps service errors onto the shared envelope.
func (h *Handler) err(c *gin.Context, err error) {
	var v service.ErrValidation
	switch {
	case err == nil:
		return
	case errors.Is(err, service.ErrNotFound):
		httpx.Fail(c, httpx.CodeNotFound, "resource not found")
	case channelGate(err):
		var gate *service.ChannelGateError
		errors.As(err, &gate)
		httpx.FailWithDetails(c, httpx.CodeForbidden, gate.Error(), gin.H{
			"gate": "channel_followers", "required_followers": gate.Required, "followers": gate.Followers,
		})
	case errors.Is(err, service.ErrForbidden):
		httpx.Fail(c, httpx.CodeForbidden, err.Error())
	case errors.Is(err, service.ErrUsernameTaken):
		httpx.Fail(c, httpx.CodeAlreadyExists, "username is already taken")
	case errors.Is(err, service.ErrEmailTaken):
		httpx.Fail(c, httpx.CodeAlreadyExists, "email is already registered")
	case errors.Is(err, service.ErrPhoneTaken):
		httpx.Fail(c, httpx.CodeAlreadyExists, "phone number is already registered")
	case errors.Is(err, service.ErrConflict):
		httpx.Fail(c, httpx.CodeConflict, err.Error())
	case errors.Is(err, service.ErrNotConfigured):
		httpx.Fail(c, httpx.CodeNotConfigured, err.Error())
	case errors.Is(err, service.ErrRateLimited):
		c.Header("Retry-After", "600")
		httpx.Fail(c, httpx.CodeRateLimited, "too many attempts, please slow down")
	case errors.Is(err, service.ErrUpstream):
		httpx.Fail(c, httpx.CodeUnavailable, "an upstream service is unavailable, try again later")
	case errors.As(err, &v):
		httpx.Fail(c, httpx.CodeValidation, v.Msg)
	case errors.Is(err, service.ErrTOTPRequired):
		httpx.Fail(c, httpx.CodeTOTPRequired, "two factor code required")
	default:
		// Never echo internal errors: they leak table names, file paths and
		// driver messages. The request id ties the response to the log line.
		log.Error().Err(err).Str("request_id", httpx.RequestID(c)).
			Str("path", c.Request.URL.Path).Msg("unhandled error")
		httpx.Fail(c, httpx.CodeInternal, "internal server error")
	}
}

// bind decodes JSON with a clear validation error.
func (h *Handler) bind(c *gin.Context, dst interface{}) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		httpx.Fail(c, httpx.CodeValidation, "invalid request body: "+err.Error())
		return false
	}
	return true
}

// pathParam returns any named string parameter.
func pathParam(c *gin.Context, name string) string { return c.Param(name) }

func id(c *gin.Context, name string) (uint64, bool) {
	v, ok := middleware.ParseUintParam(c, name)
	if !ok {
		httpx.Fail(c, httpx.CodeValidation, "invalid "+name)
	}
	return v, ok
}

func me(c *gin.Context) middleware.Identity { return middleware.IdentityFrom(c) }

func paging(c *gin.Context) (int, int) {
	page, size, _ := httpx.Pagination(c, 20, 100)
	return page, size
}

func readUpload(c *gin.Context, limit int64) (io.Reader, int64, string, bool) {
	fh, err := c.FormFile("file")
	if err != nil {
		httpx.Fail(c, httpx.CodeValidation, "file field is required")
		return nil, 0, "", false
	}
	if fh.Size > limit {
		httpx.Fail(c, httpx.CodePayloadTooLarge, "file too large")
		return nil, 0, "", false
	}
	f, err := fh.Open()
	if err != nil {
		httpx.Fail(c, httpx.CodeInternal, "cannot read upload")
		return nil, 0, "", false
	}
	return f, fh.Size, fh.Header.Get("Content-Type"), true
}

// readBody reads a raw request body with a hard limit.
func readBody(c *gin.Context, limit int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(c.Request.Body, limit))
}

func queryBool(c *gin.Context, key string) bool {
	v := strings.ToLower(c.Query(key))
	return v == "1" || v == "true" || v == "yes"
}

func queryInt(c *gin.Context, key string, def int) int {
	n, err := strconv.Atoi(c.Query(key))
	if err != nil {
		return def
	}
	return n
}

func queryUint(c *gin.Context, key string) uint64 {
	n, err := strconv.ParseUint(c.Query(key), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// isAdmin reports staff-level access for moderation shortcuts.
func isAdmin(c *gin.Context) bool {
	id := me(c)
	return middleware.RoleRank(id.Role) >= middleware.RoleRank("moderator")
}

var _ = io.Discard
