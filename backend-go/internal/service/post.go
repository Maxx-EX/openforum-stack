package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/middleware"
	"github.com/openforum/openforum/backend-go/internal/model"
)

// PostInput is the create/update payload for a post.
type PostInput struct {
	Title        string     `json:"title"`
	ContentHTML  string     `json:"content_html"`
	CategoryID   uint64     `json:"category_id"`
	ChannelID    uint64     `json:"channel_id"`
	Tags         []string   `json:"tags"`
	CoverURL     string     `json:"cover_url"`
	Visibility   string     `json:"visibility"`
	Status       string     `json:"status"` // draft | published | scheduled
	AllowComment *bool      `json:"allow_comment"`
	Nsfw         bool       `json:"nsfw"`
	ScheduledAt  *time.Time `json:"scheduled_at"`
}

// PostView decorates a post for API responses.
type PostView struct {
	model.Post
	AuthorName   string              `json:"author_name"`
	AuthorAvatar string              `json:"author_avatar"`
	CategorySlug string              `json:"category_slug"`
	CategoryName string              `json:"category_name"`
	TagList      []string            `json:"tag_list"`
	Liked        bool                `json:"liked"`
	Favorited    bool                `json:"favorited"`
	CanEdit      bool                `json:"can_edit"`
	Locked       bool                `json:"locked"`
	Excerpt      string              `json:"excerpt,omitempty"`
	Collections  []PostCollectionRef `json:"collections,omitempty"`
	Paywall      *Paywall            `json:"paywall,omitempty"`
}

const (
	maxTitleLen    = 190
	maxPostBody    = 400_000
	maxTagsPerPost = 10
)

