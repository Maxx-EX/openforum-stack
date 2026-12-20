// Package ws implements the realtime layer: a per-user WebSocket hub with
// heartbeats, multi-device fanout, resume by cursor and durable-first message
// delivery (every message is stored before it is pushed).
package ws

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/openforum/openforum/backend-go/internal/httpx"
	"github.com/openforum/openforum/backend-go/internal/middleware"
	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/service"
	"github.com/openforum/openforum/backend-go/internal/store"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 75 * time.Second
	pingPeriod     = 30 * time.Second
	maxMessageSize = 64 << 10
	sendBuffer     = 64
)

// Envelope is the frame exchanged with browsers.
type Envelope struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data,omitempty"`
	Error string          `json:"error,omitempty"`
	TS    int64           `json:"ts"`
}

// Client is one browser connection (one tab or one device).
type Client struct {
	hub      *Hub
	conn     *websocket.Conn
	userID   uint64
	deviceID string
	send     chan []byte
	mu       sync.Mutex
	closed   bool
}

// Hub tracks connections and exposes the service.Realtime contract.
type Hub struct {
	Svc    *service.Service
	Loader *middleware.Loader
	Cache  store.Cache

	upgrader websocket.Upgrader
	mu       sync.RWMutex
	clients  map[uint64]map[*Client]struct{}
}

// New builds the hub.
func New(svc *service.Service, loader *middleware.Loader, cache store.Cache, allowedOrigins []string) *Hub {
	h := &Hub{Svc: svc, Loader: loader, Cache: cache,
		clients: make(map[uint64]map[*Client]struct{})}
	h.upgrader = websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin: func(r *http.Request) bool {
			origin := r.Header.Get("Origin")
			if origin == "" {
				return true
			}
			for _, a := range allowedOrigins {
				if a == "*" || strings.EqualFold(a, origin) {
					return true
				}
			}
			return false
		},
	}
	return h
}

// HandleWS upgrades the request. The access token is read from the
// Sec-WebSocket-Protocol header ("bearer,<token>") or the token query param.
func (h *Hub) HandleWS(c *gin.Context) {
	token := c.Query("token")
	if token == "" {
		for _, proto := range strings.Split(c.GetHeader("Sec-WebSocket-Protocol"), ",") {
			p := strings.TrimSpace(proto)
			if strings.HasPrefix(p, "bearer.") {
				token = strings.TrimPrefix(p, "bearer.")
			}
		}
	}
	if token == "" {
		httpx.Fail(c, httpx.CodeUnauthorized, "missing token")
		return
	}
	id, err := h.Loader.Resolve(token)
	if err != nil {
		httpx.Fail(c, httpx.CodeUnauthorized, "invalid token")
		return
	}
	conn, err := h.upgrader.Upgrade(c.Writer, c.Request, http.Header{
		"Sec-WebSocket-Protocol": []string{"bearer"},
	})
	if err != nil {
		return
	}
	client := &Client{hub: h, conn: conn, userID: id.UserID, deviceID: id.DeviceID,
		send: make(chan []byte, sendBuffer)}
	h.register(client)
	go client.writePump()
	go client.readPump()
}

func (h *Hub) register(c *Client) {
	h.mu.Lock()
	if h.clients[c.userID] == nil {
		h.clients[c.userID] = make(map[*Client]struct{})
	}
	h.clients[c.userID][c] = struct{}{}
	h.mu.Unlock()
	// Presence with a short TTL that the ping loop refreshes.
	_ = h.Cache.Set(context.Background(), presenceKey(c.userID), "1", 90*time.Second)
	c.push(Envelope{Event: "connected", TS: time.Now().UnixMilli()})
}

func (h *Hub) unregister(c *Client) {
	h.mu.Lock()
	if set, ok := h.clients[c.userID]; ok {
		delete(set, c)
		if len(set) == 0 {
			delete(h.clients, c.userID)
		}
	}
	h.mu.Unlock()
	if !h.IsOnline(c.userID) {
		_ = h.Cache.Del(context.Background(), presenceKey(c.userID))
	}
}

func presenceKey(uid uint64) string {
	return "presence:" + service.Itoa(uid)
}

