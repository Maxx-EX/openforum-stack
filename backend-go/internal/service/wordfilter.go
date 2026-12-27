package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/moderation"
)

// wordFilter returns the compiled dictionary matcher. It is rebuilt only when
// the operator changes the word list (the cache version is bumped by
// InvalidateModerationCache), so steady-state scans never touch the database.
func (s *Service) wordFilter(ctx context.Context) *moderation.Filter {
	version := "0"
	if v, ok := s.Cache.Get(ctx, "mod:wordver"); ok {
		version = v
	}
	s.filterMu.RLock()
	f, compiled := s.filter, s.filterVersion
	s.filterMu.RUnlock()
	if f != nil && compiled == version {
		return f
	}

	// Operator rules win over the built-ins: if the same word appears in both,
	// the first compiled rule (the database one) is the one that applies.
	rules := make([]moderation.Rule, 0, 320)
	var stored []model.SensitiveWord
	s.DB.WithContext(ctx).Where("active = ?", true).Order("id ASC").Find(&stored)
	for _, w := range stored {
		level := w.Level
		if level == "replace" || level == "review" || level == "block" {
		} else {
			level = moderation.LevelReview
		}
		rules = append(rules, moderation.Rule{Word: w.Word, Level: level, Category: w.Category})
	}
	rules = append(rules, moderation.BuiltinRules()...)

	f = moderation.NewFilter(rules)
	s.filterMu.Lock()
	s.filter, s.filterVersion = f, version
	s.filterMu.Unlock()
	return f
}

// ScanWords masks banned words and returns the matches. When nothing matches the
// input is returned unchanged (no allocation beyond the scan itself).
func (s *Service) ScanWords(ctx context.Context, text string) (string, []moderation.Hit) {
	if text == "" {
		return text, nil
	}
	return s.wordFilter(ctx).Scan(text)
}

// MaskText is the convenience wrapper used by profile fields, comments and chat
// where the decision itself is handled elsewhere.
func (s *Service) MaskText(ctx context.Context, text string) string {
	masked, _ := s.ScanWords(ctx, text)
	return masked
}

// dictionaryDecision turns the scan hits into a moderation verdict. The AI step
// still runs afterwards and can only raise the severity.
func dictionaryDecision(hits []moderation.Hit) ModerationDecision {
	d := ModerationDecision{Action: ActionAllow, Source: "dictionary"}
	if len(hits) == 0 {
		return d
	}
	for _, h := range hits {
		if h.Category != "" {
			d.Labels = append(d.Labels, h.Category)
		}
	}
	switch moderation.Severity(hits) {
	case moderation.LevelBlock:
		d.Action = ActionBlock
		d.Reason = "contains blocked term: " + maskWord(hits[0].Word)
	case moderation.LevelReview:
		d.Action = ActionReview
		d.Reason = "contains term requiring review: " + maskWord(hits[0].Word)
	default:
		// Replace-level hits are masked in the stored text and do not hold the
		// post: a mild curse word should not need a moderator.
		d.Action = ActionAllow
		d.Reason = "masked term: " + maskWord(hits[0].Word)
	}
	return d
}

// bumpFilterVersion invalidates the compiled matcher.
func (s *Service) bumpFilterVersion(ctx context.Context) {
	_ = s.Cache.Set(ctx, "mod:wordver", strconv.FormatInt(time.Now().UnixNano(), 36), 24*time.Hour)
}

// ModerationStats reports the dictionary size for the admin panel.
func (s *Service) ModerationStats(ctx context.Context) map[string]interface{} {
	f := s.wordFilter(ctx)
	var stored int64
	s.DB.WithContext(ctx).Model(&model.SensitiveWord{}).Where("active = ?", true).Count(&stored)
	return map[string]interface{}{
		"rules": f.RuleCount(), "custom_rules": stored,
		"builtin_rules": f.RuleCount() - int(stored),
		"engine":        "aho-corasick",
		"languages":     []string{"zh", "en"},
		"mask_char":     "*",
	}
}

// MaskAll rewrites every string in a map of updates. Used by profile edits.
func (s *Service) MaskAll(ctx context.Context, updates map[string]interface{}, keys ...string) {
	for _, k := range keys {
		if v, ok := updates[k].(string); ok && strings.TrimSpace(v) != "" {
			updates[k] = s.MaskText(ctx, v)
		}
	}
}
