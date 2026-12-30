package router_test

import "testing"

type collectionLite struct {
	ID        uint64 `json:"id"`
	Slug      string `json:"slug"`
	Title     string `json:"title"`
	PostCount int64  `json:"post_count"`
	IsOwner   bool   `json:"is_owner"`
	Items     []struct {
		ID    uint64 `json:"id"`
		Title string `json:"title"`
	} `json:"items"`
}

// TestCollections covers the curator flow: create a series, collect own posts
// in order, refuse someone else's post, and keep private shelves private.
func TestCollections(t *testing.T) {
	e := newEnv(t)
	e.install()
	curator := e.registerUser("curator", "curator@example.com")
	visitor := e.registerUser("visitor", "visitor@example.com")

	first := e.createPost(curator, "Series part one", "published", []string{"series"})
	second := e.createPost(curator, "Series part two", "published", []string{"series"})
	foreign := e.createPost(e.admin, "Someone else's post", "published", nil)

	var col collectionLite
	e.decode(e.must("POST", "/api/v1/collections", curator, map[string]any{
		"title": "Building OpenForum",
		"summary": "从零到一的连载",
	}, 0), &col)
	if col.Slug == "" || !col.IsOwner {
		t.Fatalf("bad collection: %+v", col)
	}

	e.must("POST", "/api/v1/collections/"+itoa(col.ID)+"/items", curator, map[string]any{"post_id": first.ID}, 0)
	e.must("POST", "/api/v1/collections/"+itoa(col.ID)+"/items", curator, map[string]any{"post_id": second.ID}, 0)
	// Duplicates and other people's posts are refused.
	e.must("POST", "/api/v1/collections/"+itoa(col.ID)+"/items", curator, map[string]any{"post_id": first.ID}, 40901)
	e.must("POST", "/api/v1/collections/"+itoa(col.ID)+"/items", curator, map[string]any{"post_id": foreign.ID}, 40301)
	// A stranger cannot edit the series at all.
	e.must("PATCH", "/api/v1/collections/"+itoa(col.ID), visitor, map[string]any{"title": "hijacked"}, 40301)

	var detail collectionLite
	e.decode(e.must("GET", "/api/v1/collections/"+col.Slug, "", nil, 0), &detail)
	if len(detail.Items) != 2 || detail.Items[0].Title != "Series part one" || detail.PostCount != 2 {
		t.Fatalf("detail = %+v", detail)
	}

	// Reorder, then read back.
	e.must("PATCH", "/api/v1/collections/"+itoa(col.ID)+"/order", curator, map[string]any{
		"post_ids": []uint64{second.ID, first.ID},
	}, 0)
	e.decode(e.must("GET", "/api/v1/collections/"+col.Slug, "", nil, 0), &detail)
	if detail.Items[0].Title != "Series part two" {
		t.Fatalf("reorder failed: %+v", detail.Items)
	}

	e.must("DELETE", "/api/v1/collections/"+itoa(col.ID)+"/items/"+itoa(second.ID), curator, nil, 0)
	e.decode(e.must("GET", "/api/v1/collections/"+col.Slug, "", nil, 0), &detail)
	if len(detail.Items) != 1 || detail.PostCount != 1 {
		t.Fatalf("after removal: %+v", detail)
	}

	// Private shelf: owners only.
	e.must("PATCH", "/api/v1/collections/"+itoa(col.ID), curator, map[string]any{
		"title": "Building OpenForum", "visibility": "private",
	}, 0)
	e.must("GET", "/api/v1/collections/"+col.Slug, visitor, nil, 40301)
	e.must("GET", "/api/v1/collections/"+col.Slug, curator, nil, 0)

	var list struct {
		Items []collectionLite `json:"items"`
	}
	e.decode(e.must("GET", "/api/v1/collections", "", nil, 0), &list)
	if len(list.Items) != 0 {
		t.Fatalf("private collections leaked into the public list: %+v", list.Items)
	}
}
