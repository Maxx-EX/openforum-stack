package service

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// Marketplace: sellers put a price on existing content (a post or a channel)
// and buyers get an entitlement after the order is paid. There is no shipping,
// no stock and no native client — everything runs through the same REST API.

// ListingInput is the writable surface of a listing.
type ListingInput struct {
	Title      string `json:"title"`
	Summary    string `json:"summary"`
	CoverURL   string `json:"cover_url"`
	Kind       string `json:"kind"`
	TargetID   uint64 `json:"target_id"`
	PriceCents int64  `json:"price_cents"`
	Currency   string `json:"currency"`
	Status     string `json:"status"`
}

// ListingView decorates a listing for the API.
type ListingView struct {
	model.Listing
	SellerName   string `json:"seller_name"`
	SellerAvatar string `json:"seller_avatar"`
	TargetTitle  string `json:"target_title"`
	TargetURL    string `json:"target_url"`
	Owned        bool   `json:"owned"`
	IsSeller     bool   `json:"is_seller"`
	Purchases    int64  `json:"purchases"`
}

// Paywall is attached to a locked post so the client can render the buy card
// without a second request.
type Paywall struct {
	ListingID  uint64 `json:"listing_id"`
	PublicID   string `json:"public_id"`
	Title      string `json:"title"`
	PriceCents int64  `json:"price_cents"`
	Currency   string `json:"currency"`
	SellerID   uint64 `json:"seller_id"`
	SellerName string `json:"seller_name"`
}

const (
	maxListingTitle   = 190
	maxListingSummary = 512
	maxPriceCents     = 100_000_00 // ¥100,000 — a sanity ceiling, not a policy
)

func (s *Service) normalizeListing(in *ListingInput) error {
	in.Title = strings.TrimSpace(in.Title)
	in.Summary = strings.TrimSpace(in.Summary)
	switch in.Kind {
	case "post", "channel":
	default:
		return Invalid("kind must be post or channel")
	}
	if in.TargetID == 0 {
		return Invalid("target_id is required")
	}
	if in.Title == "" {
		var title string
		switch in.Kind {
		case "post":
			s.DB.Model(&model.Post{}).Where("id = ?", in.TargetID).Pluck("title", &title)
		case "channel":
			s.DB.Model(&model.Channel{}).Where("id = ?", in.TargetID).Pluck("name", &title)
		}
		in.Title = title
	}
	if in.Title == "" {
		return Invalid("title is required")
	}
	if len([]rune(in.Title)) > maxListingTitle {
		in.Title = string([]rune(in.Title)[:maxListingTitle])
	}
	if len([]rune(in.Summary)) > maxListingSummary {
		in.Summary = string([]rune(in.Summary)[:maxListingSummary])
	}
	if in.PriceCents < 0 || in.PriceCents > maxPriceCents {
		return Invalid("price is out of range")
	}
	if in.Currency == "" {
		in.Currency = "CNY"
	}
	in.Currency = strings.ToUpper(in.Currency)
	switch in.Status {
	case "", model.ListingDraft, model.ListingActive, model.ListingArchived:
	default:
		return Invalid("invalid status")
	}
	return nil
}

// CreateListing validates that the seller actually owns the target content.
func (s *Service) CreateListing(ctx context.Context, sellerID uint64, in ListingInput) (*model.Listing, error) {
	if err := s.normalizeListing(&in); err != nil {
		return nil, err
	}
	if err := s.assertListingTargetOwnership(ctx, sellerID, in.Kind, in.TargetID); err != nil {
		return nil, err
	}
	status := in.Status
	if status == "" {
		status = model.ListingActive
	}
	var dup int64
	s.DB.WithContext(ctx).Model(&model.Listing{}).
		Where("kind = ? AND target_id = ? AND status <> ?", in.Kind, in.TargetID, model.ListingArchived).
		Count(&dup)
	if dup > 0 {
		return nil, fmt.Errorf("%w: this content already has an active listing", ErrConflict)
	}
	l := model.Listing{
		PublicID: NewPublicID(), SellerID: sellerID, Title: in.Title, Summary: in.Summary,
		CoverURL: in.CoverURL, Kind: in.Kind, TargetID: in.TargetID,
		PriceCents: in.PriceCents, Currency: in.Currency, Status: status,
	}
	if err := s.DB.WithContext(ctx).Create(&l).Error; err != nil {
		return nil, err
	}
	return &l, nil
}

