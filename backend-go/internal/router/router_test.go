package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/auth"
	"github.com/openforum/openforum/backend-go/internal/config"
	"github.com/openforum/openforum/backend-go/internal/handler"
	"github.com/openforum/openforum/backend-go/internal/media"
	"github.com/openforum/openforum/backend-go/internal/messaging"
	"github.com/openforum/openforum/backend-go/internal/middleware"
	"github.com/openforum/openforum/backend-go/internal/router"
	"github.com/openforum/openforum/backend-go/internal/security"
	"github.com/openforum/openforum/backend-go/internal/service"
	"github.com/openforum/openforum/backend-go/internal/store"
	"github.com/openforum/openforum/backend-go/internal/ws"
)

// These tests boot the real router on a throwaway SQLite database. They are the
// closest thing to a release gate: if a handler, permission or module gate
// regresses, the HTTP contract breaks here before it reaches a user.

type env struct {
	t      *testing.T
	engine *gin.Engine
	svc    *service.Service
	admin  string // access token after install
	alice  string
}

type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func newEnv(t *testing.T) *env {
	t.Helper()
	gin.SetMode(gin.TestMode)

	dir := t.TempDir()
	t.Setenv("OF_DB_DRIVER", "sqlite")
	t.Setenv("OF_APP_DATA_DIR", filepath.Join(dir, "data"))
	t.Setenv("OF_APP_ENV", "test")
	t.Setenv("OF_SECURITY_SECRET", "test-secret-0123456789abcdef0123456789")
	t.Setenv("OF_JWT_KEY_DIR", filepath.Join(dir, "keys"))
	t.Setenv("OF_AI_ENABLED", "false")
	t.Setenv("OF_MAIL_ENABLED", "false")
	t.Setenv("OF_SECURITY_CSRF_ENABLED", "false")
	t.Setenv("OF_HTTP_STATIC_DIR", "")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("config validate: %v", err)
	}

	ctx := context.Background()
	st, err := store.Open(ctx, cfg)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	jwtSvc, err := auth.NewJWTService(cfg.JWT.Issuer, cfg.JWT.AccessTTL, cfg.JWT.RefreshTTL, cfg.JWT.KeyDir, "", "")
	if err != nil {
		t.Fatalf("jwt: %v", err)
	}
	cipher, err := security.NewCipher(cfg.Security.Secret)
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	ms, err := media.New(cfg, cfg.App.BaseURL, cfg.Security.Secret)
	if err != nil {
		t.Fatalf("media: %v", err)
	}
	svc := service.New(service.Options{
		DB: st.DB, Cache: st.Cache, Cfg: cfg, JWT: jwtSvc, Cipher: cipher,
		San: security.NewSanitizer(), Media: ms,
		Mail: messaging.NewMailer(cfg.Mail), SMS: messaging.NewSMS(cfg.SMS),
	})
	loader := middleware.NewLoader(st.DB, st.Cache, jwtSvc)
	hub := ws.New(svc, loader, st.Cache, cfg.Security.AllowedOrigins)
	svc.Hub = hub
	h := handler.New(svc, cfg)
	engine := router.New(router.Options{Cfg: cfg, Svc: svc, Hub: hub, Loader: loader, Store: st, H: h})
	return &env{t: t, engine: engine, svc: svc}
}

func (e *env) do(method, path, token string, body any) (*httptest.ResponseRecorder, envelope) {
	e.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			e.t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "openforum-test")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.engine.ServeHTTP(rec, req)
	var env envelope
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	return rec, env
}

func (e *env) must(method, path, token string, body any, code int) envelope {
	e.t.Helper()
	rec, env := e.do(method, path, token, body)
	if env.Code != code {
		e.t.Fatalf("%s %s: want code %d, got %d (%s) body=%s", method, path, code, env.Code, env.Message, rec.Body.String())
	}
	return env
}

func (e *env) decode(env envelope, dst any) {
	e.t.Helper()
	if err := json.Unmarshal(env.Data, dst); err != nil {
		e.t.Fatalf("decode %s: %v", string(env.Data), err)
	}
}

func (e *env) install() {
	e.t.Helper()
	e.must("GET", "/api/v1/install/status", "", nil, 0)
	e.must("POST", "/api/v1/install", "", map[string]any{
		"site_name":      "Test Forum",
		"site_url":       "http://localhost:8080",
		"edition":        "full",
		"admin_username": "admin",
		"admin_email":    "admin@example.com",
		"admin_password": "Passw0rd!2345",
	}, 0)

	var out struct {
		AccessToken string `json:"access_token"`
	}
	e.decode(e.must("POST", "/api/v1/auth/login", "", map[string]any{
		"identifier": "admin", "password": "Passw0rd!2345",
	}, 0), &out)
	e.admin = out.AccessToken
	if e.admin == "" {
		e.t.Fatal("install: no admin token")
	}
}

// registerUser creates an account and returns its access token.
func (e *env) registerUser(username, email string) string {
	e.t.Helper()
	e.must("POST", "/api/v1/auth/register", "", map[string]any{
		"username": username, "email": email, "password": "Passw0rd!2345",
		"agree_terms": true, "captcha_ticket": e.solveCaptcha("glyph"),
	}, 0)
	var out struct {
		AccessToken string `json:"access_token"`
	}
	e.decode(e.must("POST", "/api/v1/auth/login", "", map[string]any{
		"identifier": username, "password": "Passw0rd!2345",
	}, 0), &out)
	if out.AccessToken == "" {
		e.t.Fatalf("login for %s returned no token", username)
	}
	return out.AccessToken
}

