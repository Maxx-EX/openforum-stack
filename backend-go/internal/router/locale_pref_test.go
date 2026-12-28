package router_test

import "testing"

// TestLocalePreference makes sure the interface language is stored on the
// account (so it follows the reader) and that junk is rejected.
func TestLocalePreference(t *testing.T) {
	e := newEnv(t)
	e.install()
	tok := e.registerUser("locale_user", "locale@example.com")

	var prefs struct {
		Locale string `json:"locale"`
	}
	e.decode(e.must("GET", "/api/v1/me/preferences", tok, nil, 0), &prefs)
	if prefs.Locale != "zh" {
		t.Fatalf("default locale = %q, want zh", prefs.Locale)
	}
	e.decode(e.must("PUT", "/api/v1/me/preferences", tok, map[string]any{"locale": "en"}, 0), &prefs)
	if prefs.Locale != "en" {
		t.Fatalf("saved locale = %q, want en", prefs.Locale)
	}
	e.must("PUT", "/api/v1/me/preferences", tok, map[string]any{"locale": "klingon"}, 40002)
}