// SendToUser pushes one frame to every device of a user.
func (h *Hub) SendToUser(userID uint64, event string, payload interface{}) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	frame, err := json.Marshal(Envelope{Event: event, Data: data, TS: time.Now().UnixMilli()})
	if err != nil {
		return
	}
	h.mu.RLock()
	set := h.clients[userID]
	targets := make([]*Client, 0, len(set))
	for c := range set {
		targets = append(targets, c)
	}
	h.mu.RUnlock()
	for _, c := range targets {
		select {
		case c.send <- frame:
		default:
			// Slow consumer: drop the connection; the client resumes from a
			// cursor on reconnect.
			c.close()
		}
	}
}

// Broadcast pushes a frame to every connected client.
func (h *Hub) Broadcast(event string, payload interface{}) {
	data, _ := json.Marshal(payload)
	frame, _ := json.Marshal(Envelope{Event: event, Data: data, TS: time.Now().UnixMilli()})
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, set := range h.clients {
		for c := range set {
			select {
			case c.send <- frame:
			default:
			}
		}
	}
}

// IsOnline reports whether any device is connected (cache first so it works
// across multiple API instances).
func (h *Hub) IsOnline(userID uint64) bool {
	if _, ok := h.Cache.Get(context.Background(), presenceKey(userID)); ok {
		return true
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients[userID]) > 0
}

// OnlineCount counts distinct users currently connected to this instance.
func (h *Hub) OnlineCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

func (h *Hub) connections(userID uint64) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients[userID])
}

func (c *Client) push(env Envelope) {
	frame, err := json.Marshal(env)
	if err != nil {
		return
	}
	select {
	case c.send <- frame:
	default:
	}
}

func (c *Client) close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.mu.Unlock()
	close(c.send)
}

type inbound struct {
	Type        string                 `json:"type"`
	Conversation uint64                `json:"conversation_id"`
	Body        string                 `json:"body"`
	MsgType     string                 `json:"msg_type"`
	ClientMsgID string                 `json:"client_msg_id"`
	ReplyTo     uint64                 `json:"reply_to"`
	LastID      uint64                 `json:"last_id"`
	Payload     map[string]interface{} `json:"payload"`
}

func (c *Client) readPump() {
	defer func() {
		c.hub.unregister(c)
		c.close()
		c.conn.Close()
	}()
	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})
	for {
		_, raw, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		var msg inbound
		if err := json.Unmarshal(raw, &msg); err != nil {
			c.push(Envelope{Event: "error", Error: "malformed frame", TS: time.Now().UnixMilli()})
			continue
		}
		c.dispatch(msg)
	}
}

func (c *Client) dispatch(msg inbound) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	switch msg.Type {
	case "ping":
		c.push(Envelope{Event: "pong", TS: time.Now().UnixMilli()})
	case "message.send":
		if msg.Conversation == 0 || strings.TrimSpace(msg.Body) == "" {
			c.push(Envelope{Event: "error", Error: "conversation_id and body are required"})
			return
		}
		view, err := c.hub.Svc.SendMessage(ctx, c.userID, msg.Conversation, msg.MsgType, msg.Body,
			msg.ClientMsgID, msg.Payload, msg.ReplyTo, c.conn.RemoteAddr().String())
		if err != nil {
			c.push(Envelope{Event: "message.failed", Data: mustJSON(map[string]interface{}{
				"client_msg_id": msg.ClientMsgID, "error": err.Error()})})
			return
		}
		// The server ack carries the authoritative id so the client can
		// reconcile its optimistic bubble.
		c.push(Envelope{Event: "message.ack", Data: mustJSON(map[string]interface{}{
			"client_msg_id": msg.ClientMsgID, "message": view})})
	case "read":
		if msg.Conversation == 0 {
			return
		}
		_ = c.hub.Svc.MarkRead(ctx, c.userID, msg.Conversation, msg.LastID)
	case "typing":
		if msg.Conversation == 0 {
			return
		}
		var members []model.ConversationMember
		c.hub.Svc.DB.WithContext(ctx).Where("conversation_id = ? AND user_id <> ?", msg.Conversation, c.userID).
			Limit(200).Find(&members)
		for _, m := range members {
			c.hub.SendToUser(m.UserID, "typing", map[string]interface{}{
				"conversation_id": msg.Conversation, "user_id": c.userID})
		}
	default:
		c.push(Envelope{Event: "error", Error: "unknown event type"})
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()
	for {
		select {
		case frame, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, frame); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
			// Refresh presence while the socket is alive.
			_ = c.hub.Cache.Set(context.Background(), presenceKey(c.userID), "1", 90*time.Second)
		}
	}
}

func mustJSON(v interface{}) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
