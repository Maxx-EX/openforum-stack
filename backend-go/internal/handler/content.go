package handler

import (
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/middleware"
	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/service"
)

// ListPosts handles GET /posts.
func (h *Handler) ListPosts(c *gin.Context) {
	page, size := paging(c)
	q := service.PostQuery{
		CategoryID: queryUint(c, "category_id"),
		AuthorID:   queryUint(c, "author_id"),
		Tag:        c.Query("tag"),
		Keyword:    strings.TrimSpace(c.Query("q")),
		Sort:       c.DefaultQuery("sort", "new"),
		Page:       page, Size: size,
		Statuses: []string{model.PostPublished},
	}
	items, meta, err := h.Svc.ListPosts(c.Request.Context(), me(c).UserID, q)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items, "page": meta})
}

// CreatePost handles POST /posts.
func (h *Handler) CreatePost(c *gin.Context) {
	var in service.PostInput
	if !h.bind(c, &in) {
		return
	}
	p, err := h.Svc.CreatePost(c.Request.Context(), me(c).UserID, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, p)
}

// PostDetail handles GET /posts/:id (numeric id or public id).
func (h *Handler) PostDetail(c *gin.Context) {
	ctx := c.Request.Context()
	if idv, ok := middleware.ParseUintParam(c, "id"); ok {
		v, err := h.Svc.PostDetail(ctx, me(c).UserID, idv, "")
		if err != nil {
			h.err(c, err)
			return
		}
		httpx.OK(c, v)
		return
	}
	v, err := h.Svc.PostDetail(ctx, me(c).UserID, 0, c.Param("id"))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// UpdatePost handles PUT /posts/:id.
func (h *Handler) UpdatePost(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in service.PostInput
	if !h.bind(c, &in) {
		return
	}
	p, err := h.Svc.UpdatePost(c.Request.Context(), me(c).UserID, isAdmin(c), idv, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, p)
}

// DeletePost handles DELETE /posts/:id.
func (h *Handler) DeletePost(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.DeletePost(c.Request.Context(), me(c).UserID, isAdmin(c), idv, c.Query("reason")); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"deleted": true})
}

// TogglePostLike handles POST /posts/:id/like.
func (h *Handler) TogglePostLike(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	liked, count, err := h.Svc.TogglePostLike(c.Request.Context(), me(c).UserID, idv)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"liked": liked, "like_count": count})
}

// TogglePostFavorite handles POST /posts/:id/favorite.
func (h *Handler) TogglePostFavorite(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	fav, err := h.Svc.TogglePostFavorite(c.Request.Context(), me(c).UserID, idv)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"favorited": fav})
}

// PinPost handles POST /posts/:id/pin.
func (h *Handler) PinPost(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.SetPostFlag(c.Request.Context(), idv, "pinned", queryBool(c, "value")); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"pinned": queryBool(c, "value")})
}

// FeaturePost handles POST /posts/:id/feature.
func (h *Handler) FeaturePost(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.SetPostFlag(c.Request.Context(), idv, "featured", queryBool(c, "value")); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"featured": queryBool(c, "value")})
}

// Feed handles GET /feed.
func (h *Handler) Feed(c *gin.Context) {
	page, size := paging(c)
	items, meta, err := h.Svc.Feed(c.Request.Context(), me(c).UserID, c.DefaultQuery("kind", "recommended"), page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items, "page": meta})
}

