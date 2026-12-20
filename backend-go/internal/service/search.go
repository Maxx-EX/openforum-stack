package service

import (
	"context"
	"strings"
	"sync"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/model"
)

var (
	searchOnce   sync.Once
	searchVector bool
)

// hasSearchVector detects whether the PostgreSQL tsvector column exists. On
// SQLite (dev/test) full-text search degrades to LIKE.
func (s *Service) hasSearchVector() bool {
	if s.DB.Dialector.Name() != "postgres" {
		return false
	}
	searchOnce.Do(func() {
		searchVector = s.DB.Migrator().HasColumn(&model.Post{}, "search_vector")
	})
	return searchVector
}

// applyTextSearch adds the appropriate text predicate for the active driver.
func (s *Service) applyTextSearch(ctx context.Context, db *gorm.DB, keyword string) *gorm.DB {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return db
	}
	if s.hasSearchVector() {
		return db.Where("search_vector @@ plainto_tsquery('simple', ?)", keyword)
	}
	like := "%" + keyword + "%"
	return db.Where("LOWER(title) LIKE LOWER(?) OR LOWER(content_text) LIKE LOWER(?)", like, like)
}

// SearchResult is the grouped search response.
type SearchResult struct {
	Users    []PublicUser           `json:"users"`
	Posts    []PostView             `json:"posts"`
	Videos   []model.Video          `json:"videos"`
	Channels []model.Channel        `json:"channels"`
	Tags     []model.Tag            `json:"tags"`
	Page     map[string]interface{} `json:"page"`
	Total    int64                  `json:"total"`
}

// Search performs a unified search over the requested entity types.
func (s *Service) Search(ctx context.Context, viewerID uint64, keyword, kind string, page, size int) (*SearchResult, error) {
	keyword = strings.TrimSpace(keyword)
	res := &SearchResult{Page: slicePage(page, size, 0)}
	if len([]rune(keyword)) < 1 {
		return res, nil
	}
	like := "%" + keyword + "%"
	kinds := map[string]bool{}
	if kind == "" || kind == "all" {
		for _, k := range []string{"posts", "users", "videos", "channels", "tags"} {
			kinds[k] = true
		}
	} else {
		kinds[kind] = true
	}
	var total int64

	if kinds["posts"] {
		db := s.DB.WithContext(ctx).Model(&model.Post{}).
			Where("status = ? AND visibility = ?", model.PostPublished, model.VisPublic)
		db = s.applyTextSearch(ctx, db, keyword)
		var n int64
		db.Count(&n)
		total += n
		var posts []model.Post
		if err := db.Order("hot_score DESC, id DESC").Scopes(paginate(page, size)).Find(&posts).Error; err != nil {
			return nil, err
		}
		views, err := s.decoratePostList(ctx, viewerID, posts)
		if err != nil {
			return nil, err
		}
		res.Posts = views
	}
	if kinds["users"] {
		var users []struct {
			ID       uint64
			PublicID string
			Username string
			Nickname string
			Avatar   string
			Bio      string
			Verified string
			Level    int
		}
		db := s.DB.WithContext(ctx).Table("users").
			Select(`users.id, users.public_id, users.username,
				COALESCE(user_profiles.nickname, users.username) AS nickname,
				COALESCE(user_profiles.avatar_url,'') AS avatar,
				COALESCE(user_profiles.bio,'') AS bio,
				COALESCE(user_profiles.verified_type,'') AS verified, users.level`).
			Joins("LEFT JOIN user_profiles ON user_profiles.user_id = users.id").
			Where("users.status = ? AND users.deleted_at IS NULL", model.StatusNormal).
			Where("LOWER(users.username) LIKE LOWER(?) OR LOWER(user_profiles.nickname) LIKE LOWER(?) OR LOWER(user_profiles.bio) LIKE LOWER(?)", like, like, like)
		var n int64
		db.Count(&n)
		total += n
		if err := db.Order("users.follower_count DESC").Scopes(paginate(page, size)).Scan(&users).Error; err != nil {
			return nil, err
		}
		for _, u := range users {
			res.Users = append(res.Users, PublicUser{
				ID: u.ID, PublicID: u.PublicID, Username: u.Username, Nickname: u.Nickname,
				AvatarURL: u.Avatar, Bio: u.Bio, VerifiedType: u.Verified, Level: u.Level,
			})
		}
	}
	if kinds["videos"] {
		db := s.DB.WithContext(ctx).Model(&model.Video{}).
			Where("status = ? AND visibility = ?", model.VideoReady, model.VisPublic).
			Where("LOWER(title) LIKE LOWER(?) OR LOWER(description) LIKE LOWER(?)", like, like)
		var n int64
		db.Count(&n)
		total += n
		if err := db.Order("hot_score DESC").Scopes(paginate(page, size)).Find(&res.Videos).Error; err != nil {
			return nil, err
		}
	}
	if kinds["channels"] {
		db := s.DB.WithContext(ctx).Model(&model.Channel{}).
			Where("visibility = ?", model.VisPublic).
			Where("LOWER(name) LIKE LOWER(?) OR LOWER(description) LIKE LOWER(?)", like, like)
		var n int64
		db.Count(&n)
		total += n
		if err := db.Order("subscriber_count DESC").Scopes(paginate(page, size)).Find(&res.Channels).Error; err != nil {
			return nil, err
		}
	}
	if kinds["tags"] {
		if err := s.DB.WithContext(ctx).Where("LOWER(name) LIKE LOWER(?)", like).
			Order("use_count DESC").Limit(20).Find(&res.Tags).Error; err != nil {
			return nil, err
		}
	}
	res.Total = total
	res.Page = slicePage(page, size, total)
	return res, nil
}

