// Package middleware contains the HTTP middleware chain: correlation ids,
// logging, recovery, security headers, CORS, body limits, rate limiting, CSRF,
// authentication, RBAC, module gating, idempotency and auditing.
package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"golang.org/x/time/rate"

	"github.com/openforum/openforum/backend-go/internal/config"
	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/store"
)

// RequestID injects a correlation id used by logs, responses and audit rows.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		rid := c.GetHeader("X-Request-ID")
		if rid == "" || len(rid) > 64 {
			rid = uuid.NewString()
		}
		c.Set("request_id", rid)
		c.Header("X-Request-ID", rid)
		c.Next()
	}
}

// Logger emits one structured line per request.
func Logger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		ev := log.Info()
		if c.Writer.Status() >= 500 {
			ev = log.Error()
		} else if c.Writer.Status() >= 400 {
			ev = log.Warn()
		}
		ev.Str("request_id", httpx.RequestID(c)).
			Str("method", c.Request.Method).
			Str("path", c.Request.URL.Path).
			Int("status", c.Writer.Status()).
			Dur("latency", time.Since(start)).
			Str("ip", c.ClientIP()).
			Msg("http")
	}
}

// Recover converts panics into 500 responses without leaking stack traces.
func Recover() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				log.Error().Interface("panic", r).Str("path", c.Request.URL.Path).
					Str("request_id", httpx.RequestID(c)).Msg("panic recovered")
				httpx.Fail(c, httpx.CodeInternal, "internal server error")
			}
		}()
		c.Next()
	}
}

// SecurityHeaders applies the hardening headers from the spec.
func SecurityHeaders(isDev bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "geolocation=(self), microphone=(), camera=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-site")
		h.Set("X-Permitted-Cross-Domain-Policies", "none")
		h.Set("X-DNS-Prefetch-Control", "off")
		if !isDev {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
			h.Set("Cache-Control", "no-store")
		} else {
			h.Set("Content-Security-Policy",
				"default-src 'self'; img-src 'self' data: blob: https:; media-src 'self' blob: https:; "+
					"script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; connect-src 'self' ws: wss:; "+
					"frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		}
		c.Next()
	}
}

// CORS applies an explicit allow-list. Requests from unknown origins are
// rejected instead of echoed back.
func CORS(allowed []string) gin.HandlerFunc {
	set := map[string]bool{}
	for _, o := range allowed {
		set[strings.TrimRight(o, "/")] = true
	}
	return func(c *gin.Context) {
		origin := strings.TrimRight(c.GetHeader("Origin"), "/")
		if origin == "" {
			c.Next()
			return
		}
		if !set[origin] {
			if c.Request.Method == http.MethodOptions {
				httpx.Fail(c, httpx.CodeForbidden, "origin not allowed")
				return
			}
			c.Next()
			return
		}
		h := c.Writer.Header()
		h.Set("Access-Control-Allow-Origin", origin)
		h.Set("Vary", "Origin")
		h.Set("Access-Control-Allow-Credentials", "true")
		h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-CSRF-Token, Idempotency-Key, X-Request-ID, X-Device-ID")
		h.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
		h.Set("Access-Control-Max-Age", "600")
		if c.Request.Method == http.MethodOptions {
			c.Status(http.StatusNoContent)
			c.Abort()
			return
		}
		c.Next()
	}
}

// BodyLimit rejects oversized bodies early.
func BodyLimit(max int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, max)
		}
		c.Next()
	}
}

// RateLimit applies a token bucket per client IP. When Redis is available the
// counter is shared across nodes; otherwise a local limiter is used.
func RateLimit(cache store.Cache, rps float64, burst int) gin.HandlerFunc {
	if burst <= 0 {
		burst = 1
	}
	var mu sync.Mutex
	local := map[string]*rate.Limiter{}

	return func(c *gin.Context) {
		// Expensive auth endpoints get a tighter budget, enforced in-handler.
		key := "rl:" + c.ClientIP()
		if rps > 0 {
			window := time.Second
			n, err := cache.Incr(c.Request.Context(), fmt.Sprintf("%s:%d", key, time.Now().Unix()), window*2)
			if err == nil {
				if n > int64(rps)+int64(burst) {
					c.Header("Retry-After", "1")
					httpx.Fail(c, httpx.CodeRateLimited, "too many requests")
					return
				}
				c.Next()
				return
			}
		}
		mu.Lock()
		lim, ok := local[c.ClientIP()]
		if !ok {
			lim = rate.NewLimiter(rate.Limit(rps), burst)
			local[c.ClientIP()] = lim
			if len(local) > 10000 {
				local = map[string]*rate.Limiter{}
			}
		}
		mu.Unlock()
		if !lim.Allow() {
			c.Header("Retry-After", "1")
			httpx.Fail(c, httpx.CodeRateLimited, "too many requests")
			return
		}
		c.Next()
	}
}

// CSRF implements the double-submit cookie pattern for cookie-authenticated
// browser requests. Bearer-token requests are exempt (they are not ambient).
func CSRF(enabled bool) gin.HandlerFunc {
	safe := map[string]bool{"GET": true, "HEAD": true, "OPTIONS": true}
	return func(c *gin.Context) {
		if !enabled || safe[c.Request.Method] {
			c.Next()
			return
		}
		if httpx.Bearer(c) != "" {
			c.Next()
			return
		}
		cookie, err := c.Cookie("of_csrf")
		header := c.GetHeader("X-CSRF-Token")
		if err != nil || cookie == "" || header == "" || cookie != header {
			httpx.Fail(c, httpx.CodeForbidden, "csrf token missing or invalid")
			return
		}
		c.Next()
	}
}

