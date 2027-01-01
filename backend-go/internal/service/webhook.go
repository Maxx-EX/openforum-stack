package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/security"
)

// WebhookEvents is the catalogue of subscribable events.
var WebhookEvents = []string{
	"user.registered", "user.followed", "post.published",
	"post.removed", "comment.created", "video.published", "live.started",
	"live.ended", "order.created", "order.paid", "certification.approved",
	"certification.rejected",
}

var webhookClient = &http.Client{Timeout: 10 * time.Second}

// WebhookEvents returns the subscribable event catalogue for the UI.
func (s *Service) WebhookEvents() []string { return WebhookEvents }

// publishEvent fans an event out to subscribed webhooks asynchronously.
// checkWebhookURL applies the SSRF guard, except in dev where local receivers
// are the normal way to test a subscription.
func (s *Service) checkWebhookURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return Invalid("webhook url must be an absolute http(s) address")
	}
	if s.Cfg != nil && s.Cfg.IsDev() {
		// Local receivers are how a dev instance tests a subscription; the
		// SSRF guard would reject them by definition.
		return nil
	}
	return security.ValidateOutboundURL(raw)
}

func (s *Service) publishEvent(ctx context.Context, event string, payload map[string]interface{}) {
	if len(payload) == 0 {
		payload = map[string]interface{}{}
	}
	payload["event"] = event
	payload["occurred_at"] = Now().Format(time.RFC3339)
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}

	var hooks []model.Webhook
	if err := s.DB.WithContext(ctx).Where("active = ?", true).Find(&hooks).Error; err != nil {
		return
	}
	for _, h := range hooks {
		if !eventMatches(h.Events, event) {
			continue
		}
		delivery := model.WebhookDelivery{
			WebhookID: h.ID, Event: event, Payload: string(body), Status: "pending",
			IdempotencyKey: uuid.NewString(),
		}
		if err := s.DB.WithContext(ctx).Create(&delivery).Error; err != nil {
			continue
		}
		go s.deliverWebhook(h, delivery, body)
	}
}

func eventMatches(subscription, event string) bool {
	for _, e := range strings.Split(subscription, ",") {
		e = strings.TrimSpace(e)
		if e == "*" || e == event || (strings.HasSuffix(e, ".*") && strings.HasPrefix(event, strings.TrimSuffix(e, "*"))) {
			return true
		}
	}
	return false
}

func (s *Service) deliverWebhook(h model.Webhook, d model.WebhookDelivery, body []byte) {
	if err := s.checkWebhookURL(h.URL); err != nil {
		s.finishDelivery(d.ID, "failed", 1, "blocked url: "+err.Error())
		return
	}
	mac := hmac.New(sha256.New, []byte(h.Secret))
	mac.Write(body)
	signature := hex.EncodeToString(mac.Sum(nil))

	var lastErr string
	for attempt := 1; attempt <= 3; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL, bytes.NewReader(body))
		if err != nil {
			cancel()
			s.finishDelivery(d.ID, "failed", attempt, err.Error())
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-OpenForum-Event", d.Event)
		req.Header.Set("X-OpenForum-Delivery", fmt.Sprint(d.ID))
		req.Header.Set("X-OpenForum-Signature", "sha256="+signature)
		resp, err := webhookClient.Do(req)
		if err == nil {
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			resp.Body.Close()
			cancel()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				s.finishDelivery(d.ID, "success", attempt, "")
				return
			}
			lastErr = fmt.Sprintf("status %d: %s", resp.StatusCode, truncate(string(raw), 200))
		} else {
			cancel()
			lastErr = err.Error()
		}
		time.Sleep(time.Duration(attempt*attempt) * time.Second)
	}
	s.finishDelivery(d.ID, "failed", 3, lastErr)
	fails := h.FailCount + 1
	s.DB.Model(&model.Webhook{}).Where("id = ?", h.ID).UpdateColumn("fail_count", fails)
	if fails == 5 || fails == 20 {
		// 5 is the point where an operator wants to know; 20 is where we stop
		// burning retries on a dead endpoint.
		if fails >= 20 {
			s.DB.Model(&model.Webhook{}).Where("id = ?", h.ID).UpdateColumn("active", false)
		}
		s.Notify(context.Background(), NotifyInput{
			UserID: h.OwnerID, Type: model.NotifySystem, ActorID: 0,
			TargetType: "webhook", TargetID: h.ID,
			Title: fmt.Sprintf("Webhook failed %d times in a row", fails),
			Body:  truncate(lastErr, 180) + " · " + h.URL,
			URL:   "/settings?tab=webhooks",
		})
	}
}

