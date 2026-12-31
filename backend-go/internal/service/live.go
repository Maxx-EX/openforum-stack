package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// LiveInput is the editable surface of a session. The video pipeline stays
// outside the platform: the host points us at a player (OBS to a CDN, a
// platform room, anything embeddable) and the community does the rest.
type LiveInput struct {
	Title       string     `json:"title"`
	Summary     string     `json:"summary"`
	CoverURL    string     `json:"cover_url"`
	Provider    string     `json:"provider"`
	EmbedURL    string     `json:"embed_url"`
	ChatEnabled *bool      `json:"chat_enabled"`
	StartsAt    *time.Time `json:"starts_at"`
	PostID      uint64     `json:"post_id"`
}

// LiveView is a session plus everything the UI needs to render it.
type LiveView struct {
	model.LiveSession
	HostName     string `json:"host_name"`
	HostUsername string `json:"host_username"`
	HostAvatar   string `json:"host_avatar"`
	IsHost       bool   `json:"is_host"`
	Reminded     bool   `json:"reminded"`
	CanManage    bool   `json:"can_manage"`
	Embeddable   bool   `json:"embeddable"`
}

// LiveMessageView carries the author so the chat can render without N+1 calls.
type LiveMessageView struct {
	model.LiveMessage
	Username string `json:"username"`
	Avatar   string `json:"avatar_url"`
}

var liveProviders = map[string]bool{
	"custom": true, "bilibili": true, "youtube": true, "twitch": true,
	"douyin": true, "kuaishou": true, "obs": true,
}

func (s *Service) liveViews(ctx context.Context, sessions []model.LiveSession, viewerID uint64) ([]LiveView, error) {
	out := make([]LiveView, 0, len(sessions))
	if len(sessions) == 0 {
		return out, nil
	}
	hostIDs := make([]uint64, 0, len(sessions))
	liveIDs := make([]uint64, 0, len(sessions))
	seen := map[uint64]bool{}
	for _, v := range sessions {
		if !seen[v.HostID] {
			seen[v.HostID] = true
			hostIDs = append(hostIDs, v.HostID)
		}
		liveIDs = append(liveIDs, v.ID)
	}
	var users []model.User
	_ = s.DB.WithContext(ctx).Where("id IN ?", hostIDs).Find(&users).Error
	var profiles []model.UserProfile
	_ = s.DB.WithContext(ctx).Where("user_id IN ?", hostIDs).Find(&profiles).Error
	uName, uAvatar, uHandle := map[uint64]string{}, map[uint64]string{}, map[uint64]string{}
	for _, u := range users {
		uName[u.ID] = displayNameOf(&u)
		uHandle[u.ID] = u.Username
	}
	for _, p := range profiles {
		uAvatar[p.UserID] = p.AvatarURL
	}
	reminded := map[uint64]bool{}
	var uname map[uint64]*model.User // viewer role for CanManage
	if viewerID != 0 {
		var rs []model.LiveReminder
		_ = s.DB.WithContext(ctx).Where("user_id = ? AND live_id IN ?", viewerID, liveIDs).Find(&rs).Error
		for _, r := range rs {
			reminded[r.LiveID] = true
		}
		var u model.User
		if err := s.DB.WithContext(ctx).Select("id", "role").First(&u, viewerID).Error; err == nil {
			uname = map[uint64]*model.User{viewerID: &u}
		}
	}
	staff := false
	if uname != nil {
		staff = roleRank(uname[viewerID].Role) >= roleRank(model.RoleModerator)
	}
	for _, v := range sessions {
		view := LiveView{
			LiveSession: v, HostName: uName[v.HostID], HostUsername: uHandle[v.HostID],
			HostAvatar: uAvatar[v.HostID], IsHost: viewerID == v.HostID,
			Reminded: reminded[v.ID], CanManage: viewerID == v.HostID || staff,
			Embeddable: safeEmbed(v.EmbedURL),
		}
		out = append(out, view)
	}
	return out, nil
}

// displayNameOf falls back to the handle so cards never render an empty name.
func displayNameOf(u *model.User) string {
	if u == nil {
		return ""
	}
	if strings.TrimSpace(u.Username) != "" {
		return u.Username
	}
	return "member"
}

// roleRank mirrors middleware.RoleRank without importing it (middleware already
// imports service, so the dependency would cycle).
func roleRank(role string) int {
	if r, ok := model.RoleRank[role]; ok {
		return r
	}
	return 0
}