// Idempotency replays the stored response for repeated mutating requests that
// carry the same Idempotency-Key.
func Idempotency(s *store.Store) gin.HandlerFunc {
	safe := map[string]bool{"GET": true, "HEAD": true, "OPTIONS": true}
	return func(c *gin.Context) {
		if safe[c.Request.Method] {
			c.Next()
			return
		}
		key := c.GetHeader("Idempotency-Key")
		if key == "" || len(key) > 120 {
			c.Next()
			return
		}
		userID, _ := c.Get(CtxUserID)
		uid, _ := userID.(uint64)
		cacheKey := fmt.Sprintf("idem:%d:%s", uid, key)
		if v, ok := s.Cache.Get(c.Request.Context(), cacheKey); ok {
			var stored idemRecord
			if json.Unmarshal([]byte(v), &stored) == nil {
				c.Header("Idempotent-Replay", "true")
				c.Data(stored.Status, "application/json", []byte(stored.Body))
				c.Abort()
				return
			}
		}
		buf := &bytes.Buffer{}
		c.Writer = &recordingWriter{ResponseWriter: c.Writer, buf: buf}
		c.Next()
		rec := idemRecord{Status: c.Writer.Status(), Body: buf.String()}
		if b, err := json.Marshal(rec); err == nil {
			_ = s.Cache.Set(c.Request.Context(), cacheKey, string(b), 24*time.Hour)
		}
	}
}

type idemRecord struct {
	Status int    `json:"status"`
	Body   string `json:"body"`
}

type recordingWriter struct {
	gin.ResponseWriter
	buf *bytes.Buffer
}

func (w *recordingWriter) Write(b []byte) (int, error) {
	w.buf.Write(b)
	return w.ResponseWriter.Write(b)
}

// Fingerprint hashes a request body for idempotency conflict detection.
func Fingerprint(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// ReadBody reads and restores the request body.
func ReadBody(c *gin.Context, limit int64) ([]byte, error) {
	if c.Request.Body == nil {
		return nil, nil
	}
	b, err := io.ReadAll(io.LimitReader(c.Request.Body, limit))
	if err != nil {
		return nil, err
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(b))
	return b, nil
}

// ModuleGate rejects requests to a disabled module with a clear error.
// ModuleGate rejects requests for a feature that this edition does not ship.
// The check is evaluated per request so an operator toggling modules (or a
// reload of the edition manifest) takes effect without a restart.
func ModuleGate(cfg *config.Config, module string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !cfg.ModuleEnabled(module) {
			httpx.Fail(c, httpx.CodeModuleDisabled,
				fmt.Sprintf("module %q is not enabled in this edition", module))
			return
		}
		c.Next()
	}
}

// RequirePermissionAuthorizer is implemented by the RBAC service.
type RequirePermissionAuthorizer interface {
	HasPermission(userID uint64, role, permission string) bool
}

// RequirePermission enforces a named capability, honouring the built-in role
// matrix and any custom role grants.
// scopeAllows mirrors service.ScopeAllows without importing service (which
// imports middleware).
func scopeAllows(scopes []string, permission string) bool {
	for _, sc := range scopes {
		if sc == "*" || sc == permission {
			return true
		}
		if len(sc) > 2 && sc[len(sc)-2:] == ".*" && len(permission) >= len(sc)-1 && permission[:len(sc)-1] == sc[:len(sc)-1] {
			return true
		}
	}
	return false
}

func RequirePermission(authz RequirePermissionAuthorizer, permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := IdentityFrom(c)
		if id.UserID == 0 {
			httpx.Fail(c, httpx.CodeUnauthorized, "authentication required")
			return
		}
		// API keys never exceed the account's own permissions, and they always
		// need an explicit scope for gated endpoints.
		if id.APIKeyID != 0 && !scopeAllows(id.Scopes, permission) {
			httpx.Fail(c, httpx.CodeForbidden, "api key scope does not allow: "+permission)
			return
		}
		if !authz.HasPermission(id.UserID, id.Role, permission) {
			httpx.Fail(c, httpx.CodeForbidden, "permission denied: "+permission)
			return
		}
		c.Next()
	}
}

// RequireRole gates on the minimum role rank.
func RequireRole(min string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := IdentityFrom(c)
		if id.UserID == 0 {
			httpx.Fail(c, httpx.CodeUnauthorized, "authentication required")
			return
		}
		if id.APIKeyID != 0 {
			// Staff gates stay interactive-only: a stolen token must not be able
			// to reach the admin panel.
			httpx.Fail(c, httpx.CodeForbidden, "api keys cannot be used for staff actions")
			return
		}
		if RoleRank(id.Role) < RoleRank(min) {
			httpx.Fail(c, httpx.CodeForbidden, "insufficient role")
			return
		}
		c.Next()
	}
}

// RoleRank mirrors model.RoleRank without importing model here.
func RoleRank(role string) int {
	switch role {
	case "admin":
		return 10
	case "support":
		return 5
	case "verifier":
		return 4
	case "moderator":
		return 3
	case "creator":
		return 2
	case "user":
		return 1
	default:
		return 0
	}
}

// ParseUintParam reads a numeric path parameter.
// ParseUintParam parses a numeric path parameter without writing a response, so
// callers can fall back to another identifier format (e.g. a public UUID).
func ParseUintParam(c *gin.Context, name string) (uint64, bool) {
	n, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// ErrAborted is returned by handlers that already wrote a response.
var ErrAborted = errors.New("request aborted")
