package service

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/moderation"
)

// ModerationAction is the outcome of an automated check.
type ModerationAction string

const (
	ActionAllow  ModerationAction = "allow"
	ActionReview ModerationAction = "review"
	ActionBlock  ModerationAction = "block"
)

// ModerationDecision carries the verdict and its provenance.
type ModerationDecision struct {
	Action ModerationAction `json:"action"`
	Reason string           `json:"reason"`
	Labels []string         `json:"labels,omitempty"`
	Source string           `json:"source"` // dictionary | ai | human | combined
	Score  float64          `json:"score,omitempty"`
}

// moderate runs the dictionary then, when configured, the AI classifier.
// AI is advisory: a "block" coming only from AI is downgraded to "review" for
// high-risk categories so a human always confirms.
func (s *Service) moderate(ctx context.Context, userID uint64, kind, text string) (ModerationDecision, error) {
	// One linear pass over the text: no database round trip, no per-word
	// Contains loop. A 50k-character post scans in a few milliseconds.
	masked, hits := s.ScanWords(ctx, text)
	_ = masked
	decision := dictionaryDecision(hits)

	if s.AI != nil && s.AI.Enabled() {
		res, err := s.AI.Moderate(ctx, kind, text)
		if err == nil {
			decision.Score = res.Score
			if len(res.Labels) > 0 {
				decision.Labels = append(decision.Labels, res.Labels...)
			}
			switch res.Action {
			case "block":
				// Never auto-block on AI alone: queue for human review.
				decision.Action = ActionReview
				decision.Reason = "flagged by AI moderation"
				decision.Source = "ai"
			case "review":
				if decision.Action == ActionAllow {
					decision.Action = ActionReview
					decision.Reason = "suspected policy violation"
					decision.Source = "ai"
				}
			}
		}
	}
	if decision.Action != ActionAllow {
		decision.Labels = dedupe(decision.Labels)
	}
	return decision, nil
}

