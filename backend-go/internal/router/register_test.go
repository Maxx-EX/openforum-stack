package router_test

import (
	"net/http"
	"net/url"
	"testing"
)

// A taken username must come back as a field-specific conflict, not a generic
// "conflict" line that the UI can only render as an unexplained red error.
func TestRegisterConflictIsSpecific(t *testing.T) {
	e := newEnv(t)
	e.install()
	e.registerUser("alice", "alice@example.com")

	env := e.must(http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"username":    "alice",
		"email":       "other@example.com",
		"password":    "Passw0rd!2345",
		"agree_terms": true,
	}, 40902)
	if env.Message != "username is already taken" {
		t.Fatalf("unexpected message: %q", env.Message)
	}

	e.registerUser("bob", "bob@example.com")
	env = e.must(http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"username":    "bobby",
		"email":       "bob@example.com",
		"password":    "Passw0rd!2345",
		"agree_terms": true,
	}, 40902)
	if env.Message != "email is already registered" {
		t.Fatalf("unexpected message: %q", env.Message)
	}
}

func TestUsernameAvailability(t *testing.T) {
	e := newEnv(t)
	e.install()
	e.registerUser("carol", "carol@example.com")

	cases := []struct {
		name string
		ok   bool
		want string
	}{
		{"dave", true, ""},
		{"carol", false, "taken"},
		{"CAROL", false, "taken"},
		{"ab", false, "too_short"},
		{"bad name!", false, "invalid_characters"},
	}
	for _, c := range cases {
		env := e.must(http.MethodGet, "/api/v1/auth/available?username="+url.QueryEscape(c.name), "", nil, 0)
		var got struct {
			Available bool   `json:"available"`
			Reason    string `json:"reason"`
		}
		e.decode(env, &got)
		if got.Available != c.ok || got.Reason != c.want {
			t.Fatalf("%s: got %v/%q want %v/%q", c.name, got.Available, got.Reason, c.ok, c.want)
		}
	}
}