// safeEmbed only accepts absolute http(s) URLs; javascript: and data: payloads
// would turn an iframe into an XSS gadget.
func safeEmbed(raw string) bool {
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

func normalizeLive(in *LiveInput) error {
	in.Title = strings.TrimSpace(in.Title)
	in.Summary = strings.TrimSpace(in.Summary)
	in.EmbedURL = strings.TrimSpace(in.EmbedURL)
	if in.Provider == "" {
		in.Provider = "custom"
	}
	in.Provider = strings.ToLower(in.Provider)
	if !liveProviders[in.Provider] {
		return Invalid("unsupported live provider")
	}
	if utf8.RuneCountInString(in.Title) < 2 || utf8.RuneCountInString(in.Title) > 120 {
		return Invalid("title must be 2-120 characters")
	}
	if utf8.RuneCountInString(in.Summary) > 500 {
		return Invalid("summary too long")
	}
	if in.EmbedURL != "" && !safeEmbed(in.EmbedURL) {
		return Invalid("embed url must be an absolute http(s) address")
	}
	return nil
}

// ListLive returns live rooms first, then upcoming, then recently ended.
func (s *Service) ListLive(ctx context.Context, viewerID uint64, status string, page, size int) ([]LiveView, map[string]interface{}, error) {
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 50 {
		size = 20
	}
	q := s.DB.WithContext(ctx).Model(&model.LiveSession{}).
		Where("visibility = ?", model.VisPublic)
	switch status {
	case model.LiveOnAir, model.LiveScheduled, model.LiveEnded:
		q = q.Where("status = ?", status)
	default:
		q = q.Where("status IN ?", []string{model.LiveOnAir, model.LiveScheduled, model.LiveEnded})
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, map[string]interface{}{}, err
	}
	var rows []model.LiveSession
	if err := q.Order("updated_at DESC").Limit(200).Find(&rows).Error; err != nil {
		return nil, map[string]interface{}{}, err
	}
	rank := map[string]int{model.LiveOnAir: 0, model.LiveScheduled: 1, model.LiveEnded: 2}
	sort.SliceStable(rows, func(i, j int) bool {
		ri, rj := rank[rows[i].Status], rank[rows[j].Status]
		if ri != rj {
			return ri < rj
		}
		if rows[i].Status == model.LiveScheduled && rows[i].StartsAt != nil && rows[j].StartsAt != nil {
			return rows[i].StartsAt.Before(*rows[j].StartsAt)
		}
		return rows[i].UpdatedAt.After(rows[j].UpdatedAt)
	})
	start := (page - 1) * size
	if start > len(rows) {
		start = len(rows)
	}
	end := start + size
	if end > len(rows) {
		end = len(rows)
	}
	views, err := s.liveViews(ctx, rows[start:end], viewerID)
	if err != nil {
		return nil, map[string]interface{}{}, err
	}
	meta := map[string]interface{}{"page": page, "page_size": size, "total": total, "has_more": int64(end) < total}
	return views, meta, nil
}

func (s *Service) getLive(ctx context.Context, id uint64) (*model.LiveSession, error) {
	var l model.LiveSession
	if err := s.DB.WithContext(ctx).First(&l, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &l, nil
}

// LiveDetail returns one room and bumps the viewer counter once per session.
func (s *Service) LiveDetail(ctx context.Context, viewerID, id uint64) (*LiveView, error) {
	l, err := s.getLive(ctx, id)
	if err != nil {
		return nil, err
	}
	if l.Visibility == model.VisPrivate && viewerID != l.HostID {
		if viewerID == 0 {
			return nil, ErrForbidden
		}
		var u model.User
		if err := s.DB.WithContext(ctx).Select("role").First(&u, viewerID).Error; err != nil || roleRank(u.Role) < roleRank(model.RoleModerator) {
			return nil, ErrForbidden
		}
	}
	views, err := s.liveViews(ctx, []model.LiveSession{*l}, viewerID)
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// CreateLive opens a new room. One host runs one room at a time; upcoming rooms
// are unlimited so a creator can plan a whole week.
func (s *Service) CreateLive(ctx context.Context, hostID uint64, in LiveInput) (*LiveView, error) {
	if err := normalizeLive(&in); err != nil {
		return nil, err
	}
	var onAir int64
	if err := s.DB.WithContext(ctx).Model(&model.LiveSession{}).
		Where("host_id = ? AND status = ?", hostID, model.LiveOnAir).Count(&onAir).Error; err != nil {
		return nil, err
	}
	if onAir > 0 {
		return nil, fmt.Errorf("%w: you already have a room on air", ErrConflict)
	}
	chat := true
	if in.ChatEnabled != nil {
		chat = *in.ChatEnabled
	}
	l := model.LiveSession{
		HostID: hostID, Title: in.Title, Summary: s.MaskText(ctx, in.Summary),
		CoverURL: in.CoverURL, Provider: in.Provider, EmbedURL: in.EmbedURL,
		Status: model.LiveScheduled, Visibility: model.VisPublic, ChatEnabled: chat,
		StartsAt: in.StartsAt, PostID: in.PostID,
	}
	if err := s.DB.WithContext(ctx).Create(&l).Error; err != nil {
		return nil, err
	}
	views, err := s.liveViews(ctx, []model.LiveSession{l}, hostID)
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// UpdateLive lets the host (or staff) edit the room while it is not ended.
func (s *Service) UpdateLive(ctx context.Context, actorID uint64, actorRole string, id uint64, in LiveInput) (*LiveView, error) {
	l, err := s.getLive(ctx, id)
	if err != nil {
		return nil, err
	}
	if l.HostID != actorID && roleRank(actorRole) < roleRank(model.RoleModerator) {
		return nil, ErrForbidden
	}
	if l.Status == model.LiveEnded {
		return nil, fmt.Errorf("%w: an ended room is read-only", ErrConflict)
	}
	if err := normalizeLive(&in); err != nil {
		return nil, err
	}
	l.Title, l.Summary = in.Title, s.MaskText(ctx, in.Summary)
	l.CoverURL, l.Provider, l.EmbedURL = in.CoverURL, in.Provider, in.EmbedURL
	if in.ChatEnabled != nil {
		l.ChatEnabled = *in.ChatEnabled
	}
	l.StartsAt = in.StartsAt
	if in.PostID != 0 {
		l.PostID = in.PostID
	}
	if err := s.DB.WithContext(ctx).Save(l).Error; err != nil {
		return nil, err
	}
	views, err := s.liveViews(ctx, []model.LiveSession{*l}, actorID)
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// StartLive flips a room on air and fans a notification out to everyone who
// asked to be reminded — the whole point of a scheduled room.
func (s *Service) StartLive(ctx context.Context, actorID uint64, actorRole string, id uint64) (*LiveView, error) {
	l, err := s.getLive(ctx, id)
	if err != nil {
		return nil, err
	}
	if l.HostID != actorID && roleRank(actorRole) < roleRank(model.RoleModerator) {
		return nil, ErrForbidden
	}
	if l.Status == model.LiveOnAir {
		views, _ := s.liveViews(ctx, []model.LiveSession{*l}, actorID)
		return &views[0], nil
	}
	if l.Status == model.LiveEnded || l.Status == model.LiveCancelled {
		return nil, fmt.Errorf("%w: this room already finished", ErrConflict)
	}
	now := time.Now()
	l.Status, l.StartedAt = model.LiveOnAir, &now
	if err := s.DB.WithContext(ctx).Save(l).Error; err != nil {
		return nil, err
	}
	var pending []model.LiveReminder
	_ = s.DB.WithContext(ctx).Where("live_id = ? AND notified = ?", l.ID, false).Limit(2000).Find(&pending).Error
	if len(pending) > 0 {
		ids := make([]uint64, 0, len(pending))
		for _, r := range pending {
			ids = append(ids, r.ID)
			s.Notify(ctx, NotifyInput{
				UserID: r.UserID, Type: "live", ActorID: l.HostID,
				TargetType: "live", TargetID: l.ID,
				Title: "直播开始了", Body: l.Title, URL: fmt.Sprintf("/live/%d", l.ID),
			})
		}
		_ = s.DB.WithContext(ctx).Model(&model.LiveReminder{}).Where("id IN ?", ids).Update("notified", true).Error
	}
	s.publishEvent(ctx, "live.started", map[string]interface{}{
		"live_id": l.ID, "host_id": l.HostID, "title": l.Title,
		"url": fmt.Sprintf("/live/%d", l.ID),
	})
	views, err := s.liveViews(ctx, []model.LiveSession{*l}, actorID)
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// EndLive closes a room and records the finish time.
func (s *Service) EndLive(ctx context.Context, actorID uint64, actorRole string, id uint64) (*LiveView, error) {
	l, err := s.getLive(ctx, id)
	if err != nil {
		return nil, err
	}
	if l.HostID != actorID && roleRank(actorRole) < roleRank(model.RoleModerator) {
		return nil, ErrForbidden
	}
	now := time.Now()
	l.Status, l.EndedAt = model.LiveEnded, &now
	if err := s.DB.WithContext(ctx).Save(l).Error; err != nil {
		return nil, err
	}
	s.publishEvent(ctx, "live.ended", map[string]interface{}{
		"live_id": l.ID, "host_id": l.HostID, "title": l.Title,
	})
	views, err := s.liveViews(ctx, []model.LiveSession{*l}, actorID)
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// ToggleLiveReminder subscribes or unsubscribes the viewer. The host is never
// reminded of their own room.
func (s *Service) ToggleLiveReminder(ctx context.Context, userID, id uint64, on bool) (int64, error) {
	l, err := s.getLive(ctx, id)
	if err != nil {
		return 0, err
	}
	if l.HostID == userID {
		return l.ReminderCount, Invalid("you are the host")
	}
	if l.Status == model.LiveEnded || l.Status == model.LiveCancelled {
		return l.ReminderCount, fmt.Errorf("%w: this room already finished", ErrConflict)
	}
	if on {
		row := model.LiveReminder{LiveID: id, UserID: userID}
		if err := s.DB.WithContext(ctx).Where("live_id = ? AND user_id = ?", id, userID).
			FirstOrCreate(&row).Error; err != nil {
			return 0, err
		}
	} else {
		if err := s.DB.WithContext(ctx).
			Where("live_id = ? AND user_id = ?", id, userID).Delete(&model.LiveReminder{}).Error; err != nil {
			return 0, err
		}
	}
	var count int64
	_ = s.DB.WithContext(ctx).Model(&model.LiveReminder{}).Where("live_id = ?", id).Count(&count).Error
	_ = s.DB.WithContext(ctx).Model(&model.LiveSession{}).Where("id = ?", id).Update("reminder_count", count).Error
	return count, nil
}

// JoinLive counts a viewer at most once per five minutes per account.
func (s *Service) JoinLive(ctx context.Context, userID, id uint64) (int64, error) {
	l, err := s.getLive(ctx, id)
	if err != nil {
		return 0, err
	}
	if userID != 0 {
		key := fmt.Sprintf("live:view:%d:%d", id, userID)
		if _, ok := s.Cache.Get(ctx, key); ok {
			return l.ViewerCount, nil
		}
		_ = s.Cache.Set(ctx, key, "1", 5*time.Minute)
	}
	if err := s.DB.WithContext(ctx).Model(&model.LiveSession{}).Where("id = ?", id).
		UpdateColumn("viewer_count", gorm.Expr("viewer_count + 1")).Error; err != nil {
		return 0, err
	}
	return l.ViewerCount + 1, nil
}

// LiveMessages returns the most recent lines, oldest-first for rendering.
func (s *Service) LiveMessages(ctx context.Context, liveID uint64, limit int) ([]LiveMessageView, error) {
	if _, err := s.getLive(ctx, liveID); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 200 {
		limit = 80
	}
	var msgs []model.LiveMessage
	if err := s.DB.WithContext(ctx).Where("live_id = ? AND status = ?", liveID, "visible").
		Order("id DESC").Limit(limit).Find(&msgs).Error; err != nil {
		return nil, err
	}
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	out := make([]LiveMessageView, 0, len(msgs))
	if len(msgs) == 0 {
		return out, nil
	}
	ids := make([]uint64, 0, len(msgs))
	for _, m := range msgs {
		ids = append(ids, m.UserID)
	}
	var users []model.User
	_ = s.DB.WithContext(ctx).Where("id IN ?", ids).Find(&users).Error
	var profiles []model.UserProfile
	_ = s.DB.WithContext(ctx).Where("user_id IN ?", ids).Find(&profiles).Error
	name, avatar := map[uint64]string{}, map[uint64]string{}
	for _, u := range users {
		name[u.ID] = u.Username
	}
	for _, p := range profiles {
		avatar[p.UserID] = p.AvatarURL
	}
	for _, m := range msgs {
		out = append(out, LiveMessageView{LiveMessage: m, Username: name[m.UserID], Avatar: avatar[m.UserID]})
	}
	return out, nil
}

// PostLiveMessage stores one chat line. Chat is only open while on air, and the
// dictionary filter masks banned words before persisting.
func (s *Service) PostLiveMessage(ctx context.Context, userID, liveID uint64, text string) (*LiveMessageView, error) {
	l, err := s.getLive(ctx, liveID)
	if err != nil {
		return nil, err
	}
	if !l.ChatEnabled {
		return nil, fmt.Errorf("%w: chat is disabled in this room", ErrConflict)
	}
	if l.Status != model.LiveOnAir {
		return nil, fmt.Errorf("%w: chat opens when the stream starts", ErrConflict)
	}
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) < 1 || utf8.RuneCountInString(text) > 300 {
		return nil, Invalid("message must be 1-300 characters")
	}
	key := fmt.Sprintf("live:chat:%d:%d", liveID, userID)
	if _, ok := s.Cache.Get(ctx, key); ok {
		return nil, ErrRateLimited
	}
	_ = s.Cache.Set(ctx, key, "1", 2*time.Second)
	msg := model.LiveMessage{LiveID: liveID, UserID: userID, Content: s.MaskText(ctx, text), Status: "visible"}
	if err := s.DB.WithContext(ctx).Create(&msg).Error; err != nil {
		return nil, err
	}
	var u model.User
	var p model.UserProfile
	_ = s.DB.WithContext(ctx).Select("username").First(&u, userID).Error
	_ = s.DB.WithContext(ctx).Where("user_id = ?", userID).First(&p).Error
	return &LiveMessageView{LiveMessage: msg, Username: u.Username, Avatar: p.AvatarURL}, nil
}
