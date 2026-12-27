package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// CreateOrder opens an order in the "created" state. Prices always come from
// the database, never from the client.
func (s *Service) CreateOrder(ctx context.Context, userID uint64, productType string, productID uint64, title string, amount int64, currency string, meta map[string]string) (*model.Order, error) {
	if amount < 0 {
		return nil, Invalid("invalid amount")
	}
	if currency == "" {
		currency = "CNY"
	}
	raw, _ := json.Marshal(meta)
	order := model.Order{
		OrderNo:        newOrderNo(),
		UserID:         userID,
		ProductType:    productType,
		ProductID:      productID,
		Title:          truncate(title, 180),
		AmountCents:    amount,
		Currency:       currency,
		Status:         model.OrderCreated,
		Meta:           string(raw),
		IdempotencyKey: newOrderNo(),
	}
	exp := Now().Add(30 * time.Minute)
	order.ExpiresAt = &exp
	if err := s.DB.WithContext(ctx).Create(&order).Error; err != nil {
		return nil, err
	}
	return &order, nil
}

func newOrderNo() string {
	return "OF" + strings.ToUpper(strings.ReplaceAll(NewPublicID(), "-", ""))[:24]
}

// BuyMembership creates the order for a plan.
func (s *Service) BuyMembership(ctx context.Context, userID uint64, planID uint64) (*model.Order, error) {
	var plan model.MembershipPlan
	if err := s.DB.WithContext(ctx).Take(&plan, planID).Error; err != nil {
		return nil, ErrNotFound
	}
	if !plan.Active {
		return nil, Invalid("plan is not for sale")
	}
	if plan.PriceCents == 0 {
		// Free plan: grant immediately, no payment step.
		order, err := s.CreateOrder(ctx, userID, "membership", plan.ID, plan.Name, 0, plan.Currency, nil)
		if err != nil {
			return nil, err
		}
		if err := s.markOrderPaid(ctx, order.OrderNo, "free", ""); err != nil {
			return nil, err
		}
		var fresh model.Order
		if err := s.DB.WithContext(ctx).Take(&fresh, order.ID).Error; err == nil {
			return &fresh, nil
		}
		return order, nil
	}
	return s.CreateOrder(ctx, userID, "membership", plan.ID, plan.Name, plan.PriceCents, plan.Currency,
		map[string]string{"plan_code": plan.Code})
}

// PayOrder starts a payment and returns the redirect payload.
func (s *Service) PayOrder(ctx context.Context, userID uint64, orderNo, provider string) (map[string]interface{}, error) {
	var o model.Order
	if err := s.DB.WithContext(ctx).Where("order_no = ? AND user_id = ?", orderNo, userID).Take(&o).Error; err != nil {
		return nil, ErrNotFound
	}
	if o.Status == model.OrderPaid {
		return map[string]interface{}{"status": "paid"}, nil
	}
	if o.Status != model.OrderCreated {
		return nil, Invalid("order cannot be paid in state %s", o.Status)
	}
	if o.ExpiresAt != nil && Now().After(*o.ExpiresAt) {
		s.DB.Model(&model.Order{}).Where("id = ?", o.ID).Update("status", model.OrderClosed)
		return nil, Invalid("order expired")
	}
	if provider == "" {
		provider = s.Cfg.Payment.Provider
	}
	switch provider {
	case "stripe":
		u, err := s.stripeCheckout(ctx, &o)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"provider": provider, "checkout_url": u, "order_no": o.OrderNo}, nil
	case "manual", "":
		if err := s.DB.Model(&model.Order{}).Where("id = ?", o.ID).Update("provider", "manual").Error; err != nil {
			return nil, err
		}
		return map[string]interface{}{"provider": "manual", "order_no": o.OrderNo,
			"instructions": "Contact an administrator to confirm the transfer; the order will be activated manually."}, nil
	default:
		return nil, Invalid("unsupported payment provider")
	}
}

