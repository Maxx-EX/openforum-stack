// Package router wires every HTTP route in one place so the authorisation
// matrix can be audited by reading a single file.
package router

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/config"
	"github.com/openforum/openforum/backend-go/internal/handler"
	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/middleware"
	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/service"
	"github.com/openforum/openforum/backend-go/internal/store"
	"github.com/openforum/openforum/backend-go/internal/ws"
)

// Options carries everything the router needs.
type Options struct {
	Cfg    *config.Config
	Svc    *service.Service
	Hub    *ws.Hub
	Loader *middleware.Loader
	Store  *store.Store
	H      *handler.Handler
}

// New builds the gin engine.
func New(o Options) *gin.Engine {
	cfg := o.Cfg
	if cfg.IsDev() {
		gin.SetMode(gin.DebugMode)
	} else {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	r.RemoveExtraSlash = true
	r.RedirectTrailingSlash = false
	_ = r.SetTrustedProxies(cfg.HTTP.TrustedProxies)

	r.Use(middleware.RequestID(), middleware.Recover(), middleware.Logger(),
		middleware.SecurityHeaders(cfg.IsDev()), middleware.CORS(cfg.Security.AllowedOrigins),
		middleware.BodyLimit(cfg.HTTP.MaxBodyBytes), middleware.CSRF(cfg.Security.CSRFEnabled))

	h := o.H
	auth := o.Loader.Auth()
	optional := o.Loader.Optional()
	can := func(p string) gin.HandlerFunc { return middleware.RequirePermission(o.Svc, p) }
	staff := middleware.RequireRole(model.RoleModerator)
	admin := middleware.RequireRole(model.RoleAdmin)
	api := r.Group("/api/v1")
	// X-API-Key is accepted anywhere a bearer token is; scoped checks happen
	// in RequirePermission, staff gates stay interactive-only.
	api.Use(o.Loader.APIKeyAuth())

	// ---- public -----------------------------------------------------------
	api.GET("/healthz", h.Health)
	api.GET("/settings", h.PublicSettings)
	api.GET("/modules", h.Modules)

	// Installer is only open until the lock file exists.
	api.GET("/install/status", h.InstallStatus)
	api.POST("/install", h.InstallRun)

	api.GET("/push/key", h.PushKey)

	api.GET("/oauth/providers", h.OAuthProviders)
	api.GET("/oauth/:provider/start", h.OAuthStart)
	api.GET("/oauth/:provider/callback", h.OAuthCallback)
	api.POST("/webhooks/stripe", h.StripeWebhook)

	// Authentication endpoints are rate limited per IP.
	authGroup := api.Group("/auth", middleware.RateLimit(o.Svc.Cache, cfg.Security.RateLimitRPS, cfg.Security.RateLimitBurst))
	{
		authed := authGroup.Group("", auth)
		authed.POST("/logout", h.Logout)
		authed.GET("/sessions", h.Sessions)
		authed.DELETE("/sessions/:id", h.RevokeSession)
		authed.POST("/password", h.ChangePassword)
		authed.POST("/totp/setup", h.SetupTOTP)
		authed.POST("/totp/enable", h.EnableTOTP)
		authed.POST("/totp/disable", h.DisableTOTP)
		authed.GET("/oauth/accounts", h.OAuthAccounts)
		authed.POST("/oauth/:provider/bind", h.BindOAuth)
		authed.DELETE("/oauth/:provider", h.UnbindOAuth)

		authGroup.POST("/register", h.Register)
		authGroup.POST("/login", h.Login)
		authGroup.POST("/refresh", h.Refresh)
	}
	api.GET("/auth/config", h.AuthConfig)
	api.POST("/verification/send", middleware.RateLimit(o.Svc.Cache, 2, 10), h.SendVerificationCode)
	api.GET("/auth/available", middleware.RateLimit(o.Svc.Cache, 10, 30), h.UsernameAvailability)
	api.POST("/verification/verify", h.VerifyCode)
	api.GET("/captcha", h.NewCaptcha)
	api.POST("/captcha/solve", h.SolveCaptcha)

	// ---- content (optional auth so likes/follows render for guests) -------
	content := api.Group("", optional)
	{
		content.GET("/categories", h.ListCategories)
		content.GET("/tags/trending", h.TrendingTags)
		content.GET("/posts", h.ListPosts)
		content.GET("/posts/:id", h.PostDetail)
		content.GET("/posts/:id/comments", h.ListComments)
		content.GET("/posts/:id/related", h.RelatedPosts)
		content.GET("/feed", h.Feed)
		content.GET("/search", h.Search)
		content.GET("/search/suggest", h.SearchSuggest)
		content.GET("/users/suggested", h.SuggestedUsers)
		content.GET("/users/:id", h.Profile)
		content.GET("/users/:id/followers", h.FollowList)
		content.GET("/users/:id/following", h.FollowList)
		content.GET("/channels", middleware.ModuleGate(cfg, "channels"), h.ListChannels)
		content.GET("/channels/:id", middleware.ModuleGate(cfg, "channels"), h.ChannelDetail)
		content.GET("/videos", middleware.ModuleGate(cfg, "video"), h.ListVideos)
		content.GET("/videos/:id", middleware.ModuleGate(cfg, "video"), h.VideoDetail)
		content.GET("/live", middleware.ModuleGate(cfg, "live"), h.ListLive)
		content.GET("/live/:id", middleware.ModuleGate(cfg, "live"), h.LiveDetail)
		content.GET("/live/:id/messages", middleware.ModuleGate(cfg, "live"), h.LiveMessages)
		content.GET("/collections", h.ListCollections)
		content.GET("/collections/:id", h.CollectionDetail)
		content.GET("/collections/:id/feed.xml", h.CollectionFeed)
		content.GET("/plans", h.Plans)
		content.GET("/certification/types", middleware.ModuleGate(cfg, "certification"), h.CertificationCatalog)
		// Marketplace catalogue is public; buying needs a session (below).
		content.GET("/marketplace/listings", middleware.ModuleGate(cfg, "marketplace"), h.ListListings)
		content.GET("/marketplace/listings/:id", middleware.ModuleGate(cfg, "marketplace"), h.ListingDetail)
	}
	r.GET("/hls/:id/*file", h.HLS)

	// ---- signed-in --------------------------------------------------------
	user := api.Group("", auth)
	{
		user.GET("/me", h.Me)
		user.GET("/me/preferences", h.MyPreferences)
		user.GET("/me/favorites", h.MyFavorites)
		user.GET("/me/drafts", h.MyDrafts)
		user.GET("/me/tag-preferences", h.TagPreferences)
		user.GET("/me/api-keys", h.ListAPIKeys)
		user.POST("/me/api-keys", h.CreateAPIKey)
		user.DELETE("/me/api-keys/:id", h.RevokeAPIKey)
		user.GET("/me/collection-subscriptions", h.MyCollectionSubscriptions)
		user.GET("/me/webhooks", h.ListWebhooks)
		user.POST("/me/webhooks", h.CreateWebhook)
		user.PATCH("/me/webhooks/:id", h.UpdateWebhook)
		user.DELETE("/me/webhooks/:id", h.DeleteWebhook)
		user.POST("/me/webhooks/:id/test", h.TestWebhook)
		user.GET("/me/webhooks/:id/deliveries", h.WebhookDeliveries)
		user.POST("/me/tag-preferences", h.SetTagPreference)
		user.PUT("/me/preferences", h.SetPreferences)
		user.POST("/push/subscribe", h.PushSubscribe)
		user.DELETE("/push/subscribe", h.PushUnsubscribe)
		user.PATCH("/me/profile", h.UpdateProfile)
		user.GET("/me/blocks", h.BlockList)
		user.GET("/me/subscription", h.MySubscription)

		user.POST("/users/:id/follow", can("post.create"), h.Follow)
		user.DELETE("/users/:id/follow", h.Unfollow)
		user.POST("/users/:id/block", h.Block)
		user.DELETE("/users/:id/block", h.Block)
		user.POST("/follow-requests/:id", h.ResolveFollowRequest)

		posts := user.Group("/posts")
		{
			posts.POST("", can("post.create"), middleware.Idempotency(o.Store), h.CreatePost)
			posts.PATCH("/:id", h.UpdatePost)
			posts.DELETE("/:id", h.DeletePost)
			posts.POST("/:id/like", h.TogglePostLike)
			posts.POST("/:id/favorite", h.TogglePostFavorite)
			posts.POST("/:id/comments", h.CreateComment)
			posts.POST("/:id/pin", can("post.delete.any"), h.PinPost)
			posts.POST("/:id/feature", can("post.delete.any"), h.FeaturePost)
		}
		user.DELETE("/comments/:id", h.DeleteComment)
		user.POST("/comments/:id/like", h.ToggleCommentLike)
		user.POST("/comments/:id/pin", h.PinComment)

		user.POST("/reports", middleware.RateLimit(o.Svc.Cache, 1, 5), h.CreateReport)
		user.POST("/media", h.UploadMedia)
		user.POST("/categories/:id/subscribe", h.SubscribeCategory)

		user.GET("/notifications", h.ListNotifications)
		user.GET("/notifications/count", h.UnreadCount)
		user.POST("/notifications/read", h.MarkNotificationsRead)
		user.POST("/notifications/delete", h.DeleteNotifications)
		user.GET("/notifications/prefs", h.NotificationPrefs)
		user.PUT("/notifications/prefs", h.SetNotificationPrefs)

		user.GET("/points", middleware.ModuleGate(cfg, "points"), h.PointsOverview)
		user.POST("/points/checkin", middleware.ModuleGate(cfg, "points"), h.CheckIn)
		user.GET("/points/leaderboard", middleware.ModuleGate(cfg, "points"), h.PointsLeaderboard)
		user.GET("/tasks", middleware.ModuleGate(cfg, "points"), h.Tasks)
		user.POST("/tasks/:code/claim", middleware.ModuleGate(cfg, "points"), h.ClaimTask)
		user.GET("/badges", h.Badges)
		user.POST("/badges/:code/visibility", h.ToggleBadgeVisibility)

		market := user.Group("/marketplace", middleware.ModuleGate(cfg, "marketplace"))
		market.POST("/listings", h.CreateListing)
		market.PATCH("/listings/:id", h.UpdateListing)
		market.DELETE("/listings/:id", h.DeleteListing)
		market.POST("/listings/:id/purchase", middleware.Idempotency(o.Store), h.PurchaseListing)
		market.GET("/entitlements", h.MyEntitlements)
		market.GET("/stats", h.SellerStats)
		// Payment for a marketplace order must work even without the
		// membership module, so the pay endpoint is mounted here too.
		market.POST("/orders/:order_no/pay", h.PayOrder)

		user.POST("/orders", middleware.ModuleGate(cfg, "membership"), middleware.Idempotency(o.Store), h.CreateOrder)
		user.GET("/orders", middleware.ModuleGate(cfg, "membership"), h.MyOrders)
		user.POST("/orders/:order_no/pay", middleware.ModuleGate(cfg, "membership"), h.PayOrder)

		user.POST("/certification", middleware.ModuleGate(cfg, "certification"), h.SubmitCertification)
		user.GET("/certification", middleware.ModuleGate(cfg, "certification"), h.MyCertifications)
		user.POST("/certification/:id/materials", middleware.ModuleGate(cfg, "certification"), h.UploadCertificationMaterial)
		user.GET("/certification/materials/:id/url", h.CertificationMaterialURL)

		im := user.Group("/conversations", middleware.ModuleGate(cfg, "groups"))
		{
			im.GET("", h.Conversations)
			im.POST("/direct", h.OpenDirect)
			im.POST("/group", h.CreateGroup)
			im.GET("/:id", h.ConversationDetail)
			im.GET("/:id/messages", h.Messages)
			im.POST("/:id/messages", h.SendMessage)
			im.POST("/:id/read", h.MarkRead)
			im.GET("/:id/members", h.GroupMembers)
			im.POST("/:id/members", h.AddGroupMembers)
			im.DELETE("/:id/members/:uid", h.RemoveGroupMember)
			im.POST("/:id/members/:uid/role", h.SetMemberRole)
		}
		user.DELETE("/messages/:id", h.RevokeMessage)
		user.GET("/messages/search", h.SearchMessages)

		videos := user.Group("/videos", middleware.ModuleGate(cfg, "video"))
		{
			videos.POST("/upload", can("video.upload"), h.InitVideoUpload)
			videos.PUT("/upload/:upload_id/parts", can("video.upload"), h.UploadVideoPart)
			videos.POST("/upload/:upload_id/complete", can("video.upload"), h.CompleteVideoUpload)
			videos.POST("/:id/publish", h.PublishVideo)
			videos.DELETE("/:id", h.DeleteVideo)
			videos.POST("/:id/like", h.LikeVideo)
			videos.POST("/:id/playback", h.RecordPlayback)
		}

		collections := user.Group("/collections")
		{
			collections.POST("", can("post.create"), h.CreateCollection)
			collections.PATCH("/:id", h.UpdateCollection)
			collections.DELETE("/:id", h.DeleteCollection)
			collections.POST("/:id/subscribe", h.SubscribeCollection)
			collections.DELETE("/:id/subscribe", h.UnsubscribeCollection)
			collections.POST("/:id/items", h.AddCollectionItem)
			collections.DELETE("/:id/items/:post_id", h.RemoveCollectionItem)
			collections.PATCH("/:id/order", h.ReorderCollection)
		}

		live := user.Group("/live", middleware.ModuleGate(cfg, "live"))
		{
			live.POST("", can("post.create"), h.CreateLive)
			live.PATCH("/:id", h.UpdateLive)
			live.POST("/:id/start", h.StartLive)
			live.POST("/:id/end", h.EndLive)
			live.POST("/:id/join", h.JoinLive)
			live.POST("/:id/reminder", h.LiveReminder)
			live.DELETE("/:id/reminder", h.LiveReminder)
			live.POST("/:id/messages", h.PostLiveMessage)
		}

		channels := user.Group("/channels", middleware.ModuleGate(cfg, "channels"))
		{
			channels.GET("/requirements", h.ChannelRequirements)
			channels.GET("/mine", h.MyChannels)
			channels.POST("", can("channel.create"), h.CreateChannel)
			channels.PATCH("/:id", h.UpdateChannel)
			channels.DELETE("/:id", h.DeleteChannel)
			channels.POST("/:id/subscribe", h.SubscribeChannel)
			channels.DELETE("/:id/subscribe", h.UnsubscribeChannel)
			channels.GET("/:id/posts", h.ChannelPosts)
		}
	}

	// ---- moderation console ----------------------------------------------
	mod := api.Group("/admin", auth, staff, middleware.RateLimit(o.Svc.Cache, 50, 100))
	{
		mod.GET("/dashboard", can("admin.dashboard"), h.AdminDashboard)
		mod.GET("/analytics", can("admin.dashboard"), h.AdminAnalytics)
		mod.GET("/users", can("admin.users"), h.AdminUsers)
		mod.POST("/users/:id/status", can("user.mute"), h.AdminSetUserStatus)
		mod.GET("/reports", can("report.handle"), h.AdminReports)
		mod.POST("/reports/:id", can("report.handle"), h.AdminHandleReport)
		mod.GET("/official", can("admin.users"), h.AdminOfficialList)
		mod.POST("/users/:id/official", can("admin.users"), h.AdminMarkOfficial)
		mod.POST("/official/backfill", can("admin.users"), h.AdminBackfillOfficial)
		mod.POST("/official/broadcast", can("admin.users"), h.AdminBroadcastOfficial)
		mod.GET("/moderation", can("report.handle"), h.ModerationQueue)
		mod.POST("/moderation/:kind/:id", can("report.handle"), h.ReviewContent)
		mod.GET("/certifications", can("certification.review"), h.AdminCertifications)
		mod.POST("/certifications/:id", can("certification.review"), h.ReviewCertification)
		mod.GET("/sensitive-words", can("admin.settings"), h.SensitiveWords)
		mod.POST("/sensitive-words", can("admin.settings"), h.AddSensitiveWord)
		mod.DELETE("/sensitive-words/:id", can("admin.settings"), h.DeleteSensitiveWord)
		mod.GET("/audit", can("admin.audit"), h.AdminAudit)
		mod.GET("/audit/verify", can("admin.audit"), h.AdminVerifyAudit)
		mod.GET("/settings", can("admin.settings"), h.AdminSettings)
		mod.GET("/security/checklist", can("admin.settings"), h.AdminSecurityChecklist)
		mod.GET("/admin-key", can("admin.settings"), h.AdminKeyInfo)
		mod.POST("/admin-key", can("admin.settings"), h.AdminKeyRotate)
		mod.DELETE("/admin-key", can("admin.settings"), h.AdminKeyClear)
		mod.GET("/mail/presets", can("admin.settings"), h.MailPresets)
		mod.POST("/mail/configure", can("admin.settings"), h.MailConfigure)
		mod.GET("/mail/templates", can("admin.settings"), h.MailTemplates)
		mod.POST("/mail/templates", can("admin.settings"), h.MailTemplatesSave)
		mod.GET("/oauth", can("admin.settings"), h.AdminOAuth)
		mod.POST("/oauth/configure", can("admin.settings"), h.AdminOAuthConfigure)
		mod.PUT("/settings", can("admin.settings"), h.AdminSetSetting)
		mod.GET("/plugins", can("admin.plugins"), h.AdminPlugins)
		mod.POST("/plugins/install", can("admin.plugins"), h.InstallPlugin)
		mod.POST("/plugins/:id/permissions", can("admin.plugins"), h.GrantPluginPermissions)
		mod.POST("/plugins/:id/:action", can("admin.plugins"), h.EnablePlugin)
		mod.DELETE("/plugins/:id", can("admin.plugins"), h.UninstallPlugin)
		mod.POST("/orders/:order_no/paid", admin, h.AdminMarkOrderPaid)
		mod.GET("/system/stats", admin, h.SystemStats)
		mod.GET("/system/logs", admin, h.SystemLogs)
		mod.GET("/system/transcode", admin, h.TranscodeStats)
	}

	// ---- realtime ---------------------------------------------------------
	r.GET("/ws", o.Hub.HandleWS)

	// ---- PWA + SPA --------------------------------------------------------
	r.GET("/manifest.webmanifest", h.Manifest)
	r.GET("/robots.txt", h.Robots)
	r.GET("/rss.xml", h.RSS)
	r.GET("/sitemap.xml", h.Sitemap)
	serveSPA(r, cfg.HTTP.StaticDir)

	r.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			httpx.Fail(c, httpx.CodeNotFound, "endpoint not found")
			return
		}
		index := filepath.Join(cfg.HTTP.StaticDir, "index.html")
		if _, err := os.Stat(index); err == nil {
			c.File(index)
			return
		}
		c.String(http.StatusOK, "OpenForum API is running. Build the frontend into %s to serve the UI.", cfg.HTTP.StaticDir)
	})
	return r
}

// serveSPA mounts the built frontend with long-lived asset caching.
func serveSPA(r *gin.Engine, dir string) {
	if dir == "" {
		return
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return
	}
	assets := filepath.Join(dir, "assets")
	if info, err := os.Stat(assets); err == nil && info.IsDir() {
		r.Static("/assets", assets)
	}
	if _, err := os.Stat(filepath.Join(dir, "favicon.ico")); err == nil {
		r.StaticFile("/favicon.ico", filepath.Join(dir, "favicon.ico"))
	}
	if info, err := os.Stat(filepath.Join(dir, "icons")); err == nil && info.IsDir() {
		r.Static("/icons", filepath.Join(dir, "icons"))
	}
	if _, err := os.Stat(filepath.Join(dir, "sw.js")); err == nil {
		r.StaticFile("/sw.js", filepath.Join(dir, "sw.js"))
	}
	if _, err := os.Stat(filepath.Join(dir, "offline.html")); err == nil {
		r.StaticFile("/offline.html", filepath.Join(dir, "offline.html"))
	}
}