func (s *Service) assertListingTargetOwnership(ctx context.Context, sellerID uint64, kind string, targetID uint64) error {
	switch kind {
	case "post":
		var p model.Post
		if err := s.DB.WithContext(ctx).Take(&p, targetID).Error; err != nil {
			return ErrNotFound
		}
		if p.AuthorID != sellerID {
			return fmt.Errorf("%w: you can only sell your own posts", ErrForbidden)
		}
	case "channel":
		var c model.Channel
		if err := s.DB.WithContext(ctx).Take(&c, targetID).Error; err != nil {
			return ErrNotFound
		}
		if c.OwnerID != sellerID {
			return fmt.Errorf("%w: you can only sell your own channels", ErrForbidden)
		}
	}
	return nil
}

// UpdateListing lets a seller change price/status; the target is immutable.
func (s *Service) UpdateListing(ctx context.Context, actorID uint64, isAdmin bool, id uint64, in ListingInput) (*model.Listing, error) {
	var l model.Listing
	if err := s.DB.WithContext(ctx).Take(&l, id).Error; err != nil {
		return nil, ErrNotFound
	}
	if !isAdmin && l.SellerID != actorID {
		return nil, ErrForbidden
	}
	updates := map[string]interface{}{}
	if in.Title != "" {
		updates["title"] = truncate(strings.TrimSpace(in.Title), maxListingTitle)
	}
	if in.Summary != "" {
		updates["summary"] = truncate(in.Summary, maxListingSummary)
	}
	if in.CoverURL != "" {
		updates["cover_url"] = in.CoverURL
	}
	if in.PriceCents >= 0 && in.PriceCents <= maxPriceCents && in.PriceCents != l.PriceCents {
		// Free → paid is fine; lowering the price does not retroactively refund.
		updates["price_cents"] = in.PriceCents
	}
	switch in.Status {
	case model.ListingDraft, model.ListingActive, model.ListingArchived:
		updates["status"] = in.Status
	}
	if len(updates) == 0 {
		return &l, nil
	}
	if err := s.DB.WithContext(ctx).Model(&l).Updates(updates).Error; err != nil {
		return nil, err
	}
	return s.listingByID(ctx, actorID, l.ID)
}

// DeleteListing archives a listing. Past buyers keep their entitlement.
func (s *Service) DeleteListing(ctx context.Context, actorID uint64, isAdmin bool, id uint64) error {
	var l model.Listing
	if err := s.DB.WithContext(ctx).Take(&l, id).Error; err != nil {
		return ErrNotFound
	}
	if !isAdmin && l.SellerID != actorID {
		return ErrForbidden
	}
	return s.DB.WithContext(ctx).Model(&l).Update("status", model.ListingArchived).Error
}

// ListingQuery filters the catalogue.
type ListingQuery struct {
	Kind   string
	Seller uint64
	Q      string
	Sort   string // new|hot|price_asc|price_desc
	Status string
	Page   int
	Size   int
}

// ListListings returns the marketplace catalogue.
func (s *Service) ListListings(ctx context.Context, viewerID uint64, q ListingQuery) ([]ListingView, map[string]interface{}, error) {
	db := s.DB.WithContext(ctx).Model(&model.Listing{}).Where("status = ?", model.ListingActive)
	if q.Kind != "" {
		db = db.Where("kind = ?", q.Kind)
	}
	if q.Seller != 0 {
		db = db.Where("seller_id = ?", q.Seller)
	}
	if q.Q != "" {
		like := "%" + strings.ToLower(q.Q) + "%"
		db = db.Where("LOWER(title) LIKE ? OR LOWER(summary) LIKE ?", like, like)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, nil, err
	}
	switch q.Sort {
	case "hot":
		db = db.Order("sales DESC, id DESC")
	case "price_asc":
		db = db.Order("price_cents ASC, id DESC")
	case "price_desc":
		db = db.Order("price_cents DESC, id DESC")
	default:
		db = db.Order("id DESC")
	}
	var rows []model.Listing
	if err := db.Scopes(paginate(q.Page, q.Size)).Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	views, err := s.decorateListings(ctx, viewerID, rows)
	if err != nil {
		return nil, nil, err
	}
	return views, slicePage(q.Page, q.Size, total), nil
}