// stripeCheckout creates a Stripe Checkout Session.
func (s *Service) stripeCheckout(ctx context.Context, o *model.Order) (string, error) {
	if s.Cfg.Payment.StripeSecret == "" {
		return "", fmt.Errorf("%w: stripe is not configured", ErrNotConfigured)
	}
	form := url.Values{}
	form.Set("mode", "payment")
	form.Set("success_url", strings.TrimRight(s.Cfg.App.BaseURL, "/")+"/pay/success?order="+o.OrderNo)
	form.Set("cancel_url", strings.TrimRight(s.Cfg.App.BaseURL, "/")+"/pay/cancel?order="+o.OrderNo)
	form.Set("client_reference_id", o.OrderNo)
	form.Set("line_items[0][quantity]", "1")
	form.Set("line_items[0][price_data][currency]", strings.ToLower(o.Currency))
	form.Set("line_items[0][price_data][unit_amount]", strconv.FormatInt(o.AmountCents, 10))
	form.Set("line_items[0][price_data][product_data][name]", o.Title)
	form.Set("metadata[order_no]", o.OrderNo)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.stripe.com/v1/checkout/sessions",
		strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+s.Cfg.Payment.StripeSecret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("stripe error %d: %s", resp.StatusCode, truncate(string(body), 200))
	}
	var out struct {
		URL string `json:"url"`
		ID  string `json:"id"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	if out.URL == "" {
		return "", fmt.Errorf("stripe returned no checkout url")
	}
	s.DB.Model(&model.Order{}).Where("id = ?", o.ID).Updates(map[string]interface{}{
		"provider": "stripe", "provider_txn_id": out.ID,
	})
	return out.URL, nil
}

// VerifyStripeSignature validates the Stripe-Signature header.
func (s *Service) VerifyStripeSignature(payload []byte, header string, tolerance time.Duration) error {
	secret := s.Cfg.Payment.StripeWebhookSecret
	if secret == "" {
		return fmt.Errorf("%w: stripe webhook secret missing", ErrNotConfigured)
	}
	var ts string
	var sigs []string
	for _, part := range strings.Split(header, ",") {
		kv := strings.SplitN(part, "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "t":
			ts = kv[1]
		case "v1":
			sigs = append(sigs, kv[1])
		}
	}
	if ts == "" || len(sigs) == 0 {
		return fmt.Errorf("malformed signature header")
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return fmt.Errorf("bad timestamp")
	}
	if tolerance > 0 && absDuration(time.Since(time.Unix(sec, 0))) > tolerance {
		return fmt.Errorf("signature timestamp outside tolerance")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts))
	mac.Write([]byte("."))
	mac.Write(payload)
	want := hex.EncodeToString(mac.Sum(nil))
	for _, sig := range sigs {
		if hmac.Equal([]byte(sig), []byte(want)) {
			return nil
		}
	}
	return fmt.Errorf("signature mismatch")
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// HandleStripeEvent processes checkout.session.completed.
func (s *Service) HandleStripeEvent(ctx context.Context, payload []byte) error {
	var ev struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Data struct {
			Object struct {
				ClientReferenceID string            `json:"client_reference_id"`
				AmountTotal       int64             `json:"amount_total"`
				PaymentIntent     string            `json:"payment_intent"`
				Metadata          map[string]string `json:"metadata"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &ev); err != nil {
		return Invalid("invalid webhook payload")
	}
	orderNo := ev.Data.Object.ClientReferenceID
	if orderNo == "" {
		orderNo = ev.Data.Object.Metadata["order_no"]
	}
	if orderNo == "" {
		return Invalid("event has no order reference")
	}
	// Idempotency: the provider event id must be unique.
	rec := model.PaymentRecord{Provider: "stripe", Event: ev.Type, AmountCents: ev.Data.Object.AmountTotal,
		SignatureOK: true, IdempotencyKey: ev.ID, Payload: truncate(string(payload), 4000)}
	if err := s.DB.WithContext(ctx).Create(&rec).Error; err != nil {
		// Duplicate event: nothing to do.
		return nil
	}
	switch ev.Type {
	case "checkout.session.completed", "payment_intent.succeeded":
		return s.markOrderPaid(ctx, orderNo, "stripe", ev.Data.Object.PaymentIntent)
	case "charge.refunded":
		return s.markOrderRefunded(ctx, orderNo, "stripe")
	}
	return nil
}

// MarkOrderPaidManual is the admin escape hatch for bank transfers.
func (s *Service) MarkOrderPaidManual(ctx context.Context, actorID uint64, orderNo, note string) error {
	if err := s.markOrderPaid(ctx, orderNo, "manual", ""); err != nil {
		return err
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "order.manual_paid", TargetType: "order",
		Detail: orderNo + " " + note})
	return nil
}

