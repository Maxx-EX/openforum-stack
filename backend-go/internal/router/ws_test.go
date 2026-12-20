package router_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// TestWebSocketPingAndAuth covers the real-time entry point: a valid token must
// upgrade, an anonymous connection must not, and ping/pong must round-trip.
func TestWebSocketPingAndAuth(t *testing.T) {
	e := newEnv(t)
	e.install()

	srv := httptest.NewServer(e.engine)
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"

	if c, resp, err := websocket.DefaultDialer.Dial(wsURL, nil); err == nil {
		c.Close()
		t.Fatal("anonymous websocket upgrade must be rejected")
	} else if resp == nil || resp.StatusCode != 401 {
		t.Fatalf("expected 401 for anonymous upgrade, got %v", resp)
	}

	c, _, err := websocket.DefaultDialer.Dial(wsURL+"?token="+e.admin, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	if err := c.WriteJSON(map[string]any{"type": "ping"}); err != nil {
		t.Fatalf("write: %v", err)
	}
	// The hub greets with "connected", then answers ping with "pong".
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	var events []string
	for i := 0; i < 2; i++ {
		_, raw, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		var env struct {
			Event string `json:"event"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("decode %s: %v", raw, err)
		}
		events = append(events, env.Event)
	}
	if events[0] != "connected" || events[1] != "pong" {
		t.Fatalf("unexpected ws events: %v", events)
	}
}

// TestWebSocketRejectsBadToken makes sure a forged token never reaches the hub.
func TestWebSocketRejectsBadToken(t *testing.T) {
	e := newEnv(t)
	e.install()
	srv := httptest.NewServer(e.engine)
	defer srv.Close()
	wsURL := fmt.Sprintf("ws%s/ws?token=not-a-jwt", strings.TrimPrefix(srv.URL, "http"))
	if c, _, err := websocket.DefaultDialer.Dial(wsURL, nil); err == nil {
		c.Close()
		t.Fatal("forged token must not upgrade")
	}
}
