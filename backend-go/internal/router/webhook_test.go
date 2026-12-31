package router_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestWebhooks covers the full loop: create with secret, receive a signed
// delivery when a post is published, list history, then kill the endpoint.
func TestWebhooks(t *testing.T) {
	e := newEnv(t)
	e.install()
	author := e.registerUser("hooker", "hooker@example.com")

	type captured struct {
		signature string
		event     string
		body      []byte
	}
	got := make(chan captured, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- captured{
			signature: r.Header.Get("X-OpenForum-Signature"),
			event:     r.Header.Get("X-OpenForum-Event"),
			body:      body,
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	var created struct {
		Secret  string `json:"secret"`
		Webhook struct {
			ID     uint64 `json:"id"`
			Events string `json:"events"`
			Active bool   `json:"active"`
		} `json:"webhook"`
	}
	e.decode(e.must("POST", "/api/v1/me/webhooks", author, map[string]any{
		"url": srv.URL, "events": []string{"post.published"},
	}, 0), &created)
	if created.Secret == "" || !created.Webhook.Active {
		t.Fatalf("bad webhook: %+v", created)
	}

	// A published post must produce one signed delivery.
	e.createPost(author, "Webhook trigger", "published", nil)
	select {
	case c := <-got:
		mac := hmac.New(sha256.New, []byte(created.Secret))
		mac.Write(c.body)
		want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if c.signature != want {
			t.Fatalf("signature mismatch: %q vs %q", c.signature, want)
		}
		if c.event != "post.published" {
			t.Fatalf("event = %q", c.event)
		}
		var payload map[string]any
		if err := json.Unmarshal(c.body, &payload); err != nil || payload["event"] != "post.published" {
			t.Fatalf("payload = %s", c.body)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("no webhook delivery arrived")
	}

	// Delivery history records the success.
	deadline := time.Now().Add(5 * time.Second)
	var ok bool
	for time.Now().Before(deadline) && !ok {
		var dl struct {
			Items []struct {
				Status  string `json:"status"`
				Attempts int   `json:"attempts"`
			} `json:"items"`
		}
		e.decode(e.must("GET", "/api/v1/me/webhooks/"+itoa(created.Webhook.ID)+"/deliveries", author, nil, 0), &dl)
		for _, it := range dl.Items {
			if it.Status == "success" {
				ok = true
			}
		}
		if !ok {
			time.Sleep(150 * time.Millisecond)
		}
	}
	if !ok {
		t.Fatal("delivery never marked success")
	}

	// Test ping goes out immediately.
	e.must("POST", "/api/v1/me/webhooks/"+itoa(created.Webhook.ID)+"/test", author, nil, 0)

	// Unknown events and non-http schemes are refused.
	e.must("POST", "/api/v1/me/webhooks", author, map[string]any{
		"url": srv.URL, "events": []string{"nope.event"},
	}, 40002)
	e.must("POST", "/api/v1/me/webhooks", author, map[string]any{
		"url": "ftp://example.com/hook", "events": []string{"post.published"},
	}, 40002)

	// Someone else cannot touch it.
	stranger := e.registerUser("notmine", "notmine@example.com")
	e.must("DELETE", "/api/v1/me/webhooks/"+itoa(created.Webhook.ID), stranger, nil, 40401)
	e.must("DELETE", "/api/v1/me/webhooks/"+itoa(created.Webhook.ID), author, nil, 0)
}
