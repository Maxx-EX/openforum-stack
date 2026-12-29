package service

import (
	"context"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// ListFavorites returns the posts a member bookmarked, newest bookmark first.
// Ordering is by the bookmark row, not the post, so old posts resurface when
// someone saves them again.
func (s *Service) ListFavorites(ctx context.Context, userID uint64, page, size int) ([]PostView, map[string]interface{}, error) {
	if userID == 0 {
		return nil, nil, ErrForbidden
	}
	var total int64
	if err := s.DB.WithContext(ctx).Model(&model.PostFavorite{}).
		Where("user_id = ?", userID).Count(&total).Error; err != nil {
		return nil, nil, err
	}
	var favs []model.PostFavorite
	if err := s.DB.WithContext(ctx).Where("user_id = ?", userID).
		Order("created_at DESC, id DESC").Scopes(paginate(page, size)).Find(&favs).Error; err != nil {
		return nil, nil, err
	}
	ids := make([]uint64, 0, len(favs))
	for _, f := range favs {
		ids = append(ids, f.PostID)
	}
	views := []PostView{}
	if len(ids) > 0 {
		var posts []model.Post
		if err := s.DB.WithContext(ctx).Where("id IN ?", ids).Find(&posts).Error; err != nil {
			return nil, nil, err
		}
		byID := make(map[uint64]model.Post, len(posts))
		for _, p := range posts {
			byID[p.ID] = p
		}
		ordered := make([]model.Post, 0, len(ids))
		for _, pid := range ids {
			if p, ok := byID[pid]; ok && p.Status == model.PostPublished {
				ordered = append(ordered, p)
			}
		}
		var err error
		views, err = s.decoratePostList(ctx, userID, ordered)
		if err != nil {
			return nil, nil, err
		}
	}
	return views, slicePage(page, size, total), nil
}

// ListDrafts returns the member's own unpublished drafts, last edited first.
func (s *Service) ListDrafts(ctx context.Context, userID uint64, page, size int) ([]PostView, map[string]interface{}, error) {
	if userID == 0 {
		return nil, nil, ErrForbidden
	}
	db := s.DB.WithContext(ctx).Model(&model.Post{}).
		Where("author_id = ? AND status = ?", userID, model.PostDraft)
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, nil, err
	}
	var posts []model.Post
	if err := db.Order("updated_at DESC, id DESC").Scopes(paginate(page, size)).Find(&posts).Error; err != nil {
		return nil, nil, err
	}
	views, err := s.decoratePostList(ctx, userID, posts)
	if err != nil {
		return nil, nil, err
	}
	return views, slicePage(page, size, total), nil
}