// TagPreferences handles GET /me/tag-preferences.
func (h *Handler) TagPreferences(c *gin.Context) {
	rows, err := h.Svc.TagPreferences(c.Request.Context(), me(c).UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// SetTagPreference handles POST /me/tag-preferences.
func (h *Handler) SetTagPreference(c *gin.Context) {
	var in struct {
		Tag       string `json:"tag"`
		Following bool   `json:"following"`
		Muted     bool   `json:"muted"`
	}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.SetTagPreference(c.Request.Context(), me(c).UserID, in.Tag, in.Following, in.Muted); err != nil {
		h.err(c, err)
		return
	}
	rows, _ := h.Svc.TagPreferences(c.Request.Context(), me(c).UserID)
	httpx.OK(c, rows)
}

// TrendingTags handles GET /tags/trending.
func (h *Handler) TrendingTags(c *gin.Context) {
	rows, err := h.Svc.TrendingTags(c.Request.Context(), queryInt(c, "limit", 20))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// ListComments handles GET /posts/:id/comments.
func (h *Handler) ListComments(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	page, size := paging(c)
	items, meta, err := h.Svc.ListComments(c.Request.Context(), me(c).UserID, idv, c.DefaultQuery("sort", "hot"), page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items, "page": meta})
}

// CreateComment handles POST /posts/:id/comments.
func (h *Handler) CreateComment(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in struct {
		Content  string `json:"content" binding:"required"`
		ParentID uint64 `json:"parent_id"`
	}
	if !h.bind(c, &in) {
		return
	}
	comment, err := h.Svc.CreateComment(c.Request.Context(), me(c).UserID, idv, in.ParentID, in.Content, c.ClientIP())
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, comment)
}

// DeleteComment handles DELETE /comments/:id.
func (h *Handler) DeleteComment(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.DeleteComment(c.Request.Context(), me(c).UserID, isAdmin(c), idv, c.Query("reason")); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"deleted": true})
}

// ToggleCommentLike handles POST /comments/:id/like.
func (h *Handler) ToggleCommentLike(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	liked, count, err := h.Svc.ToggleCommentLike(c.Request.Context(), me(c).UserID, idv)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"liked": liked, "like_count": count})
}

// PinComment handles POST /comments/:id/pin.
func (h *Handler) PinComment(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.PinComment(c.Request.Context(), me(c).UserID, isAdmin(c), idv, queryBool(c, "value")); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"pinned": queryBool(c, "value")})
}

// ListCategories handles GET /categories.
func (h *Handler) ListCategories(c *gin.Context) {
	c.Header("Cache-Control", "public, max-age=60")
	rows, err := h.Svc.Categories(c.Request.Context())
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// CreateCategory handles POST /categories (staff).
func (h *Handler) CreateCategory(c *gin.Context) {
	var in model.Category
	if !h.bind(c, &in) {
		return
	}
	row, err := h.Svc.CreateCategory(c.Request.Context(), me(c).UserID, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, row)
}

// UpdateCategory handles PATCH /categories/:id (staff).
func (h *Handler) UpdateCategory(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in map[string]interface{}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.UpdateCategory(c.Request.Context(), me(c).UserID, idv, in); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"updated": true})
}

// DeleteCategory handles DELETE /categories/:id (staff).
func (h *Handler) DeleteCategory(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.DeleteCategory(c.Request.Context(), me(c).UserID, idv); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"deleted": true})
}

// SubscribeCategory handles POST /categories/:id/subscribe.
func (h *Handler) SubscribeCategory(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	on, err := h.Svc.SubscribeCategory(c.Request.Context(), me(c).UserID, idv)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"subscribed": on})
}

// Search handles GET /search.
func (h *Handler) Search(c *gin.Context) {
	page, size := paging(c)
	res, err := h.Svc.Search(c.Request.Context(), me(c).UserID, c.Query("q"), c.DefaultQuery("kind", "all"), page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, res)
}

// SearchSuggest handles GET /search/suggest.
func (h *Handler) SearchSuggest(c *gin.Context) {
	rows, err := h.Svc.SearchSuggestions(c.Request.Context(), c.Query("q"), queryInt(c, "limit", 8))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// UploadMedia handles POST /media.
func (h *Handler) UploadMedia(c *gin.Context) {
	r, size, mime, ok := readUpload(c, 64<<20)
	if !ok {
		return
	}
	kind := c.DefaultPostForm("kind", "")
	res, err := h.Svc.UploadMedia(c.Request.Context(), me(c).UserID, kind,
		c.PostForm("filename"), mime, size, r, c.PostForm("watermark"))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, res)
}

