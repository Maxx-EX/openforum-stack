package handler

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/service"
)

// InitVideoUpload handles POST /videos/upload.
func (h *Handler) InitVideoUpload(c *gin.Context) {
	var in struct {
		Filename  string `json:"filename" binding:"required"`
		Mime      string `json:"mime" binding:"required"`
		TotalSize int64  `json:"total_size" binding:"required"`
	}
	if !h.bind(c, &in) {
		return
	}
	up, err := h.Svc.InitVideoUpload(c.Request.Context(), me(c).UserID, in.Filename, in.Mime, in.TotalSize)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, up)
}

// UploadVideoPart handles PUT /videos/upload/:upload_id/parts/:part.
func (h *Handler) UploadVideoPart(c *gin.Context) {
	part := queryInt(c, "part", 0)
	if part == 0 {
		httpx.Fail(c, httpx.CodeValidation, "part number is required")
		return
	}
	limit := int64(8 << 20)
	if c.Request.ContentLength > limit {
		httpx.Fail(c, httpx.CodePayloadTooLarge, "chunk too large")
		return
	}
	body, err := readBody(c, limit)
	if err != nil {
		httpx.Fail(c, httpx.CodeBadRequest, "cannot read chunk")
		return
	}
	received, err := h.Svc.UploadPart(c.Request.Context(), me(c).UserID, c.Param("upload_id"), part, body)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"received_parts": received})
}

// CompleteVideoUpload handles POST /videos/upload/:upload_id/complete.
func (h *Handler) CompleteVideoUpload(c *gin.Context) {
	var in struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Publish     bool   `json:"publish"`
	}
	if !h.bind(c, &in) {
		return
	}
	v, err := h.Svc.CompleteUpload(c.Request.Context(), me(c).UserID, c.Param("upload_id"),
		in.Title, in.Description, in.Publish)
	if err != nil {
		h.err(c, err)
		return
	}
	if in.Publish {
		_ = h.Svc.PublishVideo(c.Request.Context(), me(c).UserID, v.ID)
	}
	httpx.Created(c, v)
}

// ListVideos handles GET /videos.
func (h *Handler) ListVideos(c *gin.Context) {
	page, size := paging(c)
	items, meta, err := h.Svc.ListVideos(c.Request.Context(), me(c).UserID, queryUint(c, "author_id"),
		c.DefaultQuery("sort", "new"), page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items, "page": meta})
}

// VideoDetail handles GET /videos/:id.
func (h *Handler) VideoDetail(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	v, err := h.Svc.VideoDetail(c.Request.Context(), me(c).UserID, idv)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, v)
}

// PublishVideo handles POST /videos/:id/publish.
func (h *Handler) PublishVideo(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.PublishVideo(c.Request.Context(), me(c).UserID, idv); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"published": true})
}

// DeleteVideo handles DELETE /videos/:id.
func (h *Handler) DeleteVideo(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.DeleteVideo(c.Request.Context(), me(c).UserID, isAdmin(c), idv, c.Query("reason")); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"deleted": true})
}

// LikeVideo handles POST /videos/:id/like.
func (h *Handler) LikeVideo(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	liked, count, err := h.Svc.ToggleVideoLike(c.Request.Context(), me(c).UserID, idv)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"liked": liked, "like_count": count})
}

// RecordPlayback handles POST /videos/:id/playback.
func (h *Handler) RecordPlayback(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in struct {
		Position float64 `json:"position"`
		Finished bool    `json:"finished"`
	}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.RecordPlayback(c.Request.Context(), me(c).UserID, idv, in.Position, in.Finished); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"ok": true})
}

// HLS serves a signed HLS artefact (playlist or segment).
func (h *Handler) HLS(c *gin.Context) {
	publicID := c.Param("id")
	rel := strings.TrimPrefix(c.Param("file"), "/")
	if rel == "" || strings.Contains(rel, "..") {
		httpx.Fail(c, httpx.CodeBadRequest, "invalid path")
		return
	}
	if !h.Svc.VerifyHLSToken(publicID, rel, c.Query("exp"), c.Query("sig")) {
		httpx.Fail(c, httpx.CodeForbidden, "invalid or expired playback token")
		return
	}
	full := filepath.Join(h.Svc.Cfg.Video.HLSDir, publicID, filepath.FromSlash(rel))
	if !strings.HasPrefix(full, filepath.Clean(h.Svc.Cfg.Video.HLSDir)) {
		httpx.Fail(c, httpx.CodeForbidden, "invalid path")
		return
	}
	if _, err := os.Stat(full); err != nil {
		httpx.Fail(c, httpx.CodeNotFound, "media not found")
		return
	}
	switch {
	case strings.HasSuffix(rel, ".m3u8"):
		c.Header("Content-Type", "application/vnd.apple.mpegurl")
	case strings.HasSuffix(rel, ".ts"):
		c.Header("Content-Type", "video/mp2t")
	case strings.HasSuffix(rel, ".jpg"):
		c.Header("Content-Type", "image/jpeg")
	}
	c.Header("Cache-Control", "private, max-age=3600")
	c.File(full)
}

// MyChannels lists channels owned by the caller.
func (h *Handler) MyChannels(c *gin.Context) {
	rows, err := h.Svc.MyChannels(c.Request.Context(), me(c).UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// ChannelRequirements exposes the follower gate so the UI can explain it.
func (h *Handler) ChannelRequirements(c *gin.Context) {
	httpx.OK(c, h.Svc.ChannelCreateRequirements(c.Request.Context(), me(c).UserID))
}

// CreateChannel handles POST /channels.
func (h *Handler) CreateChannel(c *gin.Context) {
	var in service.ChannelInput
	if !h.bind(c, &in) {
		return
	}
	ch, err := h.Svc.CreateChannel(c.Request.Context(), me(c).UserID, in)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, ch)
}

// ListChannels handles GET /channels.
func (h *Handler) ListChannels(c *gin.Context) {
	page, size := paging(c)
	items, meta, err := h.Svc.ListChannels(c.Request.Context(), me(c).UserID,
		c.Query("category"), c.Query("q"), page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items, "page": meta})
}

// ChannelDetail handles GET /channels/:slug.
func (h *Handler) ChannelDetail(c *gin.Context) {
	ch, err := h.Svc.ChannelDetail(c.Request.Context(), me(c).UserID, c.Param("id"))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, ch)
}

// UpdateChannel handles PATCH /channels/:id.
func (h *Handler) UpdateChannel(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in service.ChannelInput
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.UpdateChannel(c.Request.Context(), me(c).UserID, isAdmin(c), idv, in); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"updated": true})
}

// DeleteChannel handles DELETE /channels/:id.
func (h *Handler) DeleteChannel(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.DeleteChannel(c.Request.Context(), me(c).UserID, isAdmin(c), idv); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"deleted": true})
}

// SubscribeChannel handles POST /channels/:id/subscribe.
func (h *Handler) SubscribeChannel(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	res, err := h.Svc.SubscribeChannel(c.Request.Context(), me(c).UserID, idv)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, res)
}

// UnsubscribeChannel handles DELETE /channels/:id/subscribe.
func (h *Handler) UnsubscribeChannel(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.UnsubscribeChannel(c.Request.Context(), me(c).UserID, idv); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"subscribed": false})
}

// ChannelPosts handles GET /channels/:id/posts.
func (h *Handler) ChannelPosts(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	page, size := paging(c)
	items, meta, err := h.Svc.ChannelPosts(c.Request.Context(), me(c).UserID, idv, page, size)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items, "page": meta})
}
