package router_test

import (
	"fmt"
	"testing"
)

// TestMarketplacePaidPost covers the whole seller→buyer path: a paid listing
// hides the post body, a second user must purchase before reading it, and a
// free listing is granted inline without a payment step.
func TestMarketplacePaidPost(t *testing.T) {
	e := newEnv(t)
	e.install()

	// A second account buys from the seller (the admin).
	buyer := e.registerUser("buyer", "buyer@example.com")

	var post struct {
		ID       uint64 `json:"id"`
		PublicID string `json:"public_id"`
	}
	e.decode(e.must("POST", "/api/v1/posts", e.admin, map[string]any{
		"title":        "Premium deep dive",
		"content_html": "<p>Only subscribers should read this paragraph.</p>",
		"status":       "published",
	}, 0), &post)

	var listing struct {
		ID       uint64 `json:"id"`
		PublicID string `json:"public_id"`
	}
	e.decode(e.must("POST", "/api/v1/marketplace/listings", e.admin, map[string]any{
		"kind": "post", "target_id": post.ID, "price_cents": 990,
	}, 0), &listing)
	if listing.ID == 0 {
		t.Fatal("listing id is zero")
	}

	// Public catalogue lists it.
	var catalogue struct {
		Items []struct {
			ID    uint64 `json:"id"`
			Title string `json:"title"`
		} `json:"items"`
	}
	e.decode(e.must("GET", "/api/v1/marketplace/listings", "", nil, 0), &catalogue)
	if len(catalogue.Items) != 1 || catalogue.Items[0].ID != listing.ID {
		t.Fatalf("catalogue = %+v", catalogue.Items)
	}

	// Anonymous and non-buyers get a locked body with a paywall card.
	locked := e.must("GET", "/api/v1/posts/"+post.PublicID, "", nil, 0)
	var lockedPost struct {
		Locked      bool   `json:"locked"`
		ContentHTML string `json:"content_html"`
		Paywall     *struct {
			ListingID  uint64 `json:"listing_id"`
			PriceCents int64  `json:"price_cents"`
			SellerName string `json:"seller_name"`
		} `json:"paywall"`
	}
	e.decode(locked, &lockedPost)
	if !lockedPost.Locked || lockedPost.ContentHTML != "" || lockedPost.Paywall == nil {
		t.Fatalf("post should be locked, got %+v", lockedPost)
	}
	if lockedPost.Paywall.PriceCents != 990 {
		t.Fatalf("paywall price = %d", lockedPost.Paywall.PriceCents)
	}

	// Seller still sees their own content.
	var own struct {
		Locked      bool   `json:"locked"`
		ContentHTML string `json:"content_html"`
	}
	e.decode(e.must("GET", "/api/v1/posts/"+post.PublicID, e.admin, nil, 0), &own)
	if own.Locked || own.ContentHTML == "" {
		t.Fatal("seller must always see their own post body")
	}

	// Purchase creates a pending order, then manual payment fulfils it.
	var order struct {
		OrderNo     string `json:"order_no"`
		AmountCents int64  `json:"amount_cents"`
		Status      string `json:"status"`
	}
	e.decode(e.must("POST", fmt.Sprintf("/api/v1/marketplace/listings/%d/purchase", listing.ID), buyer, nil, 0), &order)
	if order.OrderNo == "" || order.AmountCents != 990 {
		t.Fatalf("order = %+v", order)
	}
	// Retrying before paying resumes the same order instead of duplicating it.
	var again struct {
		OrderNo string `json:"order_no"`
	}
	e.decode(e.must("POST", fmt.Sprintf("/api/v1/marketplace/listings/%d/purchase", listing.ID), buyer, nil, 0), &again)
	if again.OrderNo != order.OrderNo {
		t.Fatalf("retry created a second order: %s vs %s", again.OrderNo, order.OrderNo)
	}

	e.must("POST", "/api/v1/marketplace/orders/"+order.OrderNo+"/pay", buyer, map[string]any{"provider": "manual"}, 0)

	// Admin confirms the transfer.
	e.must("POST", "/api/v1/admin/orders/"+order.OrderNo+"/paid", e.admin, nil, 0)

	var unlocked struct {
		Locked      bool   `json:"locked"`
		ContentHTML string `json:"content_html"`
	}
	e.decode(e.must("GET", "/api/v1/posts/"+post.PublicID, buyer, nil, 0), &unlocked)
	if unlocked.Locked || unlocked.ContentHTML == "" {
		t.Fatalf("buyer should read the post after payment, got %+v", unlocked)
	}

	// Entitlements and seller stats reflect the sale.
	var ents struct {
		Items []struct {
			ID uint64 `json:"id"`
		} `json:"items"`
	}
	e.decode(e.must("GET", "/api/v1/marketplace/entitlements", buyer, nil, 0), &ents)
	if len(ents.Items) != 1 {
		t.Fatalf("entitlements = %+v", ents.Items)
	}
	var stats struct {
		Listings int64 `json:"listings"`
		Sales    int64 `json:"sales"`
		Revenue  int64 `json:"revenue_cents"`
	}
	e.decode(e.must("GET", "/api/v1/marketplace/stats", e.admin, nil, 0), &stats)
	if stats.Sales != 1 || stats.Revenue != 990 {
		t.Fatalf("seller stats = %+v", stats)
	}

	// Once owned, buying again is a conflict.
	e.must("POST", fmt.Sprintf("/api/v1/marketplace/listings/%d/purchase", listing.ID), buyer, nil, 40901)

	// Only the seller may archive their listing.
	e.must("DELETE", fmt.Sprintf("/api/v1/marketplace/listings/%d", listing.ID), buyer, nil, 40301)
	e.must("DELETE", fmt.Sprintf("/api/v1/marketplace/listings/%d", listing.ID), e.admin, nil, 0)
}

