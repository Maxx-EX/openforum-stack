package router_test

import "testing"

// TestTagPreferences follow/mute round trip: one row per user+tag, both flags
// persisted, empty tag rejected, and clearing both flags deletes the row.
func TestTagPreferences(t *testing.T) {
	e := newEnv(t)
	e.install()
	tok := e.registerUser("tagfan", "tagfan@example.com")

	e.must("POST", "/api/v1/me/tag-preferences", tok, map[string]any{
		"tag": "golang", "following": true, "muted": false,
	}, 0)

	var rows []struct {
		Tag       string `json:"tag"`
		Following bool   `json:"following"`
		Muted     bool   `json:"muted"`
	}
	e.decode(e.must("GET", "/api/v1/me/tag-preferences", tok, nil, 0), &rows)
	if len(rows) != 1 || rows[0].Tag != "golang" || !rows[0].Following || rows[0].Muted {
		t.Fatalf("after follow: %+v", rows)
	}

	e.must("POST", "/api/v1/me/tag-preferences", tok, map[string]any{
		"tag": "#golang", "following": false, "muted": true,
	}, 0)
	e.decode(e.must("GET", "/api/v1/me/tag-preferences", tok, nil, 0), &rows)
	if len(rows) != 1 || rows[0].Tag != "golang" || rows[0].Following || !rows[0].Muted {
		t.Fatalf("after mute: %+v", rows)
	}

	e.must("POST", "/api/v1/me/tag-preferences", tok, map[string]any{
		"tag": "", "following": true,
	}, 40002)

	e.must("POST", "/api/v1/me/tag-preferences", tok, map[string]any{
		"tag": "golang", "following": false, "muted": false,
	}, 0)
	e.decode(e.must("GET", "/api/v1/me/tag-preferences", tok, nil, 0), &rows)
	if len(rows) != 0 {
		t.Fatalf("row should be removed when both flags are off: %+v", rows)
	}
}