// ListNotifications handles GET /notifications.
func (h *Handler) ListNotifications(c *gin.Context) {
	page, size := paging(c)
	rows, meta, err := h.Svc.ListNotifications(c.Request.Context(), me(c).UserID,
		queryBool(c, "unread"), c.Query("kind"), page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": rows, "unread": meta["unread"], "page": meta["page"]})
}

// UnreadCount handles GET /notifications/count.
func (h *Handler) UnreadCount(c *gin.Context) {
	httpx.OK(c, gin.H{"count": h.Svc.UnreadCount(c.Request.Context(), me(c).UserID)})
}

// MarkNotificationsRead handles POST /notifications/read.
func (h *Handler) MarkNotificationsRead(c *gin.Context) {
	var in struct {
		IDs []uint64 `json:"ids"`
		All bool     `json:"all"`
	}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.MarkNotificationsRead(c.Request.Context(), me(c).UserID, in.IDs, in.All); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"ok": true})
}

// DeleteNotifications handles POST /notifications/delete.
func (h *Handler) DeleteNotifications(c *gin.Context) {
	var in struct {
		IDs []uint64 `json:"ids" binding:"required"`
	}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.DeleteNotifications(c.Request.Context(), me(c).UserID, in.IDs); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"deleted": len(in.IDs)})
}

// NotificationPrefs handles GET /notifications/prefs.
func (h *Handler) NotificationPrefs(c *gin.Context) {
	httpx.OK(c, h.Svc.NotificationPrefs(c.Request.Context(), me(c).UserID))
}

// SetNotificationPrefs handles PUT /notifications/prefs.
func (h *Handler) SetNotificationPrefs(c *gin.Context) {
	var in map[string]bool
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.SetNotificationPrefs(c.Request.Context(), me(c).UserID, in); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"saved": true})
}

// CreateReport handles POST /reports.
func (h *Handler) CreateReport(c *gin.Context) {
	var in struct {
		TargetType string `json:"target_type" binding:"required"`
		TargetID   uint64 `json:"target_id" binding:"required"`
		Reason     string `json:"reason" binding:"required"`
		Detail     string `json:"detail"`
	}
	if !h.bind(c, &in) {
		return
	}
	r, err := h.Svc.CreateReport(c.Request.Context(), me(c).UserID, in.TargetType, in.TargetID, in.Reason, in.Detail)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, r)
}

// MyPreferences handles GET /me/preferences.
func (h *Handler) MyPreferences(c *gin.Context) {
	prefs, err := h.Svc.GetUserPreferences(c.Request.Context(), me(c).UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, prefs)
}

// SetPreferences handles PUT /me/preferences.
func (h *Handler) SetPreferences(c *gin.Context) {
	var in struct {
		WatermarkMode string `json:"watermark_mode"`
		Locale        string `json:"locale"`
	}
	if !h.bind(c, &in) {
		return
	}
	if in.WatermarkMode != "" {
		if err := h.Svc.SetWatermarkMode(c.Request.Context(), me(c).UserID, in.WatermarkMode); err != nil {
			h.err(c, err)
			return
		}
	}
	if in.Locale != "" {
		if err := h.Svc.SetLocale(c.Request.Context(), me(c).UserID, in.Locale); err != nil {
			h.err(c, err)
			return
		}
	}
	prefs, err := h.Svc.GetUserPreferences(c.Request.Context(), me(c).UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, prefs)
}

// MyFavorites handles GET /me/favorites.
func (h *Handler) MyFavorites(c *gin.Context) {
	page, size := paging(c)
	items, meta, err := h.Svc.ListFavorites(c.Request.Context(), me(c).UserID, page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items, "page": meta})
}

// MyDrafts handles GET /me/drafts.
func (h *Handler) MyDrafts(c *gin.Context) {
	page, size := paging(c)
	items, meta, err := h.Svc.ListDrafts(c.Request.Context(), me(c).UserID, page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items, "page": meta})
}

// RelatedPosts handles GET /posts/:id/related.
func (h *Handler) RelatedPosts(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	items, err := h.Svc.RelatedPosts(c.Request.Context(), me(c).UserID, idv, 4)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items})
}
