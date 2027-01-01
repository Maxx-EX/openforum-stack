package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// CollectionInput is the editable surface of a series.
type CollectionInput struct {
	Title      string `json:"title"`
	Summary    string `json:"summary"`
	CoverURL   string `json:"cover_url"`
	Slug       string `json:"slug"`
	Visibility string `json:"visibility"`
}

// CollectionView carries the owner card and, on detail, the ordered posts.
type CollectionView struct {
	model.Collection
	OwnerName   string     `json:"owner_name"`
	OwnerHandle string     `json:"owner_handle"`
	OwnerAvatar string     `json:"owner_avatar"`
	IsOwner     bool       `json:"is_owner"`
	CanEdit     bool       `json:"can_edit"`
	Subscribed  bool       `json:"subscribed"`
	Subscribers int64      `json:"subscriber_count"`
	Items       []PostView `json:"items,omitempty"`
}

var slugJunk = regexp.MustCompile(`[^a-z0-9]+`)

// collectionSlug keeps ASCII words readable and returns "" when the title is
// entirely non-Latin (the common case for Chinese titles), so the caller can
// fall back to an opaque id instead of shipping an empty slug.
func collectionSlug(title string) string {
	s := slugJunk.ReplaceAllString(strings.ToLower(title), "-")
	s = strings.Trim(s, "-")
	if len(s) > 60 {
		s = strings.TrimRight(s[:60], "-")
	}
	return s
}