// CreatePost persists a new post and applies moderation.
func (s *Service) CreatePost(ctx context.Context, authorID uint64, in PostInput) (*model.Post, error) {
	if s.maintenanceMode(ctx) {
		return nil, fmt.Errorf("%w: site is in maintenance mode", ErrForbidden)
	}
	if err := s.normalizePostInput(&in); err != nil {
		return nil, err
	}
	if in.CategoryID == 0 {
		var first model.Category
		if err := s.DB.WithContext(ctx).Order("sort_order ASC, id ASC").Take(&first).Error; err == nil {
			in.CategoryID = first.ID
		}
	}
	if in.CategoryID != 0 {
		var cat model.Category
		if err := s.DB.WithContext(ctx).Take(&cat, in.CategoryID).Error; err != nil {
			return nil, Invalid("category not found")
		}
		if cat.Visibility == model.VisPrivate {
			return nil, fmt.Errorf("%w: category is private", ErrForbidden)
		}
	}
	status := model.PostDraft
	if in.Status == model.PostPublished || in.Status == model.PostScheduled {
		status = in.Status
	}

	cleanHTML := s.San.HTML(in.ContentHTML)
	text := s.San.Text(in.ContentHTML)
	if len([]rune(text)) > maxPostBody {
		return nil, Invalid("content too long")
	}

	// The verdict is reached on the original text; masking happens afterwards,
	// otherwise the dictionary would be scanning its own asterisks.
	decision, err := s.moderate(ctx, authorID, "post", in.Title+"\n"+text)
	if err != nil {
		return nil, err
	}
	title, _ := s.ScanWords(ctx, in.Title)
	text, _ = s.ScanWords(ctx, text)
	// The HTML is scanned on its own so an exempt link keeps its path while the
	// same word elsewhere in the post is still replaced.
	cleanHTML, _ = s.ScanWords(ctx, cleanHTML)
	summary := text
	if len([]rune(summary)) > 200 {
		summary = string([]rune(summary)[:200]) + "…"
	}
	if decision.Action == "block" && status == model.PostPublished {
		return nil, fmt.Errorf("%w: content violates community rules (%s)", ErrForbidden, decision.Reason)
	}
	// Three pre-publication policies:
	//   risk (default) – only AI/wordlist hits wait for a human
	//   all            – every post waits, unless written by staff
	//   off            – nothing waits; the wordlist block still applies
	switch s.settingString(ctx, "moderation.post_mode", "risk") {
	case "all":
		if status == model.PostPublished && middleware.RoleRank(s.userRole(ctx, authorID)) < 5 {
			status = model.PostPending
		}
	case "off":
		// keep published even if the assistant suggested a review
	default:
		if decision.Action == "review" {
			status = model.PostPending
		}
	}

	now := Now()
	p := model.Post{
		PublicID: NewPublicID(), AuthorID: authorID, CategoryID: in.CategoryID,
		ChannelID: in.ChannelID, Title: title, Summary: summary,
		ContentHTML: cleanHTML, ContentText: text, CoverURL: in.CoverURL,
		Status: status, Visibility: in.Visibility, Nsfw: in.Nsfw,
		Tags: mustJSON(in.Tags),
	}
	p.AllowComment = in.AllowComment == nil || *in.AllowComment
	if status == model.PostPublished {
		p.PublishedAt = &now
		p.HotScore = 1
	}
	if in.ScheduledAt != nil && status == model.PostScheduled {
		p.ScheduledAt = in.ScheduledAt
	}

	err = s.tx(ctx, func(tx *gorm.DB) error {
		if err := tx.Create(&p).Error; err != nil {
			return err
		}
		if in.CategoryID != 0 {
			tx.Model(&model.Category{}).Where("id = ?", in.CategoryID).
				UpdateColumn("post_count", gorm.Expr("post_count + 1"))
		}
		if in.ChannelID != 0 {
			tx.Model(&model.Channel{}).Where("id = ?", in.ChannelID).
				UpdateColumn("post_count", gorm.Expr("post_count + 1"))
		}
		if status == model.PostPublished {
			tx.Model(&model.User{}).Where("id = ?", authorID).
				UpdateColumn("post_count", gorm.Expr("post_count + 1"))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if status == model.PostPublished {
		s.indexPost(ctx, &p)
		s.AwardPoints(ctx, authorID, 10, "post.publish", "post", p.ID, "published a post")
		s.bumpTask(ctx, authorID, "post.create")
		s.publishEvent(ctx, "post.published", map[string]interface{}{
			"post_id": p.ID, "public_id": p.PublicID, "author_id": authorID, "title": p.Title,
		})
		s.notifyFollowers(ctx, authorID, &p)
	}
	return &p, nil
}

func (s *Service) normalizePostInput(in *PostInput) error {
	in.Title = strings.TrimSpace(in.Title)
	if len([]rune(in.Title)) < 2 || len([]rune(in.Title)) > maxTitleLen {
		return Invalid("title must be 2-%d characters", maxTitleLen)
	}
	if strings.TrimSpace(in.ContentHTML) == "" {
		return Invalid("content is required")
	}
	if in.Visibility == "" {
		in.Visibility = model.VisPublic
	}
	switch in.Visibility {
	case model.VisPublic, model.VisFollowers, model.VisPrivate:
	default:
		return Invalid("invalid visibility")
	}
	switch in.Status {
	case "", model.PostDraft, model.PostPublished, model.PostScheduled:
	default:
		return Invalid("invalid status")
	}
	if len(in.Tags) > maxTagsPerPost {
		return Invalid("at most %d tags are allowed", maxTagsPerPost)
	}
	cleaned := make([]string, 0, len(in.Tags))
	seen := map[string]bool{}
	for _, t := range in.Tags {
		t = strings.TrimSpace(strings.TrimPrefix(t, "#"))
		if t == "" || len([]rune(t)) > 24 || seen[strings.ToLower(t)] {
			continue
		}
		seen[strings.ToLower(t)] = true
		cleaned = append(cleaned, t)
	}
	in.Tags = cleaned
	return nil
}

func mustJSON(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// indexPost updates the PostgreSQL full-text column when it is available.
func (s *Service) indexPost(ctx context.Context, p *model.Post) {
	if s.DB.Dialector.Name() != "postgres" {
		return
	}
	s.DB.Exec(`UPDATE posts SET search_vector = to_tsvector('simple', coalesce(title,'') || ' ' || coalesce(content_text,'')) WHERE id = ?`, p.ID)
}

func (s *Service) notifyFollowers(ctx context.Context, authorID uint64, p *model.Post) {
	go func() {
		bg, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var followers []uint64
		s.DB.WithContext(bg).Model(&model.Follow{}).Where("followee_id = ?", authorID).
			Order("id DESC").Limit(500).Pluck("follower_id", &followers)
		for _, uid := range followers {
			s.Notify(bg, NotifyInput{
				UserID: uid, Type: "system", ActorID: authorID, TargetType: "post", TargetID: p.ID,
				Title: "New post from someone you follow", Body: p.Title, URL: "/p/" + p.PublicID,
			})
		}
	}()
}

// UpdatePost updates an owned post (moderators may edit any post).
func (s *Service) UpdatePost(ctx context.Context, actorID uint64, isMod bool, postID uint64, in PostInput) (*model.Post, error) {
	var p model.Post
	if err := s.DB.WithContext(ctx).Take(&p, postID).Error; err != nil {
		return nil, ErrNotFound
	}
	if p.AuthorID != actorID && !isMod {
		return nil, ErrForbidden
	}
	if err := s.normalizePostInput(&in); err != nil {
		return nil, err
	}
	cleanHTML := s.San.HTML(in.ContentHTML)
	text := s.San.Text(in.ContentHTML)
	// Edits pass through the same filter as creation, so masking cannot be
	// undone by updating a published post.
	title, _ := s.ScanWords(ctx, in.Title)
	text, _ = s.ScanWords(ctx, text)
	cleanHTML, _ = s.ScanWords(ctx, cleanHTML)
	updates := map[string]interface{}{
		"title": title, "content_html": cleanHTML, "content_text": text,
		"cover_url": in.CoverURL, "visibility": in.Visibility, "nsfw": in.Nsfw,
		"tags": mustJSON(in.Tags), "category_id": in.CategoryID,
	}
	if in.AllowComment != nil {
		updates["allow_comment"] = *in.AllowComment
	}
	if p.Status == model.PostDraft && in.Status == model.PostPublished {
		now := Now()
		updates["status"] = model.PostPublished
		updates["published_at"] = now
		updates["hot_score"] = 1.0
	}
	if err := s.DB.WithContext(ctx).Model(&model.Post{}).Where("id = ?", postID).Updates(updates).Error; err != nil {
		return nil, err
	}
	s.DB.WithContext(ctx).Take(&p, postID)
	s.indexPost(ctx, &p)
	return &p, nil
}

// DeletePost soft-deletes a post and records who removed it.
func (s *Service) DeletePost(ctx context.Context, actorID uint64, isMod bool, postID uint64, reason string) error {
	var p model.Post
	if err := s.DB.WithContext(ctx).Take(&p, postID).Error; err != nil {
		return ErrNotFound
	}
	if p.AuthorID != actorID && !isMod {
		return ErrForbidden
	}
	status := model.PostRemoved
	if p.AuthorID == actorID && !isMod {
		status = model.PostRemoved
	}
	if err := s.DB.WithContext(ctx).Model(&model.Post{}).Where("id = ?", postID).Updates(map[string]interface{}{
		"status": status, "removed_by": actorID, "removed_reason": truncate(reason, 240),
		"deleted_at": Now(),
	}).Error; err != nil {
		return err
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "post.remove", TargetType: "post", TargetID: postID, Detail: reason})
	s.publishEvent(ctx, "post.removed", map[string]interface{}{"post_id": postID, "reason": reason})
	if p.AuthorID != actorID {
		s.Notify(ctx, NotifyInput{UserID: p.AuthorID, Type: "moderation", ActorID: actorID,
			TargetType: "post", TargetID: postID, Title: "Your post was removed", Body: reason})
	}
	return nil
}

// SetPostFlag toggles pin / feature.
func (s *Service) SetPostFlag(ctx context.Context, postID uint64, flag string, value bool) error {
	var col string
	switch flag {
	case "pinned":
		col = "pinned"
	case "featured":
		col = "featured"
	default:
		return Invalid("unsupported flag")
	}
	res := s.DB.WithContext(ctx).Model(&model.Post{}).Where("id = ?", postID).Update(col, value)
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// TogglePostLike likes or unlikes a post.
func (s *Service) TogglePostLike(ctx context.Context, userID, postID uint64) (bool, int64, error) {
	var p model.Post
	if err := s.DB.WithContext(ctx).Take(&p, postID).Error; err != nil {
		return false, 0, ErrNotFound
	}
	if !s.visibleTo(ctx, userID, p.AuthorID, p.Visibility) {
		return false, 0, ErrForbidden
	}
	liked := false
	var count int64
	err := s.tx(ctx, func(tx *gorm.DB) error {
		var existing model.PostLike
		err := tx.Where("post_id = ? AND user_id = ?", postID, userID).Take(&existing).Error
		switch {
		case err == nil:
			if e := tx.Delete(&existing).Error; e != nil {
				return e
			}
			if e := tx.Model(&model.Post{}).Where("id = ?", postID).
				UpdateColumn("like_count", gorm.Expr("MAX(like_count - 1, 0)")).Error; e != nil {
				return e
			}
		case err == gorm.ErrRecordNotFound:
			if e := tx.Create(&model.PostLike{PostID: postID, UserID: userID}).Error; e != nil {
				return e
			}
			if e := tx.Model(&model.Post{}).Where("id = ?", postID).
				UpdateColumn("like_count", gorm.Expr("like_count + 1")).Error; e != nil {
				return e
			}
			liked = true
		default:
			return err
		}
		return tx.Model(&model.Post{}).Select("like_count").Where("id = ?", postID).Scan(&count).Error
	})
	if err != nil {
		return false, 0, err
	}
	if liked {
		s.Notify(ctx, NotifyInput{UserID: p.AuthorID, Type: "like", ActorID: userID,
			TargetType: "post", TargetID: postID, Title: "Someone liked your post", Body: p.Title,
			URL: "/p/" + p.PublicID})
		s.AwardPoints(ctx, p.AuthorID, 1, "post.liked", "post", postID, "")
	}
	return liked, count, nil
}

// TogglePostFavorite bookmarks a post.
func (s *Service) TogglePostFavorite(ctx context.Context, userID, postID uint64) (bool, error) {
	var p model.Post
	if err := s.DB.WithContext(ctx).Take(&p, postID).Error; err != nil {
		return false, ErrNotFound
	}
	faved := false
	err := s.tx(ctx, func(tx *gorm.DB) error {
		var existing model.PostFavorite
		err := tx.Where("post_id = ? AND user_id = ?", postID, userID).Take(&existing).Error
		switch {
		case err == nil:
			if e := tx.Delete(&existing).Error; e != nil {
				return e
			}
			return tx.Model(&model.Post{}).Where("id = ?", postID).
				UpdateColumn("fav_count", gorm.Expr("MAX(fav_count - 1, 0)")).Error
		case err == gorm.ErrRecordNotFound:
			if e := tx.Create(&model.PostFavorite{PostID: postID, UserID: userID}).Error; e != nil {
				return e
			}
			faved = true
			return tx.Model(&model.Post{}).Where("id = ?", postID).
				UpdateColumn("fav_count", gorm.Expr("fav_count + 1")).Error
		default:
			return err
		}
	})
	return faved, err
}

// PostDetail returns a post with viewer-specific flags.
func (s *Service) PostDetail(ctx context.Context, viewerID, postID uint64, publicID string) (*PostView, error) {
	q := s.DB.WithContext(ctx).Model(&model.Post{})
	if publicID != "" {
		q = q.Where("public_id = ?", publicID)
	} else {
		q = q.Where("id = ?", postID)
	}
	var p model.Post
	if err := q.Take(&p).Error; err != nil {
		return nil, ErrNotFound
	}
	if p.Status != model.PostPublished && p.Status != model.PostPending && p.AuthorID != viewerID {
		return nil, ErrNotFound
	}
	if !s.visibleTo(ctx, viewerID, p.AuthorID, p.Visibility) {
		return nil, ErrForbidden
	}
	// View counter is best effort and excluded from the author's own views.
	// Signed-in readers are counted at most once per 10 minutes per post, so a
	// refresh loop cannot hammer the posts row with UPDATEs.
	if viewerID != p.AuthorID {
		countIt := true
		if viewerID != 0 {
			key := fmt.Sprintf("post:view:%d:%d", p.ID, viewerID)
			if _, seen := s.Cache.Get(ctx, key); seen {
				countIt = false
			} else {
				_ = s.Cache.Set(ctx, key, "1", 10*time.Minute)
			}
		}
		if countIt {
			s.DB.Model(&model.Post{}).Where("id = ?", p.ID).
				UpdateColumn("view_count", gorm.Expr("view_count + 1"))
			p.ViewCount++
		}
	}
	view, err := s.decoratePosts(ctx, viewerID, []model.Post{p})
	if err != nil {
		return nil, err
	}
	// Paid post: the body and summary stay server-side until an entitlement
	// exists. The client gets a paywall card instead of the content.
	if !view.CanEdit && s.Cfg.ModuleEnabled("marketplace") {
		if pw := s.PaywallFor(ctx, viewerID, &p); pw != nil {
			view.Locked = true
			view.Paywall = pw
			view.ContentHTML = ""
			view.ContentText = ""
			view.Summary = ""
		}
	}
	return view, nil
}

func (s *Service) decoratePosts(ctx context.Context, viewerID uint64, posts []model.Post) (*PostView, error) {
	views, err := s.decoratePostList(ctx, viewerID, posts)
	if err != nil {
		return nil, err
	}
	if len(views) == 0 {
		return nil, ErrNotFound
	}
	return &views[0], nil
}

func (s *Service) decoratePostList(ctx context.Context, viewerID uint64, posts []model.Post) ([]PostView, error) {
	if len(posts) == 0 {
		return []PostView{}, nil
	}
	ids := make([]uint64, 0, len(posts))
	authorIDs := make([]uint64, 0, len(posts))
	catIDs := make([]uint64, 0, len(posts))
	for _, p := range posts {
		ids = append(ids, p.ID)
		authorIDs = append(authorIDs, p.AuthorID)
		if p.CategoryID != 0 {
			catIDs = append(catIDs, p.CategoryID)
		}
	}
	type authorRow struct {
		ID       uint64
		Username string
		Nickname string
		Avatar   string
	}
	authors := map[uint64]authorRow{}
	var rows []authorRow
	s.DB.WithContext(ctx).Table("users").
		Select("users.id, users.username, COALESCE(user_profiles.nickname, users.username) AS nickname, COALESCE(user_profiles.avatar_url,'') AS avatar").
		Joins("LEFT JOIN user_profiles ON user_profiles.user_id = users.id").
		Where("users.id IN ?", authorIDs).Scan(&rows)
	for _, r := range rows {
		authors[r.ID] = r
	}
	cats := map[uint64]model.Category{}
	if len(catIDs) > 0 {
		var cs []model.Category
		s.DB.WithContext(ctx).Where("id IN ?", catIDs).Find(&cs)
		for _, c := range cs {
			cats[c.ID] = c
		}
	}
	liked := map[uint64]bool{}
	faved := map[uint64]bool{}
	if viewerID != 0 {
		var likes []model.PostLike
		s.DB.WithContext(ctx).Where("user_id = ? AND post_id IN ?", viewerID, ids).Find(&likes)
		for _, l := range likes {
			liked[l.PostID] = true
		}
		var favs []model.PostFavorite
		s.DB.WithContext(ctx).Where("user_id = ? AND post_id IN ?", viewerID, ids).Find(&favs)
		for _, f := range favs {
			faved[f.PostID] = true
		}
	}
	colRefs := s.postCollectionRefs(ctx, viewerID, posts)
	out := make([]PostView, 0, len(posts))
	for _, p := range posts {
		v := PostView{Post: p, Collections: colRefs[p.ID]}
		if a, ok := authors[p.AuthorID]; ok {
			v.AuthorName = a.Nickname
			if v.AuthorName == "" {
				v.AuthorName = a.Username
			}
			v.AuthorAvatar = a.Avatar
		}
		if c, ok := cats[p.CategoryID]; ok {
			v.CategorySlug, v.CategoryName = c.Slug, c.Name
		}
		var tags []string
		_ = json.Unmarshal([]byte(p.Tags), &tags)
		v.TagList = tags
		v.Liked, v.Favorited = liked[p.ID], faved[p.ID]
		v.CanEdit = viewerID != 0 && (viewerID == p.AuthorID)
		// A feed card without a summary used to be a bare title; hand the
		// client a short plain-text excerpt so every card carries some body.
		if v.Summary == "" {
			v.Excerpt = excerptText(p.ContentText, 180)
		}
		out = append(out, v)
	}
	return out, nil
}

// PostQuery describes a post listing request.
type PostQuery struct {
	CategoryID uint64
	AuthorID   uint64
	Tag        string
	Keyword    string
	Sort       string // new | hot | top
	Page       int
	Size       int
	Statuses   []string
}

// ListPosts returns a page of posts visible to the viewer.
func (s *Service) ListPosts(ctx context.Context, viewerID uint64, q PostQuery) ([]PostView, map[string]interface{}, error) {
	db := s.DB.WithContext(ctx).Model(&model.Post{})
	if len(q.Statuses) == 0 {
		db = db.Where("status = ?", model.PostPublished)
	} else {
		db = db.Where("status IN ?", q.Statuses)
	}
	if q.CategoryID != 0 {
		db = db.Where("category_id = ?", q.CategoryID)
	}
	if q.AuthorID != 0 {
		db = db.Where("author_id = ?", q.AuthorID)
	}
	if q.Tag != "" {
		db = db.Where("tags LIKE ?", "%"+q.Tag+"%")
	}
	if q.Keyword != "" {
		db = s.applyTextSearch(ctx, db, q.Keyword)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, nil, err
	}
	switch q.Sort {
	case "hot":
		db = db.Order("pinned DESC, hot_score DESC, id DESC")
	case "top":
		db = db.Order("pinned DESC, like_count DESC, id DESC")
	default:
		db = db.Order("pinned DESC, published_at DESC NULLS LAST, id DESC")
	}
	var posts []model.Post
	if err := db.Scopes(paginate(q.Page, q.Size)).Find(&posts).Error; err != nil {
		return nil, nil, err
	}
	views, err := s.decoratePostList(ctx, viewerID, posts)
	if err != nil {
		return nil, nil, err
	}
	return views, slicePage(q.Page, q.Size, total), nil
}

// TagPreference is one row of a member's tag settings.
type TagPreference struct {
	Tag       string `json:"tag"`
	Following bool   `json:"following"`
	Muted     bool   `json:"muted"`
}

// TagPreferences returns every tag the member follows or mutes.
func (s *Service) TagPreferences(ctx context.Context, userID uint64) ([]TagPreference, error) {
	out := []TagPreference{}
	if userID == 0 {
		return out, nil
	}
	var rows []model.TagFollow
	if err := s.DB.WithContext(ctx).Where("user_id = ?", userID).
		Order("tag ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		out = append(out, TagPreference{Tag: r.Tag, Following: r.Following, Muted: r.Muted})
	}
	return out, nil
}

// SetTagPreference upserts follow/mute flags for one tag. An empty tag or an
// over-long tag is rejected instead of silently written, and a row that ends up
// with both flags off is deleted so the table does not grow with dead records.
func (s *Service) SetTagPreference(ctx context.Context, userID uint64, tag string, following, muted bool) error {
	if userID == 0 {
		return ErrForbidden
	}
	tag = strings.TrimSpace(strings.TrimPrefix(tag, "#"))
	if tag == "" || len([]rune(tag)) > 48 {
		return Invalid("标签名不能为空且不超过 48 个字")
	}
	return s.tx(ctx, func(tx *gorm.DB) error {
		var row model.TagFollow
		err := tx.Where("user_id = ? AND tag = ?", userID, tag).Take(&row).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}
		if !following && !muted {
			if err == nil {
				return tx.Delete(&row).Error
			}
			return nil
		}
		if err == gorm.ErrRecordNotFound {
			return tx.Create(&model.TagFollow{UserID: userID, Tag: tag, Following: following, Muted: muted}).Error
		}
		return tx.Model(&row).Updates(map[string]interface{}{"following": following, "muted": muted}).Error
	})
}

// MutedTags is the muted-tag list used to filter feeds.
func (s *Service) MutedTags(ctx context.Context, userID uint64) []string {
	if userID == 0 {
		return nil
	}
	var tags []string
	s.DB.WithContext(ctx).Model(&model.TagFollow{}).
		Where("user_id = ? AND muted = ?", userID, true).Limit(50).Pluck("tag", &tags)
	return tags
}

// TrendingTags returns the most used tags.
func (s *Service) TrendingTags(ctx context.Context, limit int) ([]model.Tag, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var tags []model.Tag
	err := s.DB.WithContext(ctx).Order("use_count DESC, id DESC").Limit(limit).Find(&tags).Error
	return tags, err
}

// updateHotScore recomputes the ranking score with time decay.
func hotScore(likes, comments, views, favs int64, published *time.Time) float64 {
	base := float64(likes)*3 + float64(comments)*5 + float64(favs)*4 + float64(views)*0.2
	age := 2.0
	if published != nil {
		age += Now().Sub(*published).Hours()
	}
	return base / math.Pow(age, 1.5)
}

// RecountHotScores refreshes cached ranking for the most recent posts.
func (s *Service) RecountHotScores(ctx context.Context) error {
	var posts []model.Post
	if err := s.DB.WithContext(ctx).Where("status = ?", model.PostPublished).
		Order("id DESC").Limit(500).Find(&posts).Error; err != nil {
		return err
	}
	for _, p := range posts {
		score := hotScore(p.LikeCount, p.CommentCount, p.ViewCount, p.FavCount, p.PublishedAt)
		s.DB.Model(&model.Post{}).Where("id = ?", p.ID).UpdateColumn("hot_score", score)
	}
	return nil
}

// sortByScore is used by the recommendation feed for non-SQL ranking.
func sortByScore(items []model.Post) {
	sort.SliceStable(items, func(i, j int) bool {
		si := hotScore(items[i].LikeCount, items[i].CommentCount, items[i].ViewCount, items[i].FavCount, items[i].PublishedAt)
		sj := hotScore(items[j].LikeCount, items[j].CommentCount, items[j].ViewCount, items[j].FavCount, items[j].PublishedAt)
		return si > sj
	})
}

// RelatedPosts suggests reading next to a post: same category first, then posts
// sharing a tag, deduplicated and excluding the post itself.
// excerptText flattens whitespace and cuts at a rune boundary.
func excerptText(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func (s *Service) RelatedPosts(ctx context.Context, viewerID, postID uint64, limit int) ([]PostView, error) {
	var post model.Post
	if err := s.DB.WithContext(ctx).Take(&post, postID).Error; err != nil {
		return nil, ErrNotFound
	}
	if post.Status != model.PostPublished {
		return []PostView{}, nil
	}
	if limit <= 0 || limit > 12 {
		limit = 4
	}
	seen := map[uint64]bool{post.ID: true}
	var picked []model.Post

	collect := func(db *gorm.DB) {
		var rows []model.Post
		if err := db.Limit(limit * 2).Find(&rows).Error; err != nil {
			return
		}
		for _, r := range rows {
			if seen[r.ID] || len(picked) >= limit {
				continue
			}
			seen[r.ID] = true
			picked = append(picked, r)
		}
	}
	base := func() *gorm.DB {
		return s.DB.WithContext(ctx).Model(&model.Post{}).
			Where("status = ? AND visibility = ?", model.PostPublished, "public").
			Order("hot_score DESC, id DESC")
	}
	if post.CategoryID != 0 {
		collect(base().Where("category_id = ? AND id <> ?", post.CategoryID, post.ID))
	}
	var tags []string
	if json.Unmarshal([]byte(post.Tags), &tags) == nil {
		for _, t := range tags {
			if len(picked) >= limit {
				break
			}
			collect(base().Where("tags LIKE ? AND id <> ?", "%"+t+"%", post.ID))
		}
	}
	if len(picked) == 0 && post.CategoryID == 0 {
		collect(base().Where("id <> ?", post.ID))
	}
	return s.decoratePostList(ctx, viewerID, picked)
}