// ListingDetail returns one listing (by numeric id or public id).
func (s *Service) ListingDetail(ctx context.Context, viewerID uint64, id uint64, publicID string) (*ListingView, error) {
	var l model.Listing
	q := s.DB.WithContext(ctx)
	if publicID != "" {
		q = q.Where("public_id = ?", publicID)
	} else {
		q = q.Where("id = ?", id)
	}
	if err := q.Take(&l).Error; err != nil {
		return nil, ErrNotFound
	}
	views, err := s.decorateListings(ctx, viewerID, []model.Listing{l})
	if err != nil || len(views) == 0 {
		return nil, ErrNotFound
	}
	view := views[0]
	if l.Status != model.ListingActive && viewerID != l.SellerID {
		return nil, ErrNotFound
	}
	return &view, nil
}

func (s *Service) listingByID(ctx context.Context, viewerID uint64, id uint64) (*model.Listing, error) {
	var l model.Listing
	if err := s.DB.WithContext(ctx).Take(&l, id).Error; err != nil {
		return nil, ErrNotFound
	}
	_ = viewerID
	return &l, nil
}

func (s *Service) decorateListings(ctx context.Context, viewerID uint64, rows []model.Listing) ([]ListingView, error) {
	if len(rows) == 0 {
		return []ListingView{}, nil
	}
	sellerIDs := make([]uint64, 0, len(rows))
	postIDs := make([]uint64, 0, len(rows))
	channelIDs := make([]uint64, 0, len(rows))
	for _, r := range rows {
		sellerIDs = append(sellerIDs, r.SellerID)
		switch r.Kind {
		case "post":
			postIDs = append(postIDs, r.TargetID)
		case "channel":
			channelIDs = append(channelIDs, r.TargetID)
		}
	}

	type sellerRow struct {
		ID       uint64
		Username string
		Nickname string
		Avatar   string
	}
	sellers := map[uint64]sellerRow{}
	var rowsS []sellerRow
	if err := s.DB.WithContext(ctx).Table("users").
		Select("users.id, users.username, COALESCE(user_profiles.nickname, users.username) AS nickname, COALESCE(user_profiles.avatar_url,'') AS avatar").
		Joins("LEFT JOIN user_profiles ON user_profiles.user_id = users.id").
		Where("users.id IN ?", sellerIDs).Scan(&rowsS).Error; err == nil {
		for _, u := range rowsS {
			sellers[u.ID] = u
		}
	}
	posts := map[uint64]model.Post{}
	if len(postIDs) > 0 {
		var ps []model.Post
		s.DB.WithContext(ctx).Where("id IN ?", postIDs).Find(&ps)
		for _, p := range ps {
			posts[p.ID] = p
		}
	}
	channels := map[uint64]model.Channel{}
	if len(channelIDs) > 0 {
		var cs []model.Channel
		s.DB.WithContext(ctx).Where("id IN ?", channelIDs).Find(&cs)
		for _, c := range cs {
			channels[c.ID] = c
		}
	}

	owned := map[string]bool{}
	if viewerID != 0 {
		var ents []model.Entitlement
		s.DB.WithContext(ctx).Where("user_id = ?", viewerID).Find(&ents)
		for _, e := range ents {
			owned[entitlementKey(e.Kind, e.TargetID)] = true
		}
	}

	out := make([]ListingView, 0, len(rows))
	for _, r := range rows {
		v := ListingView{Listing: r, IsSeller: r.SellerID == viewerID, Purchases: r.Sales}
		if u, ok := sellers[r.SellerID]; ok {
			v.SellerName = u.Nickname
			if v.SellerName == "" {
				v.SellerName = u.Username
			}
			v.SellerAvatar = u.Avatar
		}
		switch r.Kind {
		case "post":
			if p, ok := posts[r.TargetID]; ok {
				v.TargetTitle = p.Title
				v.TargetURL = "/p/" + p.PublicID
			}
		case "channel":
			if c, ok := channels[r.TargetID]; ok {
				v.TargetTitle = c.Name
				v.TargetURL = "/c/" + c.Slug
			}
		}
		if v.IsSeller {
			v.Owned = true
		}
		if owned[entitlementKey(r.Kind, r.TargetID)] {
			v.Owned = true
		}
		out = append(out, v)
	}
	return out, nil
}

