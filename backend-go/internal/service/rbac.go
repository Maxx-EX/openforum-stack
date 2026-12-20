package service

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// rolePermissions is the built-in capability matrix. Custom roles can be granted
// extra permissions in the database; the union is used for every check.
var rolePermissions = map[string][]string{
	model.RoleGuest: {"post.read", "comment.read", "profile.read"},
	model.RoleUser: {
		"post.read", "post.create", "post.update:own", "post.delete:own",
		"comment.read", "comment.create", "comment.delete:own",
		"like.create", "favorite.create", "follow.create",
		"message.send", "report.create", "profile.update:own",
		"points.claim", "video.read",
	},
	model.RoleCreator: {
		"video.upload", "video.update:own", "video.delete:own",
		"channel.manage", "creator.stats", "certification.apply",
	},
	model.RoleModerator: {
		"post.delete:any", "post.pin", "post.feature", "comment.delete:any",
		"report.handle", "user.mute", "user.warn", "moderation.read",
		"video.moderate", "sensitive.manage",
	},
	model.RoleVerifier: {"certification.review", "certification.read"},
	model.RoleSupport:  {"user.read:any", "order.read", "ticket.handle"},
	model.RoleAdmin:    {"*"},
}

// PermissionGroups lists every permission for the admin UI.
type PermissionInfo struct {
	Name  string `json:"name"`
	Group string `json:"group"`
}

// AllPermissions returns the canonical permission catalogue.
func AllPermissions() []PermissionInfo {
	set := map[string]bool{}
	for role, perms := range rolePermissions {
		if role == model.RoleAdmin {
			continue
		}
		for _, p := range perms {
			set[p] = true
		}
	}
	out := make([]PermissionInfo, 0, len(set))
	for p := range set {
		group := p
		for i, r := range p {
			if r == '.' {
				group = p[:i]
				break
			}
		}
		out = append(out, PermissionInfo{Name: p, Group: group})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// HasPermission implements middleware.RequirePermissionAuthorizer.
func (s *Service) HasPermission(userID uint64, role, permission string) bool {
	if role == model.RoleAdmin {
		return true
	}
	for _, p := range rolePermissions[role] {
		if p == "*" || p == permission {
			return true
		}
	}
	// Ownership suffixes ("post.update:own") also grant the bare capability
	// check when the handler has already verified ownership.
	if i := indexByte(permission, ':'); i > 0 {
		base := permission[:i]
		for _, p := range rolePermissions[role] {
			if p == base+":own" || p == base+":any" {
				return true
			}
		}
	}
	if userID == 0 {
		return false
	}
	// Custom role grants, cached for a minute.
	key := "perm:" + itoa(userID) + ":" + permission
	if v, ok := s.Cache.Get(context.Background(), key); ok {
		return v == "1"
	}
	var n int64
	s.DB.Model(&model.UserRole{}).
		Joins("JOIN role_permissions rp ON rp.role_id = user_roles.role_id").
		Joins("JOIN permissions p ON p.id = rp.permission_id").
		Where("user_roles.user_id = ? AND p.name = ?", userID, permission).
		Count(&n)
	allowed := n > 0
	val := "0"
	if allowed {
		val = "1"
	}
	_ = s.Cache.Set(context.Background(), key, val, time.Minute)
	return allowed
}

// PermissionsFor returns the effective permission set of a role (for /auth/me).
func (s *Service) PermissionsFor(role string) []string {
	out := append([]string{}, rolePermissions[role]...)
	return out
}

// SeedRBAC makes sure the built-in roles exist and are described.
func (s *Service) SeedRBAC(ctx context.Context) error {
	for role, perms := range rolePermissions {
		var existing model.Role
		err := s.DB.WithContext(ctx).Where("name = ?", role).Take(&existing).Error
		if err != nil {
			r := model.Role{Name: role, DisplayName: role, Rank: model.RoleRank[role], System: true,
				Description: itoa(uint64(len(perms))) + " permissions"}
			if err := s.DB.WithContext(ctx).Create(&r).Error; err != nil {
				return err
			}
		}
	}
	for _, p := range AllPermissions() {
		var existing model.Permission
		if err := s.DB.WithContext(ctx).Where("name = ?", p.Name).Take(&existing).Error; err != nil {
			perm := model.Permission{Name: p.Name, Group: p.Group}
			if err := s.DB.WithContext(ctx).Create(&perm).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// AssignRole persists a user's primary role and records the change.
func (s *Service) AssignRole(ctx context.Context, actorID, userID uint64, role string) error {
	if _, ok := model.RoleRank[role]; !ok {
		return Invalid("unknown role %q", role)
	}
	if err := s.DB.WithContext(ctx).Model(&model.User{}).Where("id = ?", userID).
		Update("role", role).Error; err != nil {
		return err
	}
	detail, _ := json.Marshal(map[string]interface{}{"role": role})
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "user.role.update", TargetType: "user",
		TargetID: userID, Detail: string(detail)})
	return nil
}

func indexByte(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}

func itoa(n uint64) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