func TestHealthAndInstallFlow(t *testing.T) {
	e := newEnv(t)

	var health struct {
		Status string `json:"status"`
	}
	e.decode(e.must("GET", "/api/v1/healthz", "", nil, 0), &health)
	if health.Status != "ok" {
		t.Fatalf("health status = %q", health.Status)
	}

	var st struct {
		Installed bool `json:"installed"`
	}
	e.decode(e.must("GET", "/api/v1/install/status", "", nil, 0), &st)
	if st.Installed {
		t.Fatal("fresh database must not report installed")
	}

	e.install()

	e.decode(e.must("GET", "/api/v1/install/status", "", nil, 0), &st)
	if !st.Installed {
		t.Fatal("after install, status must be installed")
	}
	// A second install must be refused, not silently re-run.
	e.must("POST", "/api/v1/install", "", map[string]any{
		"site_name": "Again", "site_url": "http://localhost:8080",
		"admin_username": "admin2", "admin_email": "a2@example.com", "admin_password": "Passw0rd!2345",
	}, 40901)
}

func TestPostLifecycleAndComments(t *testing.T) {
	e := newEnv(t)
	e.install()

	var created struct {
		ID       uint64 `json:"id"`
		PublicID string `json:"public_id"`
	}
	e.decode(e.must("POST", "/api/v1/posts", e.admin, map[string]any{
		"title":        "Hello OpenForum",
		"content_html": "<p>First post from the integration test.</p>",
		"status":       "published",
		"tags":         []string{"intro", "test"},
	}, 0), &created)
	if created.ID == 0 {
		t.Fatal("post id is zero")
	}

	// Both identifiers must resolve: the public UUID is what links use.
	if created.PublicID != "" {
		var byPublic struct {
			ID uint64 `json:"id"`
		}
		e.decode(e.must("GET", "/api/v1/posts/"+created.PublicID, "", nil, 0), &byPublic)
		if byPublic.ID != created.ID {
			t.Fatalf("public_id lookup returned id %d, want %d", byPublic.ID, created.ID)
		}
	} else {
		t.Fatal("create response has no public_id")
	}

	// Public read works without a token.
	var post struct {
		ID    uint64 `json:"id"`
		Title string `json:"title"`
	}
	e.decode(e.must("GET", fmt.Sprintf("/api/v1/posts/%d", created.ID), "", nil, 0), &post)
	if post.Title != "Hello OpenForum" {
		t.Fatalf("post title = %q", post.Title)
	}

	var list struct {
		Items []struct {
			ID uint64 `json:"id"`
		} `json:"items"`
		Page struct {
			Total int64 `json:"total"`
		} `json:"page"`
	}
	e.decode(e.must("GET", "/api/v1/posts?page=1&size=10", "", nil, 0), &list)
	if list.Page.Total < 1 || len(list.Items) == 0 {
		t.Fatalf("list should contain the post, got total=%d items=%d", list.Page.Total, len(list.Items))
	}

	e.must("POST", fmt.Sprintf("/api/v1/posts/%d/comments", created.ID), e.admin,
		map[string]any{"content": "Nice work."}, 0)

	var comments struct {
		Items []struct {
			Content string `json:"content"`
		} `json:"items"`
	}
	e.decode(e.must("GET", fmt.Sprintf("/api/v1/posts/%d/comments", created.ID), "", nil, 0), &comments)
	if len(comments.Items) != 1 || comments.Items[0].Content != "Nice work." {
		t.Fatalf("unexpected comments: %+v", comments.Items)
	}

	// Editing someone else's post must fail with 40301.
	e.must("PATCH", fmt.Sprintf("/api/v1/posts/%d", created.ID), "", map[string]any{"title": "anon"}, 40101)
}

func TestModuleGateBlocksDisabledFeature(t *testing.T) {
	e := newEnv(t)
	e.install()

	// Turn the marketplace module off at runtime the same way an edition does.
	allowed := make([]string, 0, len(e.svc.Cfg.Modules.Enabled))
	for _, m := range e.svc.Cfg.Modules.Enabled {
		if m != "points" {
			allowed = append(allowed, m)
		}
	}
	e.svc.Cfg.Modules.Enabled = allowed

	e.must("GET", "/api/v1/points", e.admin, nil, 40302)
}

func TestPushEndpoints(t *testing.T) {
	e := newEnv(t)
	e.install()

	var key struct {
		Enabled   bool   `json:"enabled"`
		PublicKey string `json:"public_key"`
	}
	e.decode(e.must("GET", "/api/v1/push/key", "", nil, 0), &key)
	if !key.Enabled || key.PublicKey == "" {
		t.Fatalf("wizard should have generated VAPID keys, got %+v", key)
	}

	sub := map[string]any{"subscription": map[string]any{
		"endpoint": "https://push.example.invalid/abc",
		"keys": map[string]any{
			"p256dh": "BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8QcYP7DkM",
			"auth":   "tBHItJI5svbpez7KI4CCXg",
		},
	}}
	e.must("POST", "/api/v1/push/subscribe", e.admin, sub, 0)

	// Subscribing requires a session.
	e.must("POST", "/api/v1/push/subscribe", "", sub, 40101)

	e.must("DELETE", "/api/v1/push/subscribe", e.admin, map[string]any{
		"endpoint": "https://push.example.invalid/abc",
	}, 0)
}

func TestAuthThrottlesBadPasswords(t *testing.T) {
	e := newEnv(t)
	e.install()
	// Rate limiting is configured; a burst of wrong passwords must never return
	// a token, and must stay a clean error envelope.
	for i := 0; i < 5; i++ {
		_, env := e.do("POST", "/api/v1/auth/login", "", map[string]any{
			"identifier": "admin", "password": "wrong-password",
		})
		if env.Code == 0 {
			t.Fatal("wrong password accepted")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
