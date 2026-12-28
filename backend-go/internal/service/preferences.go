package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/watermark"
)

// ShortUserCode turns the opaque public id into a short, human-readable code
// that authors can use as a watermark instead of their nickname. It is stable
// for the lifetime of the account: renaming never invalidates an image.
func ShortUserCode(publicID string) string {
	clean := strings.ToUpper(strings.ReplaceAll(publicID, "-", ""))
	if len(clean) > 8 {
		clean = clean[:8]
	}
	if clean == "" {
		return "OF-UNKNOWN"
	}
	return "OF-" + clean
}

// UserPreferences is the payload of /me/preferences.
type UserPreferences struct {
	// Locale is the account-level interface language: zh or en. Empty means the
	// person never chose one, so the browser decides.
	Locale        string   `json:"locale"`
	WatermarkMode string   `json:"watermark_mode"`
	WatermarkName string   `json:"watermark_name"`
	WatermarkID   string   `json:"watermark_id"`
	Choices       []string `json:"choices"`
	// Supported reports whether the server can actually bake marks right now
	// (a font must be present). The UI greys the option out otherwise.
	Supported bool `json:"supported"`
}

// GetUserPreferences assembles the preferences view for the settings page.
func (s *Service) GetUserPreferences(ctx context.Context, userID uint64) (*UserPreferences, error) {
	var u model.User
	if err := s.DB.WithContext(ctx).Take(&u, userID).Error; err != nil {
		return nil, ErrNotFound
	}
	var setting model.UserSetting
	_ = s.DB.WithContext(ctx).Where("user_id = ?", userID).Take(&setting).Error
	mode := setting.WatermarkMode
	if !watermark.ValidMode(mode) {
		mode = watermark.ModeName
	}
	var prof model.UserProfile
	_ = s.DB.WithContext(ctx).Where("user_id = ?", userID).Take(&prof).Error
	name := strings.TrimSpace(prof.Nickname)
	if name == "" {
		name = u.Username
	}
	return &UserPreferences{
		Locale:        normalizeLocale(setting.Locale),
		WatermarkMode: mode,
		WatermarkName: "© " + name,
		WatermarkID:   ShortUserCode(u.PublicID),
		Choices:       []string{watermark.ModeOff, watermark.ModeName, watermark.ModeID},
		Supported:     watermark.FontAvailable(),
	}, nil
}

// SetWatermarkMode stores the author's default choice.
func (s *Service) SetWatermarkMode(ctx context.Context, userID uint64, mode string) error {
	mode = strings.TrimSpace(strings.ToLower(mode))
	if !watermark.ValidMode(mode) {
		return Invalid("watermark mode must be one of off, name, id")
	}
	updates := map[string]interface{}{"watermark_mode": mode}
	res := s.DB.WithContext(ctx).Model(&model.UserSetting{}).Where("user_id = ?", userID).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return s.DB.WithContext(ctx).Create(&model.UserSetting{UserID: userID, WatermarkMode: mode}).Error
	}
	return nil
}

// watermarkModeFor resolves the mode for one upload: the per-upload override
// wins, otherwise the author's saved preference applies.
func (s *Service) watermarkModeFor(ctx context.Context, userID uint64, override string) string {
	override = strings.TrimSpace(strings.ToLower(override))
	if watermark.ValidMode(override) {
		return override
	}
	var setting model.UserSetting
	if err := s.DB.WithContext(ctx).Where("user_id = ?", userID).Take(&setting).Error; err == nil {
		if watermark.ValidMode(setting.WatermarkMode) {
			return setting.WatermarkMode
		}
	}
	return watermark.ModeName
}

// watermarkText builds the actual string drawn on the image.
func (s *Service) watermarkText(ctx context.Context, userID uint64, mode string) string {
	if mode == watermark.ModeOff {
		return ""
	}
	var u model.User
	if err := s.DB.WithContext(ctx).Take(&u, userID).Error; err != nil {
		return ""
	}
	if mode == watermark.ModeID {
		return ShortUserCode(u.PublicID)
	}
	var prof model.UserProfile
	_ = s.DB.WithContext(ctx).Where("user_id = ?", userID).Take(&prof).Error
	name := strings.TrimSpace(prof.Nickname)
	if name == "" {
		name = u.Username
	}
	// Keep the plate short: 24 runes is already wide on a phone screenshot.
	if r := []rune(name); len(r) > 24 {
		name = string(r[:24]) + "…"
	}
	// A Latin-only font would draw tofu boxes for a Chinese nickname; the site
	// code is always printable, so prefer it over an unreadable mark.
	if !watermark.Renderable("© " + name) {
		return ShortUserCode(u.PublicID)
	}
	return "© " + name
}

// describeWatermark is used in audit/response payloads only.
func describeWatermark(mode, text string) string {
	if mode == watermark.ModeOff || text == "" {
		return ""
	}
	return fmt.Sprintf("%s:%s", mode, text)
}

// normalizeLocale maps stored variants (zh-CN, en-US) onto the two dictionaries
// we actually ship. Unknown values fall back to Chinese, the source language.
func normalizeLocale(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	switch {
	case strings.HasPrefix(v, "en"):
		return "en"
	case strings.HasPrefix(v, "zh"):
		return "zh"
	}
	return "zh"
}

// SetLocale stores the interface language on the account so it follows the
// person across devices; the local override still wins on a shared machine.
func (s *Service) SetLocale(ctx context.Context, userID uint64, locale string) error {
	locale = strings.ToLower(strings.TrimSpace(locale))
	if locale != "zh" && locale != "en" {
		return Invalid("locale must be zh or en")
	}
	var setting model.UserSetting
	err := s.DB.WithContext(ctx).Where("user_id = ?", userID).Take(&setting).Error
	if err != nil {
		setting = model.UserSetting{UserID: userID, Locale: locale, Timezone: "UTC",
			DMPrivacy: "everyone", ShowOnline: true, WatermarkMode: watermark.ModeName}
		if err := s.DB.WithContext(ctx).Create(&setting).Error; err != nil {
			return err
		}
		return nil
	}
	return s.DB.WithContext(ctx).Model(&setting).Update("locale", locale).Error
}