func (s *Service) finishDelivery(id uint64, status string, attempts int, errMsg string) {
	now := Now()
	s.DB.Model(&model.WebhookDelivery{}).Where("id = ?", id).Updates(map[string]interface{}{
		"status": status, "attempts": attempts, "last_error": truncate(errMsg, 500), "delivered_at": now,
	})
}

// CreateWebhook registers a subscription after validating the destination.
func (s *Service) CreateWebhook(ctx context.Context, ownerID uint64, url, events string) (*model.Webhook, error) {
	if err := s.checkWebhookURL(url); err != nil {
		return nil, Invalid("webhook url is not allowed")
	}
	for _, e := range strings.Split(events, ",") {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if e != "*" && !contains(WebhookEvents, e) {
			return nil, Invalid("unknown webhook event %q", e)
		}
	}
	h := model.Webhook{OwnerID: ownerID, URL: url, Secret: RandomKey(24), Events: events, Active: true}
	if err := s.DB.WithContext(ctx).Create(&h).Error; err != nil {
		return nil, err
	}
	s.Audit(ctx, AuditEvent{ActorID: ownerID, Action: "webhook.create", TargetType: "webhook", TargetID: h.ID, Detail: url})
	return &h, nil
}

// UpdateWebhook edits URL, event list or the active switch.
func (s *Service) UpdateWebhook(ctx context.Context, ownerID, id uint64, url, events string, active *bool) (*model.Webhook, error) {
	var h model.Webhook
	if err := s.DB.WithContext(ctx).Where("id = ? AND owner_id = ?", id, ownerID).Take(&h).Error; err != nil {
		return nil, ErrNotFound
	}
	if url != "" && url != h.URL {
		if err := s.checkWebhookURL(url); err != nil {
			return nil, Invalid("webhook url is not allowed")
		}
		h.URL = url
	}
	if events != "" {
		for _, e := range strings.Split(events, ",") {
			e = strings.TrimSpace(e)
			if e == "" {
				continue
			}
			if e != "*" && !contains(WebhookEvents, e) {
				return nil, Invalid("unknown webhook event %q", e)
			}
		}
		h.Events = events
	}
	if active != nil {
		h.Active = *active
		if *active {
			h.FailCount = 0
		}
	}
	if err := s.DB.WithContext(ctx).Save(&h).Error; err != nil {
		return nil, err
	}
	return &h, nil
}

// TestWebhook sends one signed ping so an operator can verify the endpoint.
func (s *Service) TestWebhook(ctx context.Context, ownerID, id uint64) error {
	var h model.Webhook
	if err := s.DB.WithContext(ctx).Where("id = ? AND owner_id = ?", id, ownerID).Take(&h).Error; err != nil {
		return ErrNotFound
	}
	if err := s.checkWebhookURL(h.URL); err != nil {
		return Invalid("webhook url is not allowed")
	}
	payload := map[string]interface{}{
		"event": "ping", "webhook_id": h.ID, "occurred_at": Now().Format(time.RFC3339),
	}
	body, _ := json.Marshal(payload)
	mac := hmac.New(sha256.New, []byte(h.Secret))
	mac.Write(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL, bytes.NewReader(body))
	if err != nil {
		return Invalid("webhook url is unusable")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-OpenForum-Event", "ping")
	req.Header.Set("X-OpenForum-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	resp, err := webhookClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%w: status %d: %s", ErrUpstream, resp.StatusCode, truncate(string(raw), 120))
	}
	return nil
}

// ListWebhooks returns a caller's webhooks (secret redacted in the handler).
func (s *Service) ListWebhooks(ctx context.Context, ownerID uint64) ([]model.Webhook, error) {
	var rows []model.Webhook
	err := s.DB.WithContext(ctx).Where("owner_id = ?", ownerID).Order("id DESC").Find(&rows).Error
	return rows, err
}

// DeleteWebhook removes a subscription.
func (s *Service) DeleteWebhook(ctx context.Context, ownerID, id uint64) error {
	res := s.DB.WithContext(ctx).Where("id = ? AND owner_id = ?", id, ownerID).Delete(&model.Webhook{})
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	s.Audit(ctx, AuditEvent{ActorID: ownerID, Action: "webhook.delete", TargetType: "webhook", TargetID: id})
	return nil
}

// WebhookDeliveries lists the recent attempts for one hook.
func (s *Service) WebhookDeliveries(ctx context.Context, ownerID, id uint64, limit int) ([]model.WebhookDelivery, error) {
	var h model.Webhook
	if err := s.DB.WithContext(ctx).Where("id = ? AND owner_id = ?", id, ownerID).Take(&h).Error; err != nil {
		return nil, ErrNotFound
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []model.WebhookDelivery
	err := s.DB.WithContext(ctx).Where("webhook_id = ?", id).Order("id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
