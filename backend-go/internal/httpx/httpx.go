// Package httpx defines the uniform API envelope, error codes and pagination
// helpers used by every handler.
package httpx

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// Envelope is the response shape mandated by the API specification.
type Envelope struct {
	Code      int         `json:"code"`
	Message   string      `json:"message"`
	Data      interface{} `json:"data,omitempty"`
	RequestID string      `json:"request_id,omitempty"`
	Details   interface{} `json:"details,omitempty"`
}

// Business error codes. HTTP status is mapped from the first three digits.
const (
	CodeOK              = 0
	CodeBadRequest      = 40001
	CodeValidation      = 40002
	CodeCaptchaRequired = 40003
	CodeUnauthorized    = 40101
	CodeTokenExpired    = 40102
	CodeTOTPRequired    = 40103
	CodeForbidden       = 40301
	CodeModuleDisabled  = 40302
	CodeAccountLocked   = 40303
	CodeNotFound        = 40401
	CodeConflict        = 40901
	CodeAlreadyExists   = 40902
	CodePayloadTooLarge = 41301
	CodeRateLimited     = 42901
	CodeInternal        = 50001
	CodeUnavailable     = 50301
	CodeNotConfigured   = 50302
)

var codeStatus = map[int]int{
	CodeOK:              http.StatusOK,
	CodeBadRequest:      http.StatusBadRequest,
	CodeValidation:      http.StatusBadRequest,
	CodeCaptchaRequired: http.StatusBadRequest,
	CodeUnauthorized:    http.StatusUnauthorized,
	CodeTokenExpired:    http.StatusUnauthorized,
	CodeTOTPRequired:    http.StatusUnauthorized,
	CodeForbidden:       http.StatusForbidden,
	CodeModuleDisabled:  http.StatusForbidden,
	CodeAccountLocked:   http.StatusForbidden,
	CodeNotFound:        http.StatusNotFound,
	CodeConflict:        http.StatusConflict,
	CodeAlreadyExists:   http.StatusConflict,
	CodePayloadTooLarge: http.StatusRequestEntityTooLarge,
	CodeRateLimited:     http.StatusTooManyRequests,
	CodeInternal:        http.StatusInternalServerError,
	CodeUnavailable:     http.StatusServiceUnavailable,
	CodeNotConfigured:   http.StatusServiceUnavailable,
}

// StatusFor maps a business code to an HTTP status.
func StatusFor(code int) int {
	if s, ok := codeStatus[code]; ok {
		return s
	}
	if code == 0 {
		return http.StatusOK
	}
	return http.StatusBadRequest
}

// OK writes a success envelope.
func OK(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, Envelope{
		Code:      CodeOK,
		Message:   "success",
		Data:      data,
		RequestID: RequestID(c),
	})
}

// Created writes a 201 success envelope.
func Created(c *gin.Context, data interface{}) {
	c.JSON(http.StatusCreated, Envelope{
		Code:      CodeOK,
		Message:   "success",
		Data:      data,
		RequestID: RequestID(c),
	})
}

// Fail writes an error envelope and aborts the chain.
func Fail(c *gin.Context, code int, message string) {
	FailWithDetails(c, code, message, nil)
}

// FailWithDetails writes an error envelope with a details payload.
func FailWithDetails(c *gin.Context, code int, message string, details interface{}) {
	c.AbortWithStatusJSON(StatusFor(code), Envelope{
		Code:      code,
		Message:   message,
		Details:   details,
		RequestID: RequestID(c),
	})
}

// RequestID returns the request correlation id set by middleware.
func RequestID(c *gin.Context) string {
	if v, ok := c.Get("request_id"); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return c.GetHeader("X-Request-ID")
}

// Page is the standard page descriptor.
type Page struct {
	Page       int    `json:"page"`
	PageSize   int    `json:"page_size"`
	Total      int64  `json:"total,omitempty"`
	TotalPages int    `json:"total_pages,omitempty"`
	NextCursor string `json:"next_cursor,omitempty"`
	HasMore    bool   `json:"has_more"`
}

// Paged is a list response with pagination metadata.
type Paged struct {
	Items []interface{} `json:"items"`
	Page  Page          `json:"page"`
}

// ListOf wraps typed items without losing the concrete slice.
func ListOf(items interface{}, page Page) gin.H {
	return gin.H{"items": items, "page": page}
}

// Pagination parses page/page_size with sane bounds.
func Pagination(c *gin.Context, defSize, maxSize int) (page int, size int, offset int) {
	page, _ = strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	size, _ = strconv.Atoi(c.DefaultQuery("page_size", strconv.Itoa(defSize)))
	if size < 1 {
		size = defSize
	}
	if size > maxSize {
		size = maxSize
	}
	return page, size, (page - 1) * size
}

// PageMeta computes totals for a page descriptor.
func PageMeta(page, size int, total int64) Page {
	p := Page{Page: page, PageSize: size, Total: total}
	if size > 0 {
		p.TotalPages = int((total + int64(size) - 1) / int64(size))
	}
	p.HasMore = int64(page*size) < total
	return p
}

// Bearer extracts a bearer token from the Authorization header.
func Bearer(c *gin.Context) string {
	h := c.GetHeader("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// ClientIP returns the effective client address.
func ClientIP(c *gin.Context) string { return c.ClientIP() }