func (s *Service) uniqueCollectionSlug(ctx context.Context, want, fallback string) (string, error) {
	base := collectionSlug(want)
	if base == "" {
		base = fallback
	}
	candidate := base
	for i := 2; i < 50; i++ {
		var count int64
		if err := s.DB.WithContext(ctx).Model(&model.Collection{}).Where("slug = ?", candidate).Count(&count).Error; err != nil {
			return "", err
		}
		if count == 0 {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
	return "", Invalid("could not allocate a slug, pick one manually")
}

func normalizeCollection(in *CollectionInput) error {
	in.Title = strings.TrimSpace(in.Title)
	in.Summary = strings.TrimSpace(in.Summary)
	if n := utf8.RuneCountInString(in.Title); n < 2 || n > 120 {
		return Invalid("title must be 2-120 characters")
	}
	if utf8.RuneCountInString(in.Summary) > 500 {
		return Invalid("summary too long")
	}
	switch in.Visibility {
	case "", model.VisPublic:
		in.Visibility = model.VisPublic
	case model.VisPrivate:
		in.Visibility = model.VisPrivate
	default:
		return Invalid("visibility must be public or private")
	}
	return nil
}

func (s *Service) collectionViews(ctx context.Context, rows []model.Collection, viewerID uint64, role string) ([]CollectionView, error) {
	out := make([]CollectionView, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ownerIDs := make([]uint64, 0, len(rows))
	seen := map[uint64]bool{}
	for _, r := range rows {
		if !seen[r.OwnerID] {
			seen[r.OwnerID] = true
			ownerIDs = append(ownerIDs, r.OwnerID)
		}
	}
	var users []model.User
	_ = s.DB.WithContext(ctx).Where("id IN ?", ownerIDs).Find(&users).Error
	var profiles []model.UserProfile
	_ = s.DB.WithContext(ctx).Where("user_id IN ?", ownerIDs).Find(&profiles).Error
	name, avatar := map[uint64]string{}, map[uint64]string{}
	for _, u := range users {
		name[u.ID] = u.Username
	}
	for _, p := range profiles {
		avatar[p.UserID] = p.AvatarURL
	}
	staff := roleRank(role) >= roleRank(model.RoleModerator)
	ids := make([]uint64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	counts := map[uint64]int64{}
	var agg []struct {
		CollectionID uint64
		N            int64
	}
	_ = s.DB.WithContext(ctx).Model(&model.CollectionSubscription{}).
		Select("collection_id, count(*) as n").Where("collection_id IN ?", ids).
		Group("collection_id").Scan(&agg).Error
	for _, a := range agg {
		counts[a.CollectionID] = a.N
	}
	subscribed := map[uint64]bool{}
	if viewerID != 0 {
		var mine []uint64
		_ = s.DB.WithContext(ctx).Model(&model.CollectionSubscription{}).
			Where("user_id = ? AND collection_id IN ?", viewerID, ids).
			Pluck("collection_id", &mine).Error
		for _, id := range mine {
			subscribed[id] = true
		}
	}
	for _, r := range rows {
		out = append(out, CollectionView{
			Collection: r, OwnerName: name[r.OwnerID], OwnerHandle: name[r.OwnerID],
			OwnerAvatar: avatar[r.OwnerID], IsOwner: viewerID == r.OwnerID,
			CanEdit:    viewerID == r.OwnerID || staff,
			Subscribed: subscribed[r.ID], Subscribers: counts[r.ID],
		})
	}
	return out, nil
}

// ListCollections returns public series, newest activity first.
func (s *Service) ListCollections(ctx context.Context, viewerID uint64, ownerID uint64, page, size int) ([]CollectionView, map[string]interface{}, error) {
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 50 {
		size = 20
	}
	q := s.DB.WithContext(ctx).Model(&model.Collection{})
	if ownerID != 0 {
		q = q.Where("owner_id = ?", ownerID)
		// Visitors only see the public shelf of someone else.
		if viewerID != ownerID {
			q = q.Where("visibility = ?", model.VisPublic)
		}
	} else {
		q = q.Where("visibility = ?", model.VisPublic)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, nil, err
	}
	var rows []model.Collection
	if err := q.Order("updated_at DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	var role string
	if viewerID != 0 {
		var u model.User
		if err := s.DB.WithContext(ctx).Select("role").First(&u, viewerID).Error; err == nil {
			role = u.Role
		}
	}
	views, err := s.collectionViews(ctx, rows, viewerID, role)
	if err != nil {
		return nil, nil, err
	}
	meta := map[string]interface{}{"page": page, "page_size": size, "total": total, "has_more": int64(page*size) < total}
	return views, meta, nil
}

// CollectionDetail loads one series in curator order. Private series are only
// visible to the owner and staff.
func (s *Service) CollectionDetail(ctx context.Context, viewerID uint64, role, slug string) (*CollectionView, error) {
	var col model.Collection
	if err := s.DB.WithContext(ctx).Where("slug = ?", slug).First(&col).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if col.Visibility == model.VisPrivate && viewerID != col.OwnerID && roleRank(role) < roleRank(model.RoleModerator) {
		return nil, ErrForbidden
	}
	views, err := s.collectionViews(ctx, []model.Collection{col}, viewerID, role)
	if err != nil {
		return nil, err
	}
	view := views[0]
	var items []model.CollectionItem
	if err := s.DB.WithContext(ctx).Where("collection_id = ?", col.ID).
		Order("position ASC, id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	if len(items) > 0 {
		postIDs := make([]uint64, 0, len(items))
		for _, it := range items {
			postIDs = append(postIDs, it.PostID)
		}
		var posts []model.Post
		if err := s.DB.WithContext(ctx).Where("id IN ? AND status = ?", postIDs, model.PostPublished).
			Find(&posts).Error; err != nil {
			return nil, err
		}
		byID := map[uint64]model.Post{}
		for _, p := range posts {
			byID[p.ID] = p
		}
		ordered := make([]model.Post, 0, len(items))
		for _, it := range items {
			if p, ok := byID[it.PostID]; ok {
				ordered = append(ordered, p)
			}
		}
		decorated, err := s.decoratePostList(ctx, viewerID, ordered)
		if err != nil {
			return nil, err
		}
		view.Items = decorated
	}
	return &view, nil
}

// SubscribeCollection makes the caller a follower of a public series.
func (s *Service) SubscribeCollection(ctx context.Context, viewerID uint64, role, slug string) (*CollectionView, error) {
	col, err := s.collectionForSub(ctx, viewerID, role, slug)
	if err != nil {
		return nil, err
	}
	sub := model.CollectionSubscription{CollectionID: col.ID, UserID: viewerID}
	if err := s.DB.WithContext(ctx).Where("collection_id = ? AND user_id = ?", col.ID, viewerID).
		FirstOrCreate(&sub).Error; err != nil {
		return nil, err
	}
	return s.CollectionDetail(ctx, viewerID, role, col.Slug)
}

// UnsubscribeCollection drops the follow edge; an absent edge is not an error.
func (s *Service) UnsubscribeCollection(ctx context.Context, viewerID uint64, role, slug string) (*CollectionView, error) {
	col, err := s.collectionForSub(ctx, viewerID, role, slug)
	if err != nil {
		return nil, err
	}
	if err := s.DB.WithContext(ctx).
		Where("collection_id = ? AND user_id = ?", col.ID, viewerID).
		Delete(&model.CollectionSubscription{}).Error; err != nil {
		return nil, err
	}
	return s.CollectionDetail(ctx, viewerID, role, col.Slug)
}

func (s *Service) collectionForSub(ctx context.Context, viewerID uint64, role, slug string) (*model.Collection, error) {
	var col model.Collection
	if err := s.DB.WithContext(ctx).Where("slug = ?", slug).First(&col).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if col.Visibility != model.VisPublic && viewerID != col.OwnerID && roleRank(role) < roleRank(model.RoleModerator) {
		return nil, ErrNotFound
	}
	return &col, nil
}

// CollectionSubscriptions lists the series a reader follows.
func (s *Service) CollectionSubscriptions(ctx context.Context, viewerID uint64, role string, page, size int) ([]CollectionView, map[string]interface{}, error) {
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 50 {
		size = 20
	}
	var ids []uint64
	s.DB.WithContext(ctx).Model(&model.CollectionSubscription{}).
		Select("collection_id").Where("user_id = ?", viewerID).
		Order("id DESC").Offset((page-1)*size).Limit(size).Pluck("collection_id", &ids)
	if len(ids) == 0 {
		return []CollectionView{}, map[string]interface{}{"page": page, "size": size, "total": 0}, nil
	}
	var rows []model.Collection
	s.DB.WithContext(ctx).Where("id IN ?", ids).Find(&rows)
	byID := map[uint64]model.Collection{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	ordered := make([]model.Collection, 0, len(ids))
	for _, id := range ids {
		if r, ok := byID[id]; ok {
			ordered = append(ordered, r)
		}
	}
	views, err := s.collectionViews(ctx, ordered, viewerID, role)
	if err != nil {
		return nil, nil, err
	}
	var total int64
	s.DB.WithContext(ctx).Model(&model.CollectionSubscription{}).Where("user_id = ?", viewerID).Count(&total)
	return views, map[string]interface{}{"page": page, "size": size, "total": total}, nil
}

// CreateCollection opens a series owned by the caller.
func (s *Service) CreateCollection(ctx context.Context, ownerID uint64, in CollectionInput) (*CollectionView, error) {
	if err := normalizeCollection(&in); err != nil {
		return nil, err
	}
	publicID := NewPublicID()
	slug, err := s.uniqueCollectionSlug(ctx, in.SlugOrTitle(), "col-"+publicID[:8])
	if err != nil {
		return nil, err
	}
	col := model.Collection{
		PublicID: publicID, OwnerID: ownerID, Title: in.Title,
		Summary: s.MaskText(ctx, in.Summary), CoverURL: in.CoverURL,
		Slug: slug, Visibility: in.Visibility,
	}
	if err := s.DB.WithContext(ctx).Create(&col).Error; err != nil {
		return nil, err
	}
	views, err := s.collectionViews(ctx, []model.Collection{col}, ownerID, "")
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// SlugOrTitle prefers the curator's explicit slug, then the title.
func (in CollectionInput) SlugOrTitle() string {
	if strings.TrimSpace(in.Slug) != "" {
		return in.Slug
	}
	return in.Title
}

// UpdateCollection edits a series; only the owner or staff may.
func (s *Service) UpdateCollection(ctx context.Context, viewerID uint64, role string, id uint64, in CollectionInput) (*CollectionView, error) {
	var col model.Collection
	if err := s.DB.WithContext(ctx).First(&col, id).Error; err != nil {
		return nil, ErrNotFound
	}
	if col.OwnerID != viewerID && roleRank(role) < roleRank(model.RoleModerator) {
		return nil, ErrForbidden
	}
	if err := normalizeCollection(&in); err != nil {
		return nil, err
	}
	col.Title, col.Summary = in.Title, s.MaskText(ctx, in.Summary)
	col.CoverURL, col.Visibility = in.CoverURL, in.Visibility
	if strings.TrimSpace(in.Slug) != "" && collectionSlug(in.Slug) != col.Slug {
		slug, err := s.uniqueCollectionSlug(ctx, in.Slug, col.Slug)
		if err != nil {
			return nil, err
		}
		col.Slug = slug
	}
	if err := s.DB.WithContext(ctx).Save(&col).Error; err != nil {
		return nil, err
	}
	views, err := s.collectionViews(ctx, []model.Collection{col}, viewerID, role)
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// DeleteCollection removes the series and its ordering rows.
func (s *Service) DeleteCollection(ctx context.Context, viewerID uint64, role string, id uint64) error {
	var col model.Collection
	if err := s.DB.WithContext(ctx).First(&col, id).Error; err != nil {
		return ErrNotFound
	}
	if col.OwnerID != viewerID && roleRank(role) < roleRank(model.RoleModerator) {
		return ErrForbidden
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("collection_id = ?", id).Delete(&model.CollectionItem{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.Collection{}, id).Error
	})
}

// AddCollectionItem appends a post (or inserts at a position) into a series.
// Curators may only collect their own posts; staff may collect anything.
func (s *Service) AddCollectionItem(ctx context.Context, viewerID uint64, role string, id, postID uint64, note string) (*CollectionView, error) {
	var col model.Collection
	if err := s.DB.WithContext(ctx).First(&col, id).Error; err != nil {
		return nil, ErrNotFound
	}
	if col.OwnerID != viewerID && roleRank(role) < roleRank(model.RoleModerator) {
		return nil, ErrForbidden
	}
	var post model.Post
	if err := s.DB.WithContext(ctx).First(&post, postID).Error; err != nil {
		return nil, ErrNotFound
	}
	if post.Status != model.PostPublished && post.Status != model.PostScheduled {
		return nil, Invalid("only published posts can be collected")
	}
	if post.AuthorID != viewerID && roleRank(role) < roleRank(model.RoleModerator) {
		return nil, ErrForbidden
	}
	var count int64
	if err := s.DB.WithContext(ctx).Model(&model.CollectionItem{}).
		Where("collection_id = ? AND post_id = ?", id, postID).Count(&count).Error; err != nil {
		return nil, err
	}
	if count > 0 {
		return nil, fmt.Errorf("%w: post already in this collection", ErrConflict)
	}
	var last model.CollectionItem
	_ = s.DB.WithContext(ctx).Where("collection_id = ?", id).Order("position DESC").First(&last).Error
	item := model.CollectionItem{CollectionID: id, PostID: postID, Position: last.Position + 1, Note: note}
	if err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&item).Error; err != nil {
			return err
		}
		return tx.Model(&model.Collection{}).Where("id = ?", id).
			UpdateColumn("post_count", gorm.Expr("post_count + 1")).Error
	}); err != nil {
		return nil, err
	}
	s.notifyCollectionSubscribers(ctx, &col, &post, item.Position)
	return s.CollectionDetail(ctx, viewerID, role, col.Slug)
}

// notifyCollectionSubscribers tells followers that a series gained an entry.
func (s *Service) notifyCollectionSubscribers(ctx context.Context, col *model.Collection, post *model.Post, position int) {
	if col == nil || post == nil {
		return
	}
	ownerID := col.OwnerID
	title := col.Title
	slug := col.Slug
	postURL := "/p/" + post.PublicID
	postTitle := post.Title
	pos := position
	go func() {
		bg, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var subs []uint64
		s.DB.WithContext(bg).Model(&model.CollectionSubscription{}).
			Where("collection_id = ?", col.ID).Order("id DESC").Limit(1000).Pluck("user_id", &subs)
		for _, uid := range subs {
			s.Notify(bg, NotifyInput{
				UserID: uid, Type: model.NotifyCollection, ActorID: ownerID,
				TargetType: "collection", TargetID: col.ID,
				Title: "New entry in " + title,
				Body:  fmt.Sprintf("#%d %s", pos, postTitle),
				URL:   postURL,
			})
		}
		_, _ = slug, postURL
	}()
}

// RemoveCollectionItem drops one post and compacts the remaining order.
func (s *Service) RemoveCollectionItem(ctx context.Context, viewerID uint64, role string, id, postID uint64) error {
	var col model.Collection
	if err := s.DB.WithContext(ctx).First(&col, id).Error; err != nil {
		return ErrNotFound
	}
	if col.OwnerID != viewerID && roleRank(role) < roleRank(model.RoleModerator) {
		return ErrForbidden
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Where("collection_id = ? AND post_id = ?", id, postID).Delete(&model.CollectionItem{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		if err := tx.Model(&model.Collection{}).Where("id = ?", id).
			UpdateColumn("post_count", gorm.Expr("post_count - 1")).Error; err != nil {
			return err
		}
		var rest []model.CollectionItem
		if err := tx.Where("collection_id = ?", id).Order("position ASC, id ASC").Find(&rest).Error; err != nil {
			return err
		}
		for i, it := range rest {
			if it.Position != i+1 {
				if err := tx.Model(&model.CollectionItem{}).Where("id = ?", it.ID).Update("position", i+1).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// ReorderCollection applies a full ordered list of post ids.
func (s *Service) ReorderCollection(ctx context.Context, viewerID uint64, role string, id uint64, postIDs []uint64) error {
	var col model.Collection
	if err := s.DB.WithContext(ctx).First(&col, id).Error; err != nil {
		return ErrNotFound
	}
	if col.OwnerID != viewerID && roleRank(role) < roleRank(model.RoleModerator) {
		return ErrForbidden
	}
	if len(postIDs) == 0 {
		return Invalid("post_ids is required")
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var items []model.CollectionItem
		if err := tx.Where("collection_id = ?", id).Find(&items).Error; err != nil {
			return err
		}
		existing := map[uint64]bool{}
		for _, it := range items {
			existing[it.PostID] = true
		}
		for _, pid := range postIDs {
			if !existing[pid] {
				return Invalid("post %d is not in this collection", pid)
			}
		}
		for i, pid := range postIDs {
			if err := tx.Model(&model.CollectionItem{}).
				Where("collection_id = ? AND post_id = ?", id, pid).
				Update("position", i+1).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// PostCollectionRef is the back-reference shown on a post: "this article is
// part 3 of that series".
type PostCollectionRef struct {
	ID        uint64 `json:"id"`
	Slug      string `json:"slug"`
	Title     string `json:"title"`
	Position  int    `json:"position"`
	PostCount int64  `json:"post_count"`
}

// postCollectionRefs resolves the (visible) collections each post belongs to in
// one query, so a list page does not fan out per card.
func (s *Service) postCollectionRefs(ctx context.Context, viewerID uint64, posts []model.Post) map[uint64][]PostCollectionRef {
	out := map[uint64][]PostCollectionRef{}
	if len(posts) == 0 {
		return out
	}
	ids := make([]uint64, 0, len(posts))
	for _, p := range posts {
		ids = append(ids, p.ID)
	}
	type row struct {
		PostID     uint64
		ID         uint64
		Slug       string
		Title      string
		Position   int
		PostCount  int64
		OwnerID    uint64
		Visibility string
	}
	var rows []row
	s.DB.WithContext(ctx).Table("collection_items").
		Select("collection_items.post_id, collections.id, collections.slug, collections.title, collection_items.position, collections.post_count, collections.owner_id, collections.visibility").
		Joins("JOIN collections ON collections.id = collection_items.collection_id").
		Where("collection_items.post_id IN ? AND collections.deleted_at IS NULL", ids).
		Order("collections.updated_at DESC").Scan(&rows)
	for _, r := range rows {
		if r.Visibility == model.VisPrivate && r.OwnerID != viewerID {
			continue
		}
		out[r.PostID] = append(out[r.PostID], PostCollectionRef{
			ID: r.ID, Slug: r.Slug, Title: r.Title, Position: r.Position, PostCount: r.PostCount,
		})
	}
	return out
}
