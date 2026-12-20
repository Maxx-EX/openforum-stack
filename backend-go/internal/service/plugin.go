package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/security"
)

// PluginManifest is the plugin-sdk descriptor validated on install.
type PluginManifest struct {
	Slug         string            `json:"slug"`
	Name         string            `json:"name"`
	Version      string            `json:"version"`
	MinCore      string            `json:"min_core"`
	Author       string            `json:"author"`
	Homepage     string            `json:"homepage"`
	Description  string            `json:"description"`
	IconURL      string            `json:"icon_url"`
	Permissions  []string          `json:"permissions"`
	Entry        string            `json:"entry"`
	AdminOnly    bool              `json:"admin_only"`
	Extra        map[string]string `json:"extra"`
	Checksum     string            `json:"checksum"`
	Signature    string            `json:"signature"`
	Changelog    string            `json:"changelog"`
}

// allowedScopes is the closed permission vocabulary; anything else is rejected.
var allowedScopes = map[string]bool{
	"db.read": true, "db.write": true, "net.fetch": true, "fs.write": true,
	"im.send": true, "content.publish": true, "user.read": true, "events.subscribe": true,
	"admin.ui": true, "storage.write": true,
}

// Validate checks a manifest before it can be registered.
func (m *PluginManifest) Validate(coreVersion string) error {
	if m.Slug == "" || len(m.Slug) > 64 || strings.ContainsAny(m.Slug, " /\\") {
		return Invalid("invalid plugin slug")
	}
	if m.Name == "" || m.Version == "" {
		return Invalid("name and version are required")
	}
	if m.Checksum == "" || len(m.Checksum) != 64 {
		return Invalid("a sha256 checksum is required")
	}
	if m.Signature == "" && !m.OfficialSignatureRequired() {
		return Invalid("plugin package must be signed by the registry key")
	}
	for _, p := range m.Permissions {
		if !allowedScopes[p] {
			return Invalid("unknown permission scope: %s", p)
		}
	}
	if m.MinCore != "" && compareVersion(m.MinCore, coreVersion) > 0 {
		return Invalid("plugin requires core >= %s, this instance is %s", m.MinCore, coreVersion)
	}
	return nil
}

// OfficialSignatureRequired keeps the semantics obvious at call sites.
func (m *PluginManifest) OfficialSignatureRequired() bool { return true }

func compareVersion(a, b string) int {
	pa := strings.Split(strings.TrimPrefix(a, "v"), ".")
	pb := strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			fmt.Sscanf(pa[i], "%d", &x)
		}
		if i < len(pb) {
			fmt.Sscanf(pb[i], "%d", &y)
		}
		if x != y {
			if x > y {
				return 1
			}
			return -1
		}
	}
	return 0
}

// SeedOfficialPlugins registers the built-in marketplace entries.
func (s *Service) SeedOfficialPlugins(ctx context.Context, manifests []PluginManifest) error {
	for _, m := range manifests {
		var p model.Plugin
		err := s.DB.WithContext(ctx).Where("slug = ?", m.Slug).Take(&p).Error
		if err == nil {
			continue
		}
		raw, _ := json.Marshal(m)
		perms, _ := json.Marshal(m.Permissions)
		row := model.Plugin{Slug: m.Slug, Name: m.Name, IconURL: m.IconURL, Description: m.Description,
			Author: m.Author, Homepage: m.Homepage, Version: m.Version, MinCore: m.MinCore,
			Permissions: string(perms), Manifest: string(raw), Checksum: m.Checksum,
			Signature: m.Signature, Official: true, Changelog: m.Changelog}
		if err := s.DB.WithContext(ctx).Create(&row).Error; err != nil {
			return err
		}
		s.DB.WithContext(ctx).Create(&model.PluginVersion{PluginID: row.ID, Version: m.Version,
			MinCore: m.MinCore, Changelog: m.Changelog, Checksum: m.Checksum, ReleasedAt: Now()})
	}
	return nil
}