func (s *Service) markOrderPaid(ctx context.Context, orderNo, provider, txn string) error {
	var o model.Order
	if err := s.DB.WithContext(ctx).Where("order_no = ?", orderNo).Take(&o).Error; err != nil {
		return ErrNotFound
	}
	if o.Status == model.OrderPaid {
		return nil
	}
	now := Now()
	if err := s.DB.WithContext(ctx).Model(&model.Order{}).Where("id = ?", o.ID).Updates(map[string]interface{}{
		"status": model.OrderPaid, "paid_at": now, "provider": provider, "provider_txn_id": txn,
	}).Error; err != nil {
		return err
	}
	o.Status = model.OrderPaid
	o.PaidAt = &now
	o.Provider = provider
	if err := s.FulfillOrder(ctx, &o); err != nil {
		return err
	}
	s.Notify(ctx, NotifyInput{UserID: o.UserID, Type: "system", TargetType: "order", TargetID: o.ID,
		Title: "Payment received", Body: o.Title})
	return nil
}

func (s *Service) markOrderRefunded(ctx context.Context, orderNo, provider string) error {
	var o model.Order
	if err := s.DB.WithContext(ctx).Where("order_no = ?", orderNo).Take(&o).Error; err != nil {
		return ErrNotFound
	}
	now := Now()
	if err := s.DB.WithContext(ctx).Model(&model.Order{}).Where("id = ?", o.ID).Updates(map[string]interface{}{
		"status": model.OrderRefunded, "refunded_at": now,
	}).Error; err != nil {
		return err
	}
	if o.ProductType == "membership" {
		s.DB.WithContext(ctx).Model(&model.Subscription{}).
			Where("order_id = ?", o.ID).Updates(map[string]interface{}{"status": "cancelled", "expires_at": now})
	}
	if o.ProductType == "channel" {
		s.DB.WithContext(ctx).Model(&model.ChannelSubscription{}).
			Where("channel_id = ? AND user_id = ? AND source = ?", o.ProductID, o.UserID, "paid").
			Delete(&model.ChannelSubscription{})
	}
	s.Audit(ctx, AuditEvent{ActorID: 0, Action: "order.refunded", TargetType: "order", TargetID: o.ID})
	return nil
}

// FulfillOrder grants the purchased entitlement exactly once per order.
func (s *Service) FulfillOrder(ctx context.Context, o *model.Order) error {
	switch o.ProductType {
	case "membership":
		var plan model.MembershipPlan
		if err := s.DB.WithContext(ctx).Take(&plan, o.ProductID).Error; err != nil {
			return err
		}
		var existing model.Subscription
		err := s.DB.WithContext(ctx).Where("order_id = ?", o.ID).Take(&existing).Error
		if err == nil {
			return nil
		}
		now := Now()
		start := now
		// Stack renewal on top of an active subscription.
		var current model.Subscription
		if e := s.DB.WithContext(ctx).Where("user_id = ? AND status = ? AND expires_at > ?", o.UserID, "active", now).
			Order("expires_at DESC").Take(&current).Error; e == nil {
			start = current.ExpiresAt
			s.DB.Model(&model.Subscription{}).Where("id = ?", current.ID).Update("status", "superseded")
		}
		days := plan.PeriodDays
		if days <= 0 {
			days = 30
		}
		sub := model.Subscription{UserID: o.UserID, PlanID: plan.ID, Status: "active",
			StartedAt: start, ExpiresAt: start.AddDate(0, 0, days), OrderID: o.ID}
		if err := s.DB.WithContext(ctx).Create(&sub).Error; err != nil {
			return err
		}
		s.DB.WithContext(ctx).Model(&model.User{}).Where("id = ?", o.UserID).Update("level", plan.Level)
		s.AwardPoints(ctx, o.UserID, int64(o.AmountCents/100), "order.paid", "order", o.ID, "")
	case "channel":
		var c model.Channel
		if err := s.DB.WithContext(ctx).Take(&c, o.ProductID).Error; err != nil {
			return err
		}
		exp := Now().AddDate(0, 1, 0)
		var existing model.ChannelSubscription
		err := s.DB.WithContext(ctx).Where("channel_id = ? AND user_id = ?", c.ID, o.UserID).Take(&existing).Error
		if err == nil {
			return s.DB.WithContext(ctx).Model(&model.ChannelSubscription{}).Where("id = ?", existing.ID).
				Updates(map[string]interface{}{"source": "paid", "expires_at": exp}).Error
		}
		if err := s.DB.WithContext(ctx).Create(&model.ChannelSubscription{ChannelID: c.ID, UserID: o.UserID,
			Source: "paid", ExpiresAt: &exp}).Error; err != nil {
			return err
		}
		s.DB.WithContext(ctx).Model(&model.Channel{}).Where("id = ?", c.ID).
			UpdateColumn("subscriber_count", gorm.Expr("subscriber_count + 1"))
	case "marketplace":
		var l model.Listing
		if err := s.DB.WithContext(ctx).Take(&l, o.ProductID).Error; err != nil {
			return err
		}
		_, created, err := s.GrantEntitlement(ctx, o.UserID, l.Kind, l.TargetID, l.ID, o.ID)
		if err != nil {
			return err
		}
		if !created {
			// Replayed fulfilment: access already granted, counters already bumped.
			return nil
		}
		now := Now()
		if err := s.DB.WithContext(ctx).Model(&model.Listing{}).Where("id = ?", l.ID).
			Updates(map[string]interface{}{
				"sales":         gorm.Expr("sales + ?", 1),
				"revenue_cents": gorm.Expr("revenue_cents + ?", o.AmountCents),
				"sold_at":       now,
			}).Error; err != nil {
			return err
		}
		s.Notify(ctx, NotifyInput{
			UserID: l.SellerID, ActorID: o.UserID, Type: model.NotifyOrder,
			TargetType: "listing", TargetID: l.ID,
			Title: "你有新的成交", Body: trxTitle(l.Title, o.AmountCents, o.Currency),
			URL: "/marketplace/" + l.PublicID,
		})
		s.AwardPoints(ctx, l.SellerID, int64(o.AmountCents/100), "listing.sold", "listing", l.ID, "")
	case "plugin":
		var p model.Plugin
		if err := s.DB.WithContext(ctx).Take(&p, o.ProductID).Error; err != nil {
			return err
		}
		s.DB.WithContext(ctx).Model(&model.Plugin{}).Where("id = ?", p.ID).Update("installed", true)
	}
	return nil
}

