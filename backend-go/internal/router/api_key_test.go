package router_test

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func (e *env) doKey(method, path, key string, body any) envelope {
	e.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			e.t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", key)
	rec := httptest.NewRecorder()
	e.engine.ServeHTTP(rec, req)
	var env envelope
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	return env
}

// TestAPIKeys covers token minting, scope enforcement, the staff-gate refusal
// and revocation.
func TestAPIKeys(t *testing.T) {
	e := newEnv(t)
	e.install()
	user := e.registerUser("apiuser", "apiuser@example.com")

	var created struct {
		ID  uint64 `json:"id"`
		Key string `json:"key"`
	}
	e.decode(e.must("POST", "/api/v1/me/api-keys", user, map[string]any{
		"name": "publisher", "scopes": []string{"post.create"},
	}, 0), &created)
	if created.Key == "" || created.ID == 0 {
		t.Fatalf("no plaintext key returned: %+v", created)
	}

	// The key works in place of a bearer token, within its scope.
	if env := e.doKey("POST", "/api/v1/posts", created.Key, map[string]any{
		"title": "Posted by a token", "content_html": "<p>token</p>", "status": "published",
	}); env.Code != 0 {
		t.Fatalf("scoped post failed: %d %s", env.Code, env.Message)
	}
	if env := e.doKey("GET", "/api/v1/me", created.Key, nil); env.Code != 0 {
		t.Fatalf("me failed: %d %s", env.Code, env.Message)
	}
	// Staff surfaces stay interactive-only.
	if env := e.doKey("GET", "/api/v1/admin/dashboard", created.Key, nil); env.Code != 40301 {
		t.Fatalf("admin reachable with key: %d", env.Code)
	}

	// A token with no scopes cannot write.
	var readOnly struct {
		Key string `json:"key"`
	}
	e.decode(e.must("POST", "/api/v1/me/api-keys", user, map[string]any{"name": "read-only"}, 0), &readOnly)
	if env := e.doKey("POST", "/api/v1/posts", readOnly.Key, map[string]any{
		"title": "Should fail", "content_html": "<p>x</p>", "status": "published",
	}); env.Code != 40301 {
		t.Fatalf("unscoped token wrote: %d", env.Code)
	}
	// Reads are still fine.
	if env := e.doKey("GET", "/api/v1/posts", readOnly.Key, nil); env.Code != 0 {
		t.Fatalf("read with unscoped token failed: %d", env.Code)
	}

	// Revocation takes effect immediately.
	e.must("DELETE", "/api/v1/me/api-keys/"+itoa(created.ID), user, nil, 0)
	if env := e.doKey("GET", "/api/v1/me", created.Key, nil); env.Code != 40101 {
		t.Fatalf("revoked key still works: %d", env.Code)
	}

	// Another member cannot revoke someone else's token.
	var other struct {
		ID uint64 `json:"id"`
	}
	e.decode(e.must("POST", "/api/v1/me/api-keys", user, map[string]any{"name": "keep"}, 0), &other)
	stranger := e.registerUser("stranger", "stranger@example.com")
	e.must("DELETE", "/api/v1/me/api-keys/"+itoa(other.ID), stranger, nil, 40401)
}
