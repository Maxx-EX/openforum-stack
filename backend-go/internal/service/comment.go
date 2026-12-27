package service

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/middleware"
	"github.com/openforum/openforum/backend-go/internal/model"
)

// CommentView decorates a comment with author info and replies.
type CommentView struct {
	model.Comment
	AuthorName   string        `json:"author_name"`
	AuthorAvatar string        `json:"author_avatar"`
	Liked        bool          `json:"liked"`
	CanDelete    bool          `json:"can_delete"`
	Replies      []CommentView `json:"replies,omitempty"`
}

// CreateComment adds a comment or reply. Moderation may queue it.
func (s *Service) CreateComment(ctx context.Context, authorID, postID, parentID uint64, content, ip string) (*model.Comment, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, Invalid("comment content is required")
	}
	if len([]rune(content)) > 5000 {
		return nil, Invalid("comment too long")
	}
	var post model.Post
	if err := s.DB.WithContext(ctx).Take(&post, postID).Error; err != nil {
		return nil, ErrNotFound
	}
	if post.Status != model.PostPublished && post.AuthorID != authorID {
		return nil, ErrNotFound
	}
	if !post.AllowComment {
		return nil, Invalid("comments are disabled for this post")
	}
	if !s.visibleTo(ctx, authorID, post.AuthorID, post.Visibility) {
		return nil, ErrForbidden
	}
	if s.blockedBetween(ctx, authorID, post.AuthorID) {
		return nil, ErrForbidden
	}

	var parent model.Comment
	rootID := uint64(0)
	if parentID != 0 {
		if err := s.DB.WithContext(ctx).Take(&parent, parentID).Error; err != nil {
			return nil, Invalid("parent comment not found")
		}
		if parent.PostID != postID {
			return nil, Invalid("parent comment belongs to another post")
		}
		rootID = parent.RootID
		if rootID == 0 {
			rootID = parent.ID
		}
	}

	// Decide on the original text, then mask: checking the already-masked copy
	// would hide the very words the dictionary needs to see.
	decision, err := s.moderate(ctx, authorID, "comment", content)
	if err != nil {
		return nil, err
	}
	content = s.MaskText(ctx, content)
	status := model.CommentApproved
	if decision.Action == "block" {
		return nil, Invalid("comment violates community rules")
	}
	switch s.settingString(ctx, "moderation.comment_mode", "risk") {
	case "all":
		if middleware.RoleRank(s.userRole(ctx, authorID)) < 5 {
			status = model.CommentPending
		}
	case "off":
		// publish immediately; blocked words are still rejected above
	default:
		if decision.Action == "review" {
			status = model.CommentPending
		}
	}

	c := model.Comment{
		PostID: postID, AuthorID: authorID, ParentID: parentID, RootID: rootID,
		Content: s.San.Text(content), Status: status, IP: ip,
	}
	if parentID != 0 && parent.AuthorID != 0 {
		c.ReplyToUID = parent.AuthorID
	}
	err = s.tx(ctx, func(tx *gorm.DB) error {
		if err := tx.Create(&c).Error; err != nil {
			return err
		}
		if status == model.CommentApproved {
			if err := tx.Model(&model.Post{}).Where("id = ?", postID).
				UpdateColumn("comment_count", gorm.Expr("comment_count + 1")).Error; err != nil {
				return err
			}
			if rootID != 0 {
				tx.Model(&model.Comment{}).Where("id = ?", rootID).
					UpdateColumn("reply_count", gorm.Expr("reply_count + 1"))
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if status == model.CommentApproved {
		s.AwardPoints(ctx, authorID, 2, "comment.create", "comment", c.ID, "")
		s.bumpTask(ctx, authorID, "comment.create")
		s.publishEvent(ctx, "comment.created", map[string]interface{}{
			"comment_id": c.ID, "post_id": postID, "author_id": authorID,
		})
		s.Notify(ctx, NotifyInput{UserID: post.AuthorID, Type: "comment", ActorID: authorID,
			TargetType: "post", TargetID: postID, Title: "New comment on your post",
			Body: truncate(c.Content, 120), URL: "/post/" + post.PublicID})
		if c.ReplyToUID != 0 && c.ReplyToUID != post.AuthorID {
			s.Notify(ctx, NotifyInput{UserID: c.ReplyToUID, Type: "reply", ActorID: authorID,
				TargetType: "comment", TargetID: c.ID, Title: "Someone replied to you",
				Body: truncate(c.Content, 120), URL: "/post/" + post.PublicID})
		}
		s.mentionNotify(ctx, authorID, c.Content, "comment", c.ID, post.PublicID)
	}
	return &c, nil
}

// mentionNotify resolves @username mentions and notifies those users.
func (s *Service) mentionNotify(ctx context.Context, actorID uint64, text, targetType string, targetID uint64, postPublicID string) {
	names := parseMentions(text)
	if len(names) == 0 {
		return
	}
	var users []model.User
	s.DB.WithContext(ctx).Where("username IN ?", names).Limit(20).Find(&users)
	for _, u := range users {
		s.Notify(ctx, NotifyInput{UserID: u.ID, Type: "mention", ActorID: actorID,
			TargetType: targetType, TargetID: targetID, Title: "You were mentioned",
			Body: truncate(text, 120), URL: "/post/" + postPublicID})
	}
}

func parseMentions(text string) []string {
	out := []string{}
	seen := map[string]bool{}
	for i := 0; i < len(text); i++ {
		if text[i] != '@' {
			continue
		}
		j := i + 1
		for j < len(text) {
			c := text[j]
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
				j++
				continue
			}
			break
		}
		if j > i+1 {
			name := text[i+1 : j]
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
		i = j - 1
		if len(out) >= 10 {
			break
		}
	}
	return out
}

// ListComments returns a comment tree for a post.
func (s *Service) ListComments(ctx context.Context, viewerID, postID uint64, sort string, page, size int) ([]CommentView, map[string]interface{}, error) {
	q := s.DB.WithContext(ctx).Model(&model.Comment{}).
		Where("post_id = ? AND status IN ? AND parent_id = 0", postID, []string{model.CommentApproved})
	var total int64
	q.Count(&total)
	order := "pinned DESC, id ASC"
	if sort == "hot" {
		order = "pinned DESC, like_count DESC, id ASC"
	} else if sort == "new" {
		order = "pinned DESC, id DESC"
	}
	var roots []model.Comment
	if err := q.Order(order).Scopes(paginate(page, size)).Find(&roots).Error; err != nil {
		return nil, nil, err
	}
	rootIDs := make([]uint64, 0, len(roots))
	for _, r := range roots {
		rootIDs = append(rootIDs, r.ID)
	}
	replies := []model.Comment{}
	if len(rootIDs) > 0 {
		s.DB.WithContext(ctx).Where("root_id IN ? AND status = ? AND parent_id <> 0", rootIDs, model.CommentApproved).
			Order("id ASC").Limit(200).Find(&replies)
	}
	views, err := s.decorateComments(ctx, viewerID, append(roots, replies...))
	if err != nil {
		return nil, nil, err
	}
	byRoot := map[uint64][]CommentView{}
	rootsOut := []CommentView{}
	for _, v := range views {
		if v.ParentID == 0 {
			rootsOut = append(rootsOut, v)
		} else {
			byRoot[v.RootID] = append(byRoot[v.RootID], v)
		}
	}
	for i := range rootsOut {
		rootsOut[i].Replies = byRoot[rootsOut[i].ID]
	}
	return rootsOut, slicePage(page, size, total), nil
}

func (s *Service) decorateComments(ctx context.Context, viewerID uint64, comments []model.Comment) ([]CommentView, error) {
	if len(comments) == 0 {
		return []CommentView{}, nil
	}
	ids := make([]uint64, 0, len(comments))
	authors := make([]uint64, 0, len(comments))
	postAuthors := map[uint64]uint64{}
	for _, c := range comments {
		ids = append(ids, c.ID)
		authors = append(authors, c.AuthorID)
	}
	type row struct {
		ID       uint64
		Username string
		Nickname string
		Avatar   string
	}
	var rows []row
	s.DB.WithContext(ctx).Table("users").
		Select("users.id, users.username, COALESCE(user_profiles.nickname, users.username) AS nickname, COALESCE(user_profiles.avatar_url,'') AS avatar").
		Joins("LEFT JOIN user_profiles ON user_profiles.user_id = users.id").
		Where("users.id IN ?", authors).Scan(&rows)
	names := map[uint64]row{}
	for _, r := range rows {
		names[r.ID] = r
	}
	liked := map[uint64]bool{}
	if viewerID != 0 {
		var likes []model.CommentLike
		s.DB.WithContext(ctx).Where("user_id = ? AND comment_id IN ?", viewerID, ids).Find(&likes)
		for _, l := range likes {
			liked[l.CommentID] = true
		}
	}
	_ = postAuthors
	out := make([]CommentView, 0, len(comments))
	for _, c := range comments {
		v := CommentView{Comment: c}
		if a, ok := names[c.AuthorID]; ok {
			v.AuthorName = a.Nickname
			if v.AuthorName == "" {
				v.AuthorName = a.Username
			}
			v.AuthorAvatar = a.Avatar
		}
		v.Liked = liked[c.ID]
		v.CanDelete = viewerID != 0 && viewerID == c.AuthorID
		out = append(out, v)
	}
	return out, nil
}

// DeleteComment soft-deletes a comment (authors) or removes it (moderators).
func (s *Service) DeleteComment(ctx context.Context, actorID uint64, isMod bool, commentID uint64, reason string) error {
	var c model.Comment
	if err := s.DB.WithContext(ctx).Take(&c, commentID).Error; err != nil {
		return ErrNotFound
	}
	if c.AuthorID != actorID && !isMod {
		return ErrForbidden
	}
	status := model.CommentDeleted
	err := s.tx(ctx, func(tx *gorm.DB) error {
		if err := tx.Model(&model.Comment{}).Where("id = ?", commentID).
			Updates(map[string]interface{}{"status": status, "removed_reason": reason}).Error; err != nil {
			return err
		}
		if c.Status == model.CommentApproved {
			return tx.Model(&model.Post{}).Where("id = ?", c.PostID).
				UpdateColumn("comment_count", gorm.Expr("MAX(comment_count - 1, 0)")).Error
		}
		return nil
	})
	if err != nil {
		return err
	}
	if isMod && c.AuthorID != actorID {
		s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "comment.remove", TargetType: "comment", TargetID: commentID, Detail: reason})
		s.Notify(ctx, NotifyInput{UserID: c.AuthorID, Type: "moderation", ActorID: actorID,
			TargetType: "comment", TargetID: commentID, Title: "Your comment was removed", Body: reason})
	}
	return nil
}

// ToggleCommentLike likes or unlikes a comment.
func (s *Service) ToggleCommentLike(ctx context.Context, userID, commentID uint64) (bool, int64, error) {
	var c model.Comment
	if err := s.DB.WithContext(ctx).Take(&c, commentID).Error; err != nil {
		return false, 0, ErrNotFound
	}
	if c.Status != model.CommentApproved {
		return false, 0, ErrNotFound
	}
	liked := false
	var count int64
	err := s.tx(ctx, func(tx *gorm.DB) error {
		var existing model.CommentLike
		err := tx.Where("comment_id = ? AND user_id = ?", commentID, userID).Take(&existing).Error
		switch {
		case err == nil:
			if e := tx.Delete(&existing).Error; e != nil {
				return e
			}
			if e := tx.Model(&model.Comment{}).Where("id = ?", commentID).
				UpdateColumn("like_count", gorm.Expr("MAX(like_count - 1, 0)")).Error; e != nil {
				return e
			}
		case err == gorm.ErrRecordNotFound:
			if e := tx.Create(&model.CommentLike{CommentID: commentID, UserID: userID}).Error; e != nil {
				return e
			}
			liked = true
			if e := tx.Model(&model.Comment{}).Where("id = ?", commentID).
				UpdateColumn("like_count", gorm.Expr("like_count + 1")).Error; e != nil {
				return e
			}
		default:
			return err
		}
		return tx.Model(&model.Comment{}).Select("like_count").Where("id = ?", commentID).Scan(&count).Error
	})
	if err != nil {
		return false, 0, err
	}
	if liked {
		s.Notify(ctx, NotifyInput{UserID: c.AuthorID, Type: "like", ActorID: userID,
			TargetType: "comment", TargetID: commentID, Title: "Someone liked your comment",
			Body: truncate(c.Content, 100)})
	}
	return liked, count, nil
}

// PinComment pins a comment to the top of its thread.
func (s *Service) PinComment(ctx context.Context, actorID uint64, isMod bool, commentID uint64, pinned bool) error {
	var c model.Comment
	if err := s.DB.WithContext(ctx).Take(&c, commentID).Error; err != nil {
		return ErrNotFound
	}
	// Only the post author or a moderator may curate a thread: without this an
	// arbitrary member could pin their own comment on somebody else's post.
	if !isMod {
		var p model.Post
		if err := s.DB.WithContext(ctx).Select("id, author_id").Take(&p, c.PostID).Error; err != nil {
			return ErrNotFound
		}
		if p.AuthorID != actorID {
			return ErrForbidden
		}
	}
	res := s.DB.WithContext(ctx).Model(&model.Comment{}).Where("id = ?", commentID).Update("pinned", pinned)
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "comment.pin", TargetType: "comment", TargetID: commentID})
	return nil
}
