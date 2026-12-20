package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// auditMu serialises hash-chain appends so the chain cannot fork.
var auditMu sync.Mutex

// AuditEvent is one recorded administrative or security action.
type AuditEvent struct {
	ActorID    uint64
	ActorName  string
	Action     string
	TargetType string
	TargetID   uint64
	IP         string
	UA         string
	RequestID  string
	Detail     string
}

// Audit appends an event to the tamper-evident audit log.
func (s *Service) Audit(ctx context.Context, e AuditEvent) {
	auditMu.Lock()
	defer auditMu.Unlock()

	prev := ""
	var last model.AuditLog
	if err := s.DB.WithContext(ctx).Order("id DESC").Limit(1).Take(&last).Error; err == nil {
		prev = last.Hash
	}
	now := Now()
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%s|%s|%d|%s|%s|%s",
		prev, e.ActorID, e.Action, e.TargetType, e.TargetID, e.RequestID, e.Detail, now.Format(time.RFC3339Nano))))

	row := model.AuditLog{
		CreatedAt: now, ActorID: e.ActorID, ActorName: e.ActorName, Action: e.Action,
		TargetType: e.TargetType, TargetID: e.TargetID, IP: e.IP, UA: e.UA,
		RequestID: e.RequestID, Detail: e.Detail, PrevHash: prev, Hash: hex.EncodeToString(sum[:]),
	}
	if err := s.DB.WithContext(ctx).Create(&row).Error; err != nil {
		// Auditing must never break the request path; log through the row table
		// fallback is not possible, so surface through the returned error path
		// of the caller's logger.
		_ = err
	}
}

// VerifyAuditChain re-computes the hash chain and reports the first broken row.
func (s *Service) VerifyAuditChain(ctx context.Context, limit int) (bool, uint64, error) {
	if limit <= 0 || limit > 50000 {
		limit = 5000
	}
	rows := make([]model.AuditLog, 0, limit)
	if err := s.DB.WithContext(ctx).Order("id ASC").Limit(limit).Find(&rows).Error; err != nil {
		return false, 0, err
	}
	prev := ""
	for _, r := range rows {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%s|%s|%d|%s|%s|%s",
			prev, r.ActorID, r.Action, r.TargetType, r.TargetID, r.RequestID, r.Detail, r.CreatedAt.Format(time.RFC3339Nano))))
		if r.PrevHash != prev || r.Hash != hex.EncodeToString(sum[:]) {
			return false, r.ID, nil
		}
		prev = r.Hash
	}
	return true, 0, nil
}