func entitlementKey(kind string, targetID uint64) string {
	return fmt.Sprintf("%s:%d", kind, targetID)
}

// Purchase creates the order for a listing (free listings are granted inline).
func (s *Service) Purchase(ctx context.Context, buyerID, listingID uint64) (*model.Order, error) {
	var l model.Listing
	if err := s.DB.WithContext(ctx).Take(&l, listingID).Error; err != nil {
		return nil, ErrNotFound
	}
	if l.Status != model.ListingActive {
		return nil, Invalid("listing is not for sale")
	}
	if l.SellerID == buyerID {
		return nil, fmt.Errorf("%w: you already own this content", ErrConflict)
	}
	var cnt int64
	s.DB.WithContext(ctx).Model(&model.Entitlement{}).
		Where("user_id = ? AND kind = ? AND target_id = ?", buyerID, l.Kind, l.TargetID).Count(&cnt)
	if cnt > 0 {
		return nil, fmt.Errorf("%w: already purchased", ErrConflict)
	}

	// An unpaid order for the same listing is resumed instead of piling up
	// duplicates every time the buyer reopens the page.
	var pending model.Order
	if err := s.DB.WithContext(ctx).
		Where("user_id = ? AND product_type = ? AND product_id = ? AND status = ?",
			buyerID, "marketplace", l.ID, model.OrderCreated).
		Order("id DESC").Take(&pending).Error; err == nil {
		if pending.ExpiresAt == nil || Now().Before(*pending.ExpiresAt) {
			return &pending, nil
		}
	}

	order, err := s.CreateOrder(ctx, buyerID, "marketplace", l.ID, l.Title, l.PriceCents, l.Currency,
		map[string]string{"kind": l.Kind, "target_id": fmt.Sprint(l.TargetID), "seller_id": fmt.Sprint(l.SellerID)})
	if err != nil {
		return nil, err
	}
	if l.PriceCents == 0 {
		// Free listings skip payment: mark paid first so entitlement, counters
		// and notifications all run through the same path as a real sale.
		if err := s.markOrderPaid(ctx, order.OrderNo, "free", ""); err != nil {
			return nil, err
		}
		var fresh model.Order
		if err := s.DB.WithContext(ctx).Take(&fresh, order.ID).Error; err == nil {
			order = &fresh
		}
	}
	return order, nil
}

// GrantEntitlement is idempotent: a retried payment webhook is a no-op.
// The created flag tells the caller whether this call actually granted access,
// which is what keeps sales counters correct when a payment webhook is retried.
func (s *Service) GrantEntitlement(ctx context.Context, userID uint64, kind string, targetID, listingID, orderID uint64) (*model.Entitlement, bool, error) {
	var existing model.Entitlement
	err := s.DB.WithContext(ctx).Where("user_id = ? AND kind = ? AND target_id = ?", userID, kind, targetID).
		Take(&existing).Error
	if err == nil {
		return &existing, false, nil
	}
	if err != gorm.ErrRecordNotFound {
		return nil, false, err
	}
	ent := model.Entitlement{UserID: userID, Kind: kind, TargetID: targetID,
		ListingID: listingID, OrderID: orderID, GrantedAt: Now()}
	if err := s.DB.WithContext(ctx).Create(&ent).Error; err != nil {
		return nil, false, err
	}
	return &ent, true, nil
}

