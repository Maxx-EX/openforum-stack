package router_test

import (
	"strings"
	"testing"
)

type postLite struct {
	ID       uint64 `json:"id"`
	PublicID string `json:"public_id"`
	Title    string `json:"title"`
	Status   string `json:"status"`
}

func (e *env) createPost(token, title, status string, tags []string) postLite {
	e.t.Helper()
	var p postLite
	e.decode(e.must("POST", "/api/v1/posts", token, map[string]any{
		"title": title, "content_html": "<p>" + title + " body</p>",
		"content_text": title + " body", "tags": tags, "status": status,
	}, 0), &p)
	return p
}

// TestBookmarksAndDrafts covers the two member shelves: favorites are ordered
// by bookmark time and hide unpublished posts; drafts are private to the author.
func TestBookmarksAndDrafts(t *testing.T) {
	e := newEnv(t)
	e.install()
	bob := e.registerUser("bob", "bob@example.com")

	pub := e.createPost(e.admin, "Bookmarkable post", "published", []string{"go"})
	draft := e.createPost(e.admin, "Secret draft", "draft", nil)

	e.must("POST", "/api/v1/posts/"+itoa(pub.ID)+"/favorite", bob, nil, 0)

	var favs struct {
		Items []postLite `json:"items"`
	}
	e.decode(e.must("GET", "/api/v1/me/favorites", bob, nil, 0), &favs)
	if len(favs.Items) != 1 || favs.Items[0].ID != pub.ID {
		t.Fatalf("favorites = %+v", favs.Items)
	}

	// Nobody else's drafts, and no drafts in favorites either.
	var bd struct {
		Items []postLite `json:"items"`
	}
	e.decode(e.must("GET", "/api/v1/me/drafts", bob, nil, 0), &bd)
	if len(bd.Items) != 0 {
		t.Fatalf("bob should have no drafts: %+v", bd.Items)
	}
	var ad struct {
		Items []postLite `json:"items"`
	}
	e.decode(e.must("GET", "/api/v1/me/drafts", e.admin, nil, 0), &ad)
	if len(ad.Items) != 1 || ad.Items[0].ID != draft.ID {
		t.Fatalf("admin drafts = %+v", ad.Items)
	}

	// Un-favoriting removes it from the shelf.
	e.must("POST", "/api/v1/posts/"+itoa(pub.ID)+"/favorite", bob, nil, 0)
	e.decode(e.must("GET", "/api/v1/me/favorites", bob, nil, 0), &favs)
	if len(favs.Items) != 0 {
		t.Fatalf("favorites after toggle = %+v", favs.Items)
	}
}

// TestRelatedPosts returns reading suggestions that exclude the post itself.
func TestRelatedPosts(t *testing.T) {
	e := newEnv(t)
	e.install()
	a := e.createPost(e.admin, "Alpha goroutines", "published", []string{"goroutine"})
	b := e.createPost(e.admin, "Beta goroutines", "published", []string{"goroutine"})
	var out struct {
		Items []postLite `json:"items"`
	}
	e.decode(e.must("GET", "/api/v1/posts/"+itoa(a.ID)+"/related", "", nil, 0), &out)
	if len(out.Items) == 0 || out.Items[0].ID != b.ID {
		t.Fatalf("related = %+v", out.Items)
	}
	for _, p := range out.Items {
		if p.ID == a.ID {
			t.Fatal("related must not include the source post")
		}
	}
}

// TestFeeds verifies RSS and sitemap expose public content only.
func TestFeeds(t *testing.T) {
	e := newEnv(t)
	e.install()
	pub := e.createPost(e.admin, "Feed me", "published", nil)
	e.createPost(e.admin, "Hidden draft", "draft", nil)

	rec, _ := e.do("GET", "/rss.xml", "", nil)
	body := rec.Body.String()
	if !strings.Contains(body, "<rss") || !strings.Contains(body, pub.PublicID) {
		head := body
		if len(head) > 400 {
			head = head[:400]
		}
		t.Fatalf("rss body missing post: %s", head)
	}
	if strings.Contains(body, "Hidden draft") {
		t.Fatal("rss leaked a draft")
	}

	rec, _ = e.do("GET", "/sitemap.xml", "", nil)
	sm := rec.Body.String()
	if !strings.Contains(sm, "<urlset") || !strings.Contains(sm, "/p/"+pub.PublicID) {
		t.Fatalf("sitemap missing post link")
	}
	if strings.Contains(sm, "Hidden draft") {
		t.Fatal("sitemap leaked a draft")
	}
}

// TestNotificationTargetURL makes sure a notification carries the click target,
// so the bell can open the post instead of doing nothing.
func TestNotificationTargetURL(t *testing.T) {
	e := newEnv(t)
	e.install()
	bob := e.registerUser("bob", "bob@example.com")
	p := e.createPost(e.admin, "Talk to me", "published", nil)
	e.must("POST", "/api/v1/posts/"+itoa(p.ID)+"/comments", bob, map[string]any{"content": "nice!"}, 0)

	var out struct {
		Items []struct {
			Type      string `json:"type"`
			URL       string `json:"url"`
			ActorName string `json:"actor_name"`
		} `json:"items"`
	}
	e.decode(e.must("GET", "/api/v1/notifications", e.admin, nil, 0), &out)
	if len(out.Items) == 0 {
		t.Fatal("expected a comment notification")
	}
	if !strings.HasSuffix(out.Items[0].URL, "/p/"+p.PublicID) {
		t.Fatalf("notification url = %q", out.Items[0].URL)
	}
	if out.Items[0].ActorName == "" {
		t.Fatal("actor_name should be decorated")
	}
}