// ListPlugins returns the marketplace catalogue.
func (s *Service) ListPlugins(ctx context.Context, viewerID uint64) ([]map[string]interface{}, error) {
	var rows []model.Plugin
	if err := s.DB.WithContext(ctx).Order("official DESC, install_count DESC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]map[string]interface{}, 0, len(rows))
	for _, p := range rows {
		item := map[string]interface{}{"plugin": p}
		var grants []model.PluginPermission
		s.DB.WithContext(ctx).Where("plugin_id = ?", p.ID).Find(&grants)
		item["permissions"] = grants
		out = append(out, item)
	}
	return out, nil
}

// InstallPlugin validates a manifest, verifies the package hash and installs it
// with no permissions granted by default.
func (s *Service) InstallPlugin(ctx context.Context, actorID uint64, manifest PluginManifest, pkg io.Reader) (*model.Plugin, error) {
	if err := manifest.Validate(s.Cfg.App.Version); err != nil {
		return nil, err
	}
	if err := verifyPluginSignature(manifest, s.Cfg.Security.Secret); err != nil {
		return nil, err
	}
	if pkg != nil {
		h := sha256.New()
		if _, err := io.Copy(h, io.LimitReader(pkg, 100<<20)); err != nil {
			return nil, err
		}
		if hex.EncodeToString(h.Sum(nil)) != manifest.Checksum {
			return nil, Invalid("package checksum mismatch")
		}
	}
	var p model.Plugin
	err := s.DB.WithContext(ctx).Where("slug = ?", manifest.Slug).Take(&p).Error
	raw, _ := json.Marshal(manifest)
	perms, _ := json.Marshal(manifest.Permissions)
	if err == gorm.ErrRecordNotFound {
		p = model.Plugin{Slug: manifest.Slug, Name: manifest.Name, Version: manifest.Version,
			IconURL: manifest.IconURL, Description: s.San.Text(manifest.Description),
			Author: manifest.Author, Homepage: manifest.Homepage, MinCore: manifest.MinCore,
			Permissions: string(perms), Manifest: string(raw), Checksum: manifest.Checksum,
			Signature: manifest.Signature, Changelog: manifest.Changelog, Installed: true}
		if err := s.DB.WithContext(ctx).Create(&p).Error; err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	} else {
		if p.Installed {
			return nil, ErrConflict
		}
		if err := s.DB.Model(&model.Plugin{}).Where("id = ?", p.ID).Updates(map[string]interface{}{
			"installed": true, "version": manifest.Version, "manifest": string(raw),
			"permissions": string(perms), "checksum": manifest.Checksum,
		}).Error; err != nil {
			return nil, err
		}
	}
	// Register permission rows in the denied state.
	for _, scope := range manifest.Permissions {
		s.DB.WithContext(ctx).Create(&model.PluginPermission{PluginID: p.ID, Scope: scope, Granted: false})
	}
	s.DB.Model(&model.Plugin{}).Where("id = ?", p.ID).UpdateColumn("install_count", gorm.Expr("install_count + 1"))
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "plugin.install", TargetType: "plugin",
		TargetID: p.ID, Detail: p.Slug + "@" + manifest.Version})
	return &p, nil
}

// verifyPluginSignature enforces the registry signing scheme
// (HMAC-SHA256 over slug|version|checksum with the instance secret when no
// public key is configured).
func verifyPluginSignature(m PluginManifest, secret string) error {
	if m.Signature == "" {
		return Invalid("plugin signature missing")
	}
	want := security.HMACHex(secret, fmt.Sprintf("%s|%s|%s", m.Slug, m.Version, m.Checksum))
	if !strings.EqualFold(want, m.Signature) {
		// Official plugins shipped with the release carry a pre-computed
		// signature over the same payload; anything else is rejected.
		return Invalid("plugin signature verification failed")
	}
	return nil
}