// TestMarketplaceFreeListingIsInstant guards the zero-price path: no payment
// step and immediate access.
func TestMarketplaceFreeListingIsInstant(t *testing.T) {
	e := newEnv(t)
	e.install()

	var post struct {
		ID       uint64 `json:"id"`
		PublicID string `json:"public_id"`
	}
	e.decode(e.must("POST", "/api/v1/posts", e.admin, map[string]any{
		"title": "Free sample", "content_html": "<p>free</p>", "status": "published",
	}, 0), &post)

	var listing struct {
		ID uint64 `json:"id"`
	}
	e.decode(e.must("POST", "/api/v1/marketplace/listings", e.admin, map[string]any{
		"kind": "post", "target_id": post.ID, "price_cents": 0,
	}, 0), &listing)

	buyer := e.registerUser("guest2", "guest2@example.com")
	var order struct {
		Status string `json:"status"`
	}
	e.decode(e.must("POST", fmt.Sprintf("/api/v1/marketplace/listings/%d/purchase", listing.ID), buyer, nil, 0), &order)
	if order.Status != "paid" {
		t.Fatalf("free listing should be fulfilled inline, got %q", order.Status)
	}
	var unlocked struct {
		Locked bool `json:"locked"`
	}
	e.decode(e.must("GET", "/api/v1/posts/"+post.PublicID, buyer, nil, 0), &unlocked)
	if unlocked.Locked {
		t.Fatal("free listing must unlock immediately")
	}
}

// TestMarketplaceRequiresOwnership keeps the catalogue honest: nobody can sell
// content they do not own.
func TestMarketplaceRequiresOwnership(t *testing.T) {
	e := newEnv(t)
	e.install()

	var post struct {
		ID uint64 `json:"id"`
	}
	e.decode(e.must("POST", "/api/v1/posts", e.admin, map[string]any{
		"title": "Admin only", "content_html": "<p>x</p>", "status": "published",
	}, 0), &post)

	mallory := e.registerUser("mallory", "mallory@example.com")

	e.must("POST", "/api/v1/marketplace/listings", mallory, map[string]any{
		"kind": "post", "target_id": post.ID, "price_cents": 100,
	}, 40301)
}
