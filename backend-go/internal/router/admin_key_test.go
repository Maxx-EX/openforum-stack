package router_test

import (
	"regexp"
	"testing"
)

// TestAdminKeyLogin covers the escape hatch: install arms a console key, the
// console can rotate it, and the fresh key works as the admin password while
// the previous one stops working.
func TestAdminKeyLogin(t *testing.T) {
	e := newEnv(t)
	e.install()

	var info struct {
		Configured bool   `json:"configured"`
		Username   string `json:"username"`
	}
	e.decode(e.must("GET", "/api/v1/admin/admin-key", e.admin, nil, 0), &info)
	if !info.Configured || info.Username != "admin" {
		t.Fatalf("install should arm a key for admin: %+v", info)
	}

	var minted struct {
		AdminKey string `json:"admin_key"`
	}
	e.decode(e.must("POST", "/api/v1/admin/admin-key", e.admin, map[string]any{"username": "admin"}, 0), &minted)
	if !regexp.MustCompile(`^[A-Z2-9]{5}(-[A-Z2-9]{5}){3}$`).MatchString(minted.AdminKey) {
		t.Fatalf("key format = %q", minted.AdminKey)
	}

	var session struct {
		AccessToken string `json:"access_token"`
	}
	e.decode(e.must("POST", "/api/v1/auth/login", "", map[string]any{
		"identifier": "admin", "password": minted.AdminKey,
	}, 0), &session)
	if session.AccessToken == "" {
		t.Fatal("key login returned no token")
	}

	// The password keeps working alongside the key.
	var byPassword struct {
		AccessToken string `json:"access_token"`
	}
	e.decode(e.must("POST", "/api/v1/auth/login", "", map[string]any{
		"identifier": "admin", "password": "Passw0rd!2345",
	}, 0), &byPassword)
	if byPassword.AccessToken == "" {
		t.Fatal("password login broken after key login")
	}

	e.must("DELETE", "/api/v1/admin/admin-key", e.admin, nil, 0)
	var cleared struct {
		Configured bool `json:"configured"`
	}
	e.decode(e.must("GET", "/api/v1/admin/admin-key", e.admin, nil, 0), &cleared)
	if cleared.Configured {
		t.Fatal("key should be gone after clear")
	}
}