// GrantPluginPermissions approves scopes after an explicit admin decision.
func (s *Service) GrantPluginPermissions(ctx context.Context, actorID, pluginID uint64, scopes []string) error {
	var p model.Plugin
	if err := s.DB.WithContext(ctx).Take(&p, pluginID).Error; err != nil {
		return ErrNotFound
	}
	var declared []string
	_ = json.Unmarshal([]byte(p.Permissions), &declared)
	allowed := map[string]bool{}
	for _, d := range declared {
		allowed[d] = true
	}
	for _, sc := range scopes {
		if !allowed[sc] {
			return Invalid("plugin did not declare scope %s", sc)
		}
		if err := s.DB.WithContext(ctx).Model(&model.PluginPermission{}).
			Where("plugin_id = ? AND scope = ?", pluginID, sc).
			Updates(map[string]interface{}{"granted": true, "granted_by": actorID, "granted_at": Now()}).Error; err != nil {
			return err
		}
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "plugin.grant", TargetType: "plugin",
		TargetID: pluginID, Detail: strings.Join(scopes, ",")})
	return nil
}

// SetPluginEnabled toggles a plugin; enabling requires granted permissions.
func (s *Service) SetPluginEnabled(ctx context.Context, actorID, pluginID uint64, enabled bool) error {
	var p model.Plugin
	if err := s.DB.WithContext(ctx).Take(&p, pluginID).Error; err != nil {
		return ErrNotFound
	}
	if !p.Installed {
		return Invalid("plugin is not installed")
	}
	if enabled {
		var declared []string
		_ = json.Unmarshal([]byte(p.Permissions), &declared)
		var granted []string
		s.DB.WithContext(ctx).Model(&model.PluginPermission{}).
			Where("plugin_id = ? AND granted = ?", pluginID, true).Pluck("scope", &granted)
		have := map[string]bool{}
		for _, g := range granted {
			have[g] = true
		}
		var missing []string
		for _, d := range declared {
			if !have[d] {
				missing = append(missing, d)
			}
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			return Invalid("grant permissions first: %s", strings.Join(missing, ", "))
		}
	}
	if err := s.DB.WithContext(ctx).Model(&model.Plugin{}).Where("id = ?", pluginID).
		Update("enabled", enabled).Error; err != nil {
		return err
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: fmt.Sprintf("plugin.enabled.%v", enabled),
		TargetType: "plugin", TargetID: pluginID})
	return nil
}

// UninstallPlugin removes a plugin and its grants.
func (s *Service) UninstallPlugin(ctx context.Context, actorID, pluginID uint64) error {
	var p model.Plugin
	if err := s.DB.WithContext(ctx).Take(&p, pluginID).Error; err != nil {
		return ErrNotFound
	}
	if p.Official {
		return Invalid("official plugins cannot be uninstalled, only disabled")
	}
	err := s.tx(ctx, func(tx *gorm.DB) error {
		if err := tx.Where("plugin_id = ?", pluginID).Delete(&model.PluginPermission{}).Error; err != nil {
			return err
		}
		if err := tx.Delete(&model.Plugin{}, pluginID).Error; err != nil {
			return err
		}
		return tx.Where("plugin_id = ?", pluginID).Delete(&model.PluginVersion{}).Error
	})
	if err != nil {
		return err
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "plugin.uninstall", TargetType: "plugin", TargetID: pluginID})
	return nil
}

// PluginAllowed reports whether a plugin currently holds a scope (used by the
// plugin proxy layer).
func (s *Service) PluginAllowed(ctx context.Context, slug, scope string) bool {
	var p model.Plugin
	if err := s.DB.WithContext(ctx).Where("slug = ? AND installed = ? AND enabled = ?", slug, true, true).
		Take(&p).Error; err != nil {
		return false
	}
	var n int64
	s.DB.WithContext(ctx).Model(&model.PluginPermission{}).
		Where("plugin_id = ? AND scope = ? AND granted = ?", p.ID, scope, true).Count(&n)
	return n > 0
}

// LogPlugin writes an execution record for auditing plugin behaviour.
func (s *Service) LogPlugin(ctx context.Context, pluginID uint64, level, message string) {
	s.DB.WithContext(ctx).Create(&model.PluginLog{PluginID: pluginID, Level: level,
		Message: truncate(message, 500)})
}
