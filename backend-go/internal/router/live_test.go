package router_test

import "testing"

type liveLite struct {
	ID            uint64 `json:"id"`
	Title         string `json:"title"`
	Status        string `json:"status"`
	HostName      string `json:"host_name"`
	ReminderCount int64  `json:"reminder_count"`
	ViewerCount   int64  `json:"viewer_count"`
	Embeddable    bool   `json:"embeddable"`
}

// TestLiveRoomLifecycle walks a creator room from schedule to on-air to ended,
// including the reminder fan-out that makes a scheduled room useful.
func TestLiveRoomLifecycle(t *testing.T) {
	e := newEnv(t)
	e.install()
	host := e.registerUser("streamer", "streamer@example.com")
	fan := e.registerUser("fan", "fan@example.com")

	var room liveLite
	e.decode(e.must("POST", "/api/v1/live", host, map[string]any{
		"title":     "Friday build log",
		"summary":   "Shipping the live module",
		"provider":  "custom",
		"embed_url": "https://example.com/embed/live-1",
	}, 0), &room)
	if room.Status != "scheduled" || room.HostName == "" || !room.Embeddable {
		t.Fatalf("bad room: %+v", room)
	}

	// Guests can browse the schedule.
	e.must("GET", "/api/v1/live", "", nil, 0)

	// A fan asks to be reminded; the host cannot remind himself.
	var reminder struct {
		Reminded      bool  `json:"reminded"`
		ReminderCount int64 `json:"reminder_count"`
	}
	e.decode(e.must("POST", "/api/v1/live/"+itoa(room.ID)+"/reminder", fan, nil, 0), &reminder)
	if !reminder.Reminded || reminder.ReminderCount != 1 {
		t.Fatalf("reminder = %+v", reminder)
	}
	e.must("POST", "/api/v1/live/"+itoa(room.ID)+"/reminder", host, nil, 40002)

	// Chat stays closed until the host goes on air.
	e.must("POST", "/api/v1/live/"+itoa(room.ID)+"/messages", fan, map[string]any{"content": "hi"}, 40901)

	e.must("POST", "/api/v1/live/"+itoa(room.ID)+"/start", host, nil, 0)

	// The fan gets a live notification pointing at the room.
	var notes struct {
		Items []struct {
			Type string `json:"type"`
			URL  string `json:"url"`
		} `json:"items"`
	}
	e.decode(e.must("GET", "/api/v1/notifications", fan, nil, 0), &notes)
	found := false
	for _, n := range notes.Items {
		if n.Type == "live" && n.URL == "/live/"+itoa(room.ID) {
			found = true
		}
	}
	if !found {
		t.Fatalf("no live notification: %+v", notes.Items)
	}

	var msg struct {
		Content  string `json:"content"`
		Username string `json:"username"`
	}
	e.decode(e.must("POST", "/api/v1/live/"+itoa(room.ID)+"/messages", fan, map[string]any{"content": "great stream"}, 0), &msg)
	if msg.Username != "fan" || msg.Content == "" {
		t.Fatalf("message = %+v", msg)
	}

	var listed struct {
		Items []struct {
			Content string `json:"content"`
		} `json:"items"`
	}
	e.decode(e.must("GET", "/api/v1/live/"+itoa(room.ID)+"/messages", "", nil, 0), &listed)
	if len(listed.Items) != 1 {
		t.Fatalf("messages = %+v", listed.Items)
	}

	var ended liveLite
	e.decode(e.must("POST", "/api/v1/live/"+itoa(room.ID)+"/end", host, nil, 0), &ended)
	if ended.Status != "ended" {
		t.Fatalf("status = %s", ended.Status)
	}
	// One room per host on air, and ended rooms are closed for edits.
	e.must("PATCH", "/api/v1/live/"+itoa(room.ID), host, map[string]any{"title": "late edit"}, 40901)
}

// TestLiveGuards checks ownership, URL scheme filtering and the one-on-air rule.
func TestLiveGuards(t *testing.T) {
	e := newEnv(t)
	e.install()
	host := e.registerUser("hostx", "hostx@example.com")
	other := e.registerUser("otherx", "otherx@example.com")

	e.must("POST", "/api/v1/live", host, map[string]any{
		"title": "Bad scheme", "embed_url": "javascript:alert(1)",
	}, 40002)

	var room liveLite
	e.decode(e.must("POST", "/api/v1/live", host, map[string]any{
		"title": "Room one", "provider": "youtube", "embed_url": "https://www.youtube.com/embed/abc",
	}, 0), &room)
	e.must("POST", "/api/v1/live/"+itoa(room.ID)+"/start", other, nil, 40301)
	e.must("POST", "/api/v1/live/"+itoa(room.ID)+"/start", host, nil, 0)
	// A second simultaneous room is rejected.
	e.must("POST", "/api/v1/live", host, map[string]any{"title": "Room two"}, 40901)
	// Viewers are counted per room.
	var joined struct {
		ViewerCount int64 `json:"viewer_count"`
	}
	e.decode(e.must("POST", "/api/v1/live/"+itoa(room.ID)+"/join", other, nil, 0), &joined)
	if joined.ViewerCount < 1 {
		t.Fatalf("viewer_count = %d", joined.ViewerCount)
	}
}
