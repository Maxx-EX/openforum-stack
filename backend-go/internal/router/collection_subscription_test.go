package router_test

import (
	"strings"
	"testing"
)

type subscribedCollection struct {
	Slug        string `json:"slug"`
	Subscribed  bool   `json:"subscribed"`
	Subscribers int64  `json:"subscriber_count"`
}

// TestCollectionSubscriptions covers following a series: the flag is per
// viewer, the count is public, and a new entry fans out one notification.
func TestCollectionSubscriptions(t *testing.T) {
	e := newEnv(t)
	e.install()
	curator := e.registerUser("serialist", "serialist@example.com")
	reader := e.registerUser("reader", "reader@example.com")

	first := e.createPost(curator, "Episode one", "published", nil)
	var col collectionLite
	e.decode(e.must("POST", "/api/v1/collections", curator, map[string]any{"title": "Weekly Notes"}, 0), &col)
	e.must("POST", "/api/v1/collections/"+itoa(col.ID)+"/items", curator, map[string]any{"post_id": first.ID}, 0)

	// Anonymous view carries a count but no personal flag.
	var pub subscribedCollection
	e.decode(e.must("GET", "/api/v1/collections/"+col.Slug, "", nil, 0), &pub)
	if pub.Subscribed || pub.Subscribers != 0 {
		t.Fatalf("anonymous view = %+v", pub)
	}

	e.must("POST", "/api/v1/collections/"+col.Slug+"/subscribe", reader, nil, 0)
	e.decode(e.must("GET", "/api/v1/collections/"+col.Slug, reader, nil, 0), &pub)
	if !pub.Subscribed || pub.Subscribers != 1 {
		t.Fatalf("subscribed view = %+v", pub)
	}
	// Subscribing twice is idempotent.
	e.must("POST", "/api/v1/collections/"+col.Slug+"/subscribe", reader, nil, 0)

	var mine struct {
		Items []subscribedCollection `json:"items"`
	}
	e.decode(e.must("GET", "/api/v1/me/collection-subscriptions", reader, nil, 0), &mine)
	if len(mine.Items) != 1 || mine.Items[0].Slug != col.Slug {
		t.Fatalf("my subscriptions = %+v", mine.Items)
	}

	// A new entry notifies the follower.
	second := e.createPost(curator, "Episode two", "published", nil)
	e.must("POST", "/api/v1/collections/"+itoa(col.ID)+"/items", curator, map[string]any{"post_id": second.ID}, 0)
	var notes struct {
		Items []struct {
			Type string `json:"type"`
		} `json:"items"`
	}
	e.decode(e.must("GET", "/api/v1/notifications", reader, nil, 0), &notes)
	if len(notes.Items) == 0 || notes.Items[0].Type != "collection" {
		t.Fatalf("notifications = %+v", notes.Items)
	}

	e.must("DELETE", "/api/v1/collections/"+col.Slug+"/subscribe", reader, nil, 0)
	e.decode(e.must("GET", "/api/v1/collections/"+col.Slug, reader, nil, 0), &pub)
	if pub.Subscribed || pub.Subscribers != 0 {
		t.Fatalf("after unsubscribe = %+v", pub)
	}
	// Missing series is a 404, not a 500.
	e.must("POST", "/api/v1/collections/no-such-series/subscribe", reader, nil, 40401)
}

// TestCollectionFeed checks a series can be followed from an RSS reader and
// that a private shelf does not leak through the feed.
func TestCollectionFeed(t *testing.T) {
	e := newEnv(t)
	e.install()
	author := e.registerUser("feeder", "feeder@example.com")
	first := e.createPost(author, "Feed entry one", "published", nil)

	var col collectionLite
	e.decode(e.must("POST", "/api/v1/collections", author, map[string]any{"title": "Feed Series"}, 0), &col)
	e.must("POST", "/api/v1/collections/"+itoa(col.ID)+"/items", author, map[string]any{"post_id": first.ID}, 0)

	rec, _ := e.do("GET", "/api/v1/collections/"+col.Slug+"/feed.xml", "", nil)
	body := rec.Body.String()
	if !strings.Contains(body, "<rss") || !strings.Contains(body, first.PublicID) || !strings.Contains(body, "Feed Series") {
		t.Fatalf("feed body = %s", body)
	}

	var priv collectionLite
	e.decode(e.must("POST", "/api/v1/collections", author, map[string]any{"title": "Private Shelf", "visibility": "private"}, 0), &priv)
	rec, _ = e.do("GET", "/api/v1/collections/"+priv.Slug+"/feed.xml", "", nil)
	if rec.Code != 404 {
		t.Fatalf("private feed leaked: %d", rec.Code)
	}
}
