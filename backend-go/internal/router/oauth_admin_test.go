package router_test

import "testing"

// TestOAuthAdminConfigure saves a provider from the console and checks the
// login page immediately sees it, without a restart. Secrets must come back as
// the shared mask, never in clear text.
func TestOAuthAdminConfigure(t *testing.T) {
	e := newEnv(t)
	e.install()

	var cfg struct {
		Enabled   bool `json:"enabled"`
		Providers []struct {
			Key          string `json:"key"`
			Configured   bool   `json:"configured"`
			ClientSecret string `json:"client_secret"`
			CallbackURL  string `json:"callback_url"`
		} `json:"providers"`
	}
	e.decode(e.must("GET", "/api/v1/admin/oauth", e.admin, nil, 0), &cfg)
	if len(cfg.Providers) < 4 {
		t.Fatalf("expected at least 4 presets, got %d", len(cfg.Providers))
	}

	e.decode(e.must("POST", "/api/v1/admin/oauth/configure", e.admin, map[string]any{
		"enabled": true, "provider": "github", "provider_enabled": true,
		"client_id": "client-abc", "client_secret": "shhh-secret",
	}, 0), &cfg)
	var gh struct {
		Configured   bool   `json:"configured"`
		ClientSecret string `json:"client_secret"`
		Enabled      bool   `json:"enabled"`
	}
	for _, p := range cfg.Providers {
		if p.Key == "github" {
			gh.Configured, gh.ClientSecret = p.Configured, p.ClientSecret
			gh.Enabled = func() bool { return false }()
		}
	}
	if !gh.Configured || gh.ClientSecret == "shhh-secret" || gh.ClientSecret != "••••••••" {
		t.Fatalf("secret must be masked and flagged configured: %+v", gh)
	}

	var providers []struct {
		Name string `json:"name"`
	}
	e.decode(e.must("GET", "/api/v1/oauth/providers", "", nil, 0), &providers)
	if len(providers) != 1 || providers[0].Name != "github" {
		t.Fatalf("enabled providers = %+v", providers)
	}
}
