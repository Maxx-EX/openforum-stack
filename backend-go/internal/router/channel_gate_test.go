package router_test

import (
	"testing"
)

// TestChannelCreateGate 盯住「10 万粉才能开频道」这条硬门槛：
// 普通新用户必须被 403 拦住且带上还差多少粉丝的明细，站内员工则直接放行。
func TestChannelCreateGate(t *testing.T) {
	e := newEnv(t)
	e.install()

	userTok := e.registerUser("gateuser", "gate@example.com")

	var req struct {
		RequiredFollowers int  `json:"required_followers"`
		Followers         int  `json:"followers"`
		Allowed           bool `json:"allowed"`
		Staff             bool `json:"staff"`
	}
	e.decode(e.must("GET", "/api/v1/channels/requirements", userTok, nil, 0), &req)
	if req.RequiredFollowers != 100000 {
		t.Fatalf("required_followers = %d, want 100000", req.RequiredFollowers)
	}
	if req.Allowed || req.Staff {
		t.Fatalf("fresh user must not be allowed: %+v", req)
	}

	body := map[string]any{"name": "Too Early", "slug": "too-early", "visibility": "public"}
	e.must("POST", "/api/v1/channels", userTok, body, 40301)

	// 员工（管理员）绕过门槛，能正常建频道。
	e.must("POST", "/api/v1/channels", e.admin, map[string]any{
		"name": "Staff Channel", "slug": "staff-channel", "visibility": "public",
	}, 0)

	var mine []struct {
		Slug string `json:"slug"`
	}
	e.decode(e.must("GET", "/api/v1/channels/mine", e.admin, nil, 0), &mine)
	if len(mine) != 1 || mine[0].Slug != "staff-channel" {
		t.Fatalf("admin channels = %+v", mine)
	}
}