func maskWord(w string) string {
	r := []rune(w)
	if len(r) <= 1 {
		return "*"
	}
	return string(r[0]) + strings.Repeat("*", len(r)-1)
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// sensitiveWords loads the active dictionary with a 5 minute cache.
func (s *Service) sensitiveWords(ctx context.Context) ([]model.SensitiveWord, error) {
	key := "mod:words"
	if v, ok := s.Cache.Get(ctx, key); ok {
		lines := strings.Split(v, "\n")
		out := make([]model.SensitiveWord, 0, len(lines))
		for _, l := range lines {
			parts := strings.SplitN(l, "|", 2)
			if len(parts) == 2 {
				out = append(out, model.SensitiveWord{Word: parts[0], Level: parts[1]})
			}
		}
		return out, nil
	}
	var words []model.SensitiveWord
	if err := s.DB.WithContext(ctx).Where("active = ?", true).Find(&words).Error; err != nil {
		return nil, err
	}
	var sb strings.Builder
	for _, w := range words {
		sb.WriteString(w.Word + "|" + w.Level + "\n")
	}
	_ = s.Cache.Set(ctx, key, sb.String(), 5*time.Minute)
	return words, nil
}

// InvalidateModerationCache is called after dictionary edits.
func (s *Service) InvalidateModerationCache(ctx context.Context) {
	_ = s.Cache.Del(ctx, "mod:words")
	s.bumpFilterVersion(ctx)
}

// AddSensitiveWord inserts a term.
func (s *Service) AddSensitiveWord(ctx context.Context, word, level, category string) error {
	word = strings.TrimSpace(word)
	if word == "" {
		return Invalid("word is required")
	}
	switch level {
	case "block", "review", "replace":
	default:
		return Invalid("invalid level")
	}
	var existing model.SensitiveWord
	if err := s.DB.WithContext(ctx).Where("word = ?", word).Take(&existing).Error; err == nil {
		if err := s.DB.Model(&existing).Updates(map[string]interface{}{"level": level, "category": category, "active": true}).Error; err != nil {
			return err
		}
		s.InvalidateModerationCache(ctx)
		return nil
	}
	if err := s.DB.WithContext(ctx).Create(&model.SensitiveWord{Word: word, Level: level, Category: category, Active: true}).Error; err != nil {
		return err
	}
	s.InvalidateModerationCache(ctx)
	return nil
}

// ListSensitiveWords returns the dictionary page.
func (s *Service) ListSensitiveWords(ctx context.Context, keyword string, page, size int) ([]model.SensitiveWord, map[string]interface{}, error) {
	q := s.DB.WithContext(ctx).Model(&model.SensitiveWord{})
	if keyword != "" {
		q = q.Where("word LIKE ?", "%"+keyword+"%")
	}
	var total int64
	q.Count(&total)
	var rows []model.SensitiveWord
	if err := q.Order("id DESC").Scopes(paginate(page, size)).Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	return rows, slicePage(page, size, total), nil
}

// DeleteSensitiveWord deactivates a term.
func (s *Service) DeleteSensitiveWord(ctx context.Context, id uint64) error {
	if err := s.DB.WithContext(ctx).Model(&model.SensitiveWord{}).Where("id = ?", id).
		Update("active", false).Error; err != nil {
		return err
	}
	s.InvalidateModerationCache(ctx)
	return nil
}

// moderationQueue lists content waiting for review.
// moderationPostRow / moderationCommentRow add the dictionary hits that made an
// item pending. Admins can then filter the queue by the word that hit, instead
// of opening every item to guess why it was held.
type moderationPostRow struct {
	model.Post
	Hits []string `json:"hits"`
}

type moderationCommentRow struct {
	model.Comment
	Hits []string `json:"hits"`
}

func hitWords(hits []moderation.Hit) []string {
	out := make([]string, 0, len(hits))
	seen := map[string]bool{}
	for _, h := range hits {
		if h.Word == "" || seen[h.Word] {
			continue
		}
		seen[h.Word] = true
		out = append(out, h.Word)
	}
	return out
}

func (s *Service) ModerationQueue(ctx context.Context, page, size int, hit string) (map[string]interface{}, error) {
	var posts []model.Post
	var total int64
	s.DB.WithContext(ctx).Model(&model.Post{}).Where("status = ?", model.PostPending).Count(&total)
	if err := s.DB.WithContext(ctx).Where("status = ?", model.PostPending).
		Order("id ASC").Scopes(paginate(page, size)).Find(&posts).Error; err != nil {
		return nil, err
	}
	var comments []model.Comment
	var commentTotal int64
	s.DB.WithContext(ctx).Model(&model.Comment{}).Where("status = ?", model.CommentPending).Count(&commentTotal)
	if err := s.DB.WithContext(ctx).Where("status = ?", model.CommentPending).
		Order("id ASC").Scopes(paginate(page, size)).Find(&comments).Error; err != nil {
		return nil, err
	}

	postRows := make([]moderationPostRow, 0, len(posts))
	for _, p := range posts {
		_, hits := s.ScanWords(ctx, p.Title+"\n"+p.Summary+"\n"+p.ContentText)
		words := hitWords(hits)
		if hit != "" && !containsFold(words, hit) && !containsTextFold(p.Title, hit) {
			continue
		}
		postRows = append(postRows, moderationPostRow{Post: p, Hits: words})
	}
	commentRows := make([]moderationCommentRow, 0, len(comments))
	for _, c := range comments {
		_, hits := s.ScanWords(ctx, c.Content)
		words := hitWords(hits)
		if hit != "" && !containsFold(words, hit) && !containsTextFold(c.Content, hit) {
			continue
		}
		commentRows = append(commentRows, moderationCommentRow{Comment: c, Hits: words})
	}

	var pendingCerts int64
	s.DB.WithContext(ctx).Model(&model.CertificationRequest{}).
		Where("status = ?", "pending").Count(&pendingCerts)

	var openReports int64
	s.DB.WithContext(ctx).Model(&model.Report{}).Where("status = ?", model.ReportPending).Count(&openReports)

	return map[string]interface{}{
		"posts": postRows, "comments": commentRows,
		"counts": map[string]int64{
			"posts": total, "comments": commentTotal,
			"certifications": pendingCerts, "reports": openReports,
		},
		"page":       slicePage(page, size, total+commentTotal),
		"dictionary": s.ModerationStats(ctx),
	}, nil
}

func containsFold(hay []string, needle string) bool {
	needle = strings.ToLower(strings.TrimSpace(needle))
	for _, h := range hay {
		if strings.Contains(strings.ToLower(h), needle) {
			return true
		}
	}
	return false
}

func containsTextFold(text, needle string) bool {
	needle = strings.ToLower(strings.TrimSpace(needle))
	return needle != "" && strings.Contains(strings.ToLower(text), needle)
}

// ReviewContent approves or rejects pending content.
func (s *Service) ReviewContent(ctx context.Context, reviewerID uint64, kind string, id uint64, approve bool, note string) error {
	switch kind {
	case "post":
		var p model.Post
		if err := s.DB.WithContext(ctx).Take(&p, id).Error; err != nil {
			return ErrNotFound
		}
		updates := map[string]interface{}{"status": model.PostPublished}
		if approve {
			updates["published_at"] = Now()
			updates["hot_score"] = 1.0
		} else {
			updates["status"] = model.PostRemoved
			updates["removed_reason"] = note
			updates["removed_by"] = reviewerID
		}
		if err := s.DB.WithContext(ctx).Model(&model.Post{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			return err
		}
		s.Audit(ctx, AuditEvent{ActorID: reviewerID, Action: "moderation.post." + map[bool]string{true: "approve", false: "reject"}[approve],
			TargetType: "post", TargetID: id, Detail: note})
		title := "Your post is published"
		if !approve {
			title = "Your post was rejected"
		}
		s.Notify(ctx, NotifyInput{UserID: p.AuthorID, Type: "moderation", ActorID: reviewerID,
			TargetType: "post", TargetID: id, Title: title, Body: note})
	case "comment":
		var c model.Comment
		if err := s.DB.WithContext(ctx).Take(&c, id).Error; err != nil {
			return ErrNotFound
		}
		status := model.CommentApproved
		if !approve {
			status = model.CommentRejected
		}
		if err := s.DB.WithContext(ctx).Model(&model.Comment{}).Where("id = ?", id).Update("status", status).Error; err != nil {
			return err
		}
		if approve {
			s.DB.Model(&model.Post{}).Where("id = ?", c.PostID).
				UpdateColumn("comment_count", gorm.Expr("comment_count + 1"))
		}
		s.Audit(ctx, AuditEvent{ActorID: reviewerID, Action: "moderation.comment",
			TargetType: "comment", TargetID: id, Detail: note})
	default:
		return Invalid("unsupported content type")
	}
	return nil
}