// trxTitle renders "标题 · ¥12.00" for seller notifications.
func trxTitle(title string, cents int64, currency string) string {
	return title + " · " + formatMoney(cents, currency)
}

// formatMoney is intentionally simple: manual settlement and Stripe both store
// integer cents, so no float rounding is involved anywhere.
func formatMoney(cents int64, currency string) string {
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}
	sym := "¥"
	switch currency {
	case "USD":
		sym = "$"
	case "EUR":
		sym = "€"
	}
	return fmt.Sprintf("%s%s%d.%02d", sign, sym, cents/100, cents%100)
}

// ListOrders returns the caller's order history.
func (s *Service) ListOrders(ctx context.Context, userID uint64, status string, page, size int) ([]model.Order, map[string]interface{}, error) {
	q := s.DB.WithContext(ctx).Model(&model.Order{}).Where("user_id = ?", userID)
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var total int64
	q.Count(&total)
	var rows []model.Order
	if err := q.Order("id DESC").Scopes(paginate(page, size)).Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	return rows, slicePage(page, size, total), nil
}

// SeedDefaultPlans inserts the free and pro plans when the table is empty.
func (s *Service) SeedDefaultPlans(ctx context.Context) error {
	var n int64
	s.DB.WithContext(ctx).Model(&model.MembershipPlan{}).Count(&n)
	if n > 0 {
		return nil
	}
	plans := []model.MembershipPlan{
		{Code: "free", Name: "Free", Level: 0, PriceCents: 0, Currency: "CNY", PeriodDays: 36500,
			Benefits: `{"features":["post","comment","basic"]}`, StorageQuota: 2, Active: true},
		{Code: "pro", Name: "Pro", Level: 1, PriceCents: 2900, Currency: "CNY", PeriodDays: 30,
			Benefits: `{"features":["badge","large_upload","no_ads","priority_review"]}`, StorageQuota: 50, VideoQuota: 20, Active: true},
		{Code: "creator", Name: "Creator", Level: 2, PriceCents: 9900, Currency: "CNY", PeriodDays: 30,
			Benefits: `{"features":["badge","analytics","paid_channel","priority_support"]}`, StorageQuota: 200, VideoQuota: 100, Active: true},
	}
	for i := range plans {
		if err := s.DB.WithContext(ctx).Create(&plans[i]).Error; err != nil {
			return err
		}
	}
	return nil
}