// SearchSuggestions returns lightweight completion strings.
func (s *Service) SearchSuggestions(ctx context.Context, prefix string, limit int) ([]string, error) {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return []string{}, nil
	}
	if limit <= 0 || limit > 20 {
		limit = 8
	}
	like := prefix + "%"
	out := []string{}
	var titles []string
	s.DB.WithContext(ctx).Model(&model.Post{}).
		Where("status = ? AND LOWER(title) LIKE LOWER(?)", model.PostPublished, like).
		Order("hot_score DESC").Limit(limit).Pluck("title", &titles)
	out = append(out, titles...)
	var tags []string
	s.DB.WithContext(ctx).Model(&model.Tag{}).Where("LOWER(name) LIKE LOWER(?)", like).
		Order("use_count DESC").Limit(limit).Pluck("name", &tags)
	for _, t := range tags {
		out = append(out, "#"+t)
	}
	var users []string
	s.DB.WithContext(ctx).Model(&model.User{}).Where("LOWER(username) LIKE LOWER(?) AND deleted_at IS NULL", like).
		Limit(limit).Pluck("username", &users)
	out = append(out, users...)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// upsertTags maintains tag usage counters used by trending.
func (s *Service) upsertTags(ctx context.Context, tags []string) {
	for _, t := range tags {
		name := strings.TrimSpace(strings.TrimPrefix(t, "#"))
		if name == "" {
			continue
		}
		var tag model.Tag
		if err := s.DB.WithContext(ctx).Where("name = ?", name).Take(&tag).Error; err == nil {
			s.DB.Model(&model.Tag{}).Where("id = ?", tag.ID).
				UpdateColumn("use_count", gorm.Expr("use_count + 1"))
		} else {
			s.DB.Create(&model.Tag{Name: name, UseCount: 1})
		}
	}
}

// Categories returns boards ordered for navigation.
func (s *Service) Categories(ctx context.Context) ([]model.Category, error) {
	var out []model.Category
	err := s.DB.WithContext(ctx).Where("visibility <> ?", model.VisPrivate).
		Order("sort_order ASC, id ASC").Find(&out).Error
	return out, err
}

// CategoryBySlug loads one board.
func (s *Service) CategoryBySlug(ctx context.Context, slug string) (*model.Category, error) {
	var c model.Category
	if err := s.DB.WithContext(ctx).Where("slug = ?", slug).Take(&c).Error; err != nil {
		return nil, ErrNotFound
	}
	return &c, nil
}

// CreateCategory creates a board (admin).
func (s *Service) CreateCategory(ctx context.Context, actorID uint64, c model.Category) (*model.Category, error) {
	c.Slug = strings.ToLower(strings.TrimSpace(c.Slug))
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || c.Slug == "" {
		return nil, Invalid("name and slug are required")
	}
	for _, r := range c.Slug {
		if !(r == '-' || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
			return nil, Invalid("slug may only contain lowercase letters, digits and dashes")
		}
	}
	if countRows(s.DB, &model.Category{}, "slug = ?", c.Slug) > 0 {
		return nil, ErrConflict
	}
	if c.Visibility == "" {
		c.Visibility = model.VisPublic
	}
	if err := s.DB.WithContext(ctx).Create(&c).Error; err != nil {
		return nil, err
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "category.create", TargetType: "category", TargetID: c.ID, Detail: c.Name})
	return &c, nil
}

// UpdateCategory edits a board.
func (s *Service) UpdateCategory(ctx context.Context, actorID, id uint64, updates map[string]interface{}) error {
	allowed := map[string]bool{"name": true, "description": true, "cover_url": true, "announcement": true,
		"rules": true, "sort_order": true, "visibility": true, "require_approval": true}
	clean := map[string]interface{}{}
	for k, v := range updates {
		if allowed[k] {
			clean[k] = v
		}
	}
	if len(clean) == 0 {
		return Invalid("nothing to update")
	}
	if err := s.DB.WithContext(ctx).Model(&model.Category{}).Where("id = ?", id).Updates(clean).Error; err != nil {
		return err
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "category.update", TargetType: "category", TargetID: id})
	return nil
}

// DeleteCategory removes an empty board.
func (s *Service) DeleteCategory(ctx context.Context, actorID, id uint64) error {
	if countRows(s.DB, &model.Post{}, "category_id = ? AND deleted_at IS NULL", id) > 0 {
		return ErrConflict
	}
	if err := s.DB.WithContext(ctx).Delete(&model.Category{}, id).Error; err != nil {
		return err
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "category.delete", TargetType: "category", TargetID: id})
	return nil
}

// SubscribeCategory toggles a board subscription.
func (s *Service) SubscribeCategory(ctx context.Context, userID, categoryID uint64) (bool, error) {
	var existing model.CategorySubscription
	err := s.DB.WithContext(ctx).Where("user_id = ? AND category_id = ?", userID, categoryID).Take(&existing).Error
	if err == nil {
		s.DB.Delete(&existing)
		s.DB.Model(&model.Category{}).Where("id = ?", categoryID).
			UpdateColumn("subscriber_count", gorm.Expr("MAX(subscriber_count - 1, 0)"))
		return false, nil
	}
	if err := s.DB.Create(&model.CategorySubscription{UserID: userID, CategoryID: categoryID}).Error; err != nil {
		return false, err
	}
	s.DB.Model(&model.Category{}).Where("id = ?", categoryID).
		UpdateColumn("subscriber_count", gorm.Expr("subscriber_count + 1"))
	return true, nil
}
