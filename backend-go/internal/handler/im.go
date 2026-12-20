package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/openforum/openforum/backend-go/internal/httpx"
)

// Conversations handles GET /conversations.
func (h *Handler) Conversations(c *gin.Context) {
	rows, err := h.Svc.Conversations(c.Request.Context(), me(c).UserID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// OpenDirect handles POST /conversations/direct.
func (h *Handler) OpenDirect(c *gin.Context) {
	var in struct {
		PeerID uint64 `json:"peer_id" binding:"required"`
	}
	if !h.bind(c, &in) {
		return
	}
	conv, err := h.Svc.OpenDirect(c.Request.Context(), me(c).UserID, in.PeerID)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, conv)
}

// CreateGroup handles POST /conversations/group.
func (h *Handler) CreateGroup(c *gin.Context) {
	var in struct {
		Title     string   `json:"title" binding:"required"`
		MemberIDs []uint64 `json:"member_ids"`
		JoinMode  string   `json:"join_mode"`
	}
	if !h.bind(c, &in) {
		return
	}
	conv, err := h.Svc.CreateGroup(c.Request.Context(), me(c).UserID, in.Title, in.MemberIDs, in.JoinMode)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, conv)
}

// ConversationDetail handles GET /conversations/:id.
func (h *Handler) ConversationDetail(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	conv, err := h.Svc.ConversationDetail(c.Request.Context(), me(c).UserID, idv)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, conv)
}

// Messages handles GET /conversations/:id/messages.
func (h *Handler) Messages(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	rows, hasMore, err := h.Svc.Messages(c.Request.Context(), me(c).UserID, idv,
		queryUint(c, "before"), queryInt(c, "limit", 30))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": rows, "has_more": hasMore})
}

// SendMessage handles POST /conversations/:id/messages (REST fallback for
// clients without a WebSocket).
func (h *Handler) SendMessage(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in struct {
		Type        string                 `json:"type"`
		Body        string                 `json:"body" binding:"required"`
		ClientMsgID string                 `json:"client_msg_id"`
		ReplyTo     uint64                 `json:"reply_to"`
		Payload     map[string]interface{} `json:"payload"`
	}
	if !h.bind(c, &in) {
		return
	}
	v, err := h.Svc.SendMessage(c.Request.Context(), me(c).UserID, idv, in.Type, in.Body,
		in.ClientMsgID, in.Payload, in.ReplyTo, c.ClientIP())
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.Created(c, v)
}

// MarkRead handles POST /conversations/:id/read.
func (h *Handler) MarkRead(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in struct {
		LastID uint64 `json:"last_id"`
	}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.MarkRead(c.Request.Context(), me(c).UserID, idv, in.LastID); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"ok": true})
}

// RevokeMessage handles DELETE /messages/:id.
func (h *Handler) RevokeMessage(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	if err := h.Svc.RevokeMessage(c.Request.Context(), me(c).UserID, idv); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"revoked": true})
}

// GroupMembers handles GET /conversations/:id/members.
func (h *Handler) GroupMembers(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	rows, err := h.Svc.GroupMembers(c.Request.Context(), me(c).UserID, idv)
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}

// AddGroupMembers handles POST /conversations/:id/members.
func (h *Handler) AddGroupMembers(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	var in struct {
		UserIDs []uint64 `json:"user_ids" binding:"required"`
	}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.AddGroupMembers(c.Request.Context(), me(c).UserID, idv, in.UserIDs); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"added": len(in.UserIDs)})
}

// RemoveGroupMember handles DELETE /conversations/:id/members/:uid.
func (h *Handler) RemoveGroupMember(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	uid, ok := id(c, "uid")
	if !ok {
		return
	}
	if err := h.Svc.RemoveGroupMember(c.Request.Context(), me(c).UserID, idv, uid, queryBool(c, "ban")); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"removed": true})
}

// SetMemberRole handles POST /conversations/:id/members/:uid/role.
func (h *Handler) SetMemberRole(c *gin.Context) {
	idv, ok := id(c, "id")
	if !ok {
		return
	}
	uid, ok := id(c, "uid")
	if !ok {
		return
	}
	var in struct {
		Role string `json:"role" binding:"required"`
	}
	if !h.bind(c, &in) {
		return
	}
	if err := h.Svc.SetMemberRole(c.Request.Context(), me(c).UserID, idv, uid, in.Role); err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, gin.H{"ok": true})
}

// SearchMessages handles GET /messages/search.
func (h *Handler) SearchMessages(c *gin.Context) {
	rows, err := h.Svc.SearchMessages(c.Request.Context(), me(c).UserID, c.Query("q"), queryInt(c, "limit", 30))
	if err != nil {
		h.err(c, err)
		return
	}
	httpx.OK(c, rows)
}