// HasEntitlement reports whether the viewer may read a paid target.
func (s *Service) HasEntitlement(ctx context.Context, userID uint64, kind string, targetID uint64) bool {
	if userID == 0 {
		return false
	}
	var n int64
	s.DB.WithContext(ctx).Model(&model.Entitlement{}).
		Where("user_id = ? AND kind = ? AND target_id = ?", userID, kind, targetID).Count(&n)
	return n > 0
}

// ActiveListingFor returns the live listing of a target, if any.
func (s *Service) ActiveListingFor(ctx context.Context, kind string, targetID uint64) *model.Listing {
	var l model.Listing
	if err := s.DB.WithContext(ctx).Where("kind = ? AND target_id = ? AND status = ?", kind, targetID, model.ListingActive).
		Take(&l).Error; err != nil {
		return nil
	}
	return &l
}

// PaywallFor builds the buy card for a locked post, or nil when it is free.
func (s *Service) PaywallFor(ctx context.Context, viewerID uint64, post *model.Post) *Paywall {
	l := s.ActiveListingFor(ctx, "post", post.ID)
	if l == nil || l.PriceCents <= 0 || l.SellerID == viewerID {
		return nil
	}
	if s.HasEntitlement(ctx, viewerID, "post", post.ID) {
		return nil
	}
	var seller struct {
		Username string
		Nickname string
	}
	s.DB.WithContext(ctx).Table("users").
		Select("users.username, COALESCE(user_profiles.nickname, users.username) AS nickname").
		Joins("LEFT JOIN user_profiles ON user_profiles.user_id = users.id").
		Where("users.id = ?", l.SellerID).Take(&seller)
	name := seller.Nickname
	if name == "" {
		name = seller.Username
	}
	return &Paywall{ListingID: l.ID, PublicID: l.PublicID, Title: l.Title,
		PriceCents: l.PriceCents, Currency: l.Currency, SellerID: l.SellerID,
		SellerName: name}
}

// MyEntitlements lists what the caller has unlocked.
func (s *Service) MyEntitlements(ctx context.Context, userID uint64, page, size int) ([]ListingView, map[string]interface{}, error) {
	var ents []model.Entitlement
	var total int64
	base := s.DB.WithContext(ctx).Model(&model.Entitlement{}).Where("user_id = ?", userID)
	base.Count(&total)
	if err := base.Order("id DESC").Scopes(paginate(page, size)).Find(&ents).Error; err != nil {
		return nil, nil, err
	}
	ids := make([]uint64, 0, len(ents))
	for _, e := range ents {
		ids = append(ids, e.ListingID)
	}
	if len(ids) == 0 {
		return []ListingView{}, slicePage(page, size, total), nil
	}
	var rows []model.Listing
	s.DB.WithContext(ctx).Where("id IN ?", ids).Find(&rows)
	views, err := s.decorateListings(ctx, userID, rows)
	if err != nil {
		return nil, nil, err
	}
	for i := range views {
		views[i].Owned = true
	}
	return views, slicePage(page, size, total), nil
}

// SellerStats summarises a seller's catalogue.
func (s *Service) SellerStats(ctx context.Context, sellerID uint64) map[string]interface{} {
	var agg struct {
		Listings int64
		Sales    int64
		Revenue  int64
	}
	s.DB.WithContext(ctx).Model(&model.Listing{}).
		Where("seller_id = ?", sellerID).
		Select("COUNT(*) as listings, COALESCE(SUM(sales),0) as sales, COALESCE(SUM(revenue_cents),0) as revenue").
		Scan(&agg)
	var active int64
	s.DB.WithContext(ctx).Model(&model.Listing{}).
		Where("seller_id = ? AND status = ?", sellerID, "active").Count(&active)
	var bought int64
	s.DB.WithContext(ctx).Model(&model.Entitlement{}).Where("user_id = ?", sellerID).Count(&bought)
	return map[string]interface{}{
		"listings": agg.Listings, "active": active, "sales": agg.Sales,
		"revenue_cents": agg.Revenue, "purchases": bought,
	}
}
