package service

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// PushPayload is the browser notification body. Keep it small: push services
// reject anything above ~4 KB and headless notifications render only a few lines.
type PushPayload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url,omitempty"`
	Tag   string `json:"tag,omitempty"`
	Icon  string `json:"icon,omitempty"`
}

// PushConfig resolves VAPID material from the system settings.
type PushConfig struct {
	PublicKey  string
	PrivateKey string
	Subject    string
	Enabled    bool
}

func (s *Service) pushConfig(ctx context.Context) PushConfig {
	cfg := PushConfig{
		PublicKey:  s.settingString(ctx, "push.vapid_public_key", ""),
		PrivateKey: s.settingString(ctx, "push.vapid_private_key", ""),
		Subject:    s.settingString(ctx, "push.subject", "mailto:admin@openforum.local"),
	}
	cfg.Enabled = s.settingBool(ctx, "push.enabled", cfg.PublicKey != "" && cfg.PrivateKey != "")
	cfg.Enabled = cfg.Enabled && cfg.PublicKey != "" && cfg.PrivateKey != ""
	return cfg
}

// PushPublicKey is exposed to the SPA so it can subscribe.
func (s *Service) PushPublicKey(ctx context.Context) map[string]interface{} {
	cfg := s.pushConfig(ctx)
	return map[string]interface{}{"enabled": cfg.Enabled, "public_key": cfg.PublicKey}
}

// EnsureVAPIDKeys generates a key pair once and stores it, so operators do not
// have to run an external tool. Rotating the pair invalidates subscriptions.
func (s *Service) EnsureVAPIDKeys(ctx context.Context) (string, error) {
	cfg := s.pushConfig(ctx)
	if cfg.PublicKey != "" && cfg.PrivateKey != "" {
		return cfg.PublicKey, nil
	}
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return "", err
	}
	if err := s.SetSetting(ctx, 0, "push.vapid_public_key", pub); err != nil {
		return "", err
	}
	if err := s.SetSetting(ctx, 0, "push.vapid_private_key", priv); err != nil {
		return "", err
	}
	return pub, nil
}

// SubscribePush stores (or refreshes) a browser subscription for a user.
func (s *Service) SubscribePush(ctx context.Context, userID uint64, endpoint, p256dh, auth, ua string) error {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" || p256dh == "" || auth == "" {
		return Invalid("endpoint, keys.p256dh and keys.auth are required")
	}
	if len(endpoint) > 500 {
		return Invalid("endpoint is too long")
	}
	now := Now()
	var row model.PushSubscription
	err := s.DB.WithContext(ctx).Where("endpoint = ?", endpoint).Take(&row).Error
	switch {
	case err == gorm.ErrRecordNotFound:
		row = model.PushSubscription{
			UserID: userID, Endpoint: endpoint, P256DH: p256dh, Auth: auth,
			UserAgent: truncate(ua, 250), LastSeen: &now,
		}
		return s.DB.WithContext(ctx).Create(&row).Error
	case err != nil:
		return err
	default:
		// The same browser may sign in as another account; the endpoint follows
		// the newest owner.
		return s.DB.WithContext(ctx).Model(&row).Updates(map[string]interface{}{
			"user_id": userID, "p256dh": p256dh, "auth": auth,
			"user_agent": truncate(ua, 250), "last_seen_at": now, "fail_count": 0, "last_error": "",
		}).Error
	}
}

// UnsubscribePush forgets an endpoint (called when the browser unsubscribes).
func (s *Service) UnsubscribePush(ctx context.Context, userID uint64, endpoint string) error {
	q := s.DB.WithContext(ctx).Where("endpoint = ?", endpoint)
	if userID != 0 {
		q = q.Where("user_id = ?", userID)
	}
	return q.Delete(&model.PushSubscription{}).Error
}

// PushToUser delivers a notification to every subscribed browser of a user.
// Delivery errors never bubble up: push is best-effort by design.
func (s *Service) PushToUser(ctx context.Context, userID uint64, payload PushPayload) {
	cfg := s.pushConfig(ctx)
	if !cfg.Enabled || userID == 0 {
		return
	}
	var subs []model.PushSubscription
	if err := s.DB.WithContext(ctx).Where("user_id = ?", userID).Limit(20).Find(&subs).Error; err != nil {
		return
	}
	if len(subs) == 0 {
		return
	}
	if payload.Icon == "" {
		payload.Icon = "/icons/icon-192.png"
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}

	// Bound the fan-out so a slow push service cannot stall a request.
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := range subs {
		sub := subs[i]
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.deliverPush(ctx, cfg, sub, body)
		}()
	}
	wg.Wait()
}

func (s *Service) deliverPush(ctx context.Context, cfg PushConfig, sub model.PushSubscription, body []byte) {
	resp, err := webpush.SendNotification(body, &webpush.Subscription{
		Endpoint: sub.Endpoint,
		Keys:     webpush.Keys{P256dh: sub.P256DH, Auth: sub.Auth},
	}, &webpush.Options{
		Subscriber:      cfg.Subject,
		VAPIDPublicKey:  cfg.PublicKey,
		VAPIDPrivateKey: cfg.PrivateKey,
		TTL:             12 * 60 * 60,
		Urgency:         webpush.UrgencyNormal,
	})

	updates := map[string]interface{}{"last_seen_at": Now()}
	switch {
	case err != nil:
		updates["last_error"] = truncate(err.Error(), 250)
		s.DB.WithContext(context.Background()).Model(&model.PushSubscription{}).
			Where("id = ?", sub.ID).Updates(map[string]interface{}{
			"fail_count": gorm.Expr("fail_count + 1"),
			"last_error": truncate(err.Error(), 250),
		})
		return
	case resp != nil:
		_ = resp.Body.Close()
		// 404/410 mean the browser dropped the subscription for good.
		if resp.StatusCode == 404 || resp.StatusCode == 410 {
			s.DB.WithContext(context.Background()).Delete(&model.PushSubscription{}, sub.ID)
			return
		}
		if resp.StatusCode >= 400 {
			updates["last_error"] = truncate("push service status "+resp.Status, 250)
		} else {
			updates["last_error"] = ""
			updates["fail_count"] = 0
		}
	}
	s.DB.WithContext(context.Background()).Model(&model.PushSubscription{}).
		Where("id = ?", sub.ID).Updates(updates)
}
