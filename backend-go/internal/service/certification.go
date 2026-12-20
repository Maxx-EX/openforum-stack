package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// CertificationInput is the submission payload for verification.
type CertificationInput struct {
	Type     string            `json:"type"` // personal|streamer|official|enterprise
	RealName string            `json:"real_name"`
	IDNumber string            `json:"id_number"`
	OrgName  string            `json:"org_name"`
	Contact  string            `json:"contact"`
	Extra    map[string]string `json:"extra"`
}

var certTypes = map[string]bool{"personal": true, "streamer": true, "official": true, "enterprise": true}

// SubmitCertification creates a pending verification request. Sensitive
// identifiers are encrypted at rest with AES-GCM; the plaintext never leaves
// this function.
func (s *Service) SubmitCertification(ctx context.Context, userID uint64, in CertificationInput) (*model.CertificationRequest, error) {
	if !s.Cfg.ModuleEnabled("certification") {
		return nil, fmt.Errorf("%w: certification is disabled on this instance", ErrNotConfigured)
	}
	if !certTypes[in.Type] {
		return nil, Invalid("invalid certification type")
	}
	if in.Type == "personal" || in.Type == "streamer" {
		if len(in.RealName) < 2 || len(in.RealName) > 32 {
			return nil, Invalid("real name is required")
		}
		if !validIDNumber(in.IDNumber) {
			return nil, Invalid("id number looks invalid")
		}
	}
	if in.Type == "official" || in.Type == "enterprise" {
		if len(in.OrgName) < 2 {
			return nil, Invalid("organisation name is required")
		}
	}
	var open int64
	s.DB.WithContext(ctx).Model(&model.CertificationRequest{}).
		Where("user_id = ? AND status = ?", userID, "pending").Count(&open)
	if open > 0 {
		return nil, fmt.Errorf("%w: you already have a pending request", ErrConflict)
	}
	encID, err := s.Cipher.Encrypt(in.IDNumber)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(in.Extra)
	req := model.CertificationRequest{UserID: userID, Type: in.Type, Status: "pending",
		RealName: in.RealName, IDNumberEnc: encID, OrgName: s.San.Text(in.OrgName),
		Contact: s.San.Text(in.Contact), Payload: string(raw)}

	// AI precheck only annotates the request; it can never approve or reject.
	if s.AI != nil && s.Cfg.ModuleEnabled("ai_moderation") {
		text := fmt.Sprintf("%s %s %s", in.RealName, in.OrgName, in.Contact)
		if res, err := s.AI.Moderate(ctx, "certification", text); err == nil {
			b, _ := json.Marshal(res)
			req.AIPrecheck = string(b)
		}
	}
	if err := s.DB.WithContext(ctx).Create(&req).Error; err != nil {
		return nil, err
	}
	s.Audit(ctx, AuditEvent{ActorID: userID, Action: "certification.submit", TargetType: "certification",
		TargetID: req.ID, Detail: in.Type})
	return &req, nil
}

func validIDNumber(id string) bool {
	if len(id) != 18 {
		return false
	}
	sum := 0
	weights := []int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}
	check := "10X98765432"
	for i := 0; i < 17; i++ {
		c := id[i]
		if c < '0' || c > '9' {
			return false
		}
		sum += int(c-'0') * weights[i]
	}
	last := id[17]
	if last == 'x' {
		last = 'X'
	}
	return check[sum%11] == last
}

// UploadMaterial attaches evidence to a pending request.
func (s *Service) UploadMaterial(ctx context.Context, userID, requestID uint64, kind, mime string, size int64, r io.Reader) (*model.CertificationMaterial, error) {
	var req model.CertificationRequest
	if err := s.DB.WithContext(ctx).Take(&req, requestID).Error; err != nil {
		return nil, ErrNotFound
	}
	if req.UserID != userID {
		return nil, ErrForbidden
	}
	if req.Status != "pending" {
		return nil, Invalid("request is already decided")
	}
	if size > 10<<20 {
		return nil, Invalid("material larger than 10MB")
	}
	switch kind {
	case "id_card", "license", "face", "proof":
	default:
		return nil, Invalid("invalid material kind")
	}
	if mime != "image/jpeg" && mime != "image/png" && mime != "image/webp" && mime != "application/pdf" {
		return nil, Invalid("unsupported material type")
	}
	key := fmt.Sprintf("private/cert/%d/%s-%s", requestID, NewPublicID(), kind)
	// Buffer to hash while storing.
	hasher := sha256.New()
	tee := io.TeeReader(io.LimitReader(r, 10<<20+1), hasher)
	if err := s.Media.Put(ctx, key, tee, size, mime); err != nil {
		return nil, err
	}
	m := model.CertificationMaterial{RequestID: requestID, Kind: kind, MediaKey: key,
		SHA256: hex.EncodeToString(hasher.Sum(nil)), Mime: mime, Size: size, Encrypted: false}
	if err := s.DB.WithContext(ctx).Create(&m).Error; err != nil {
		return nil, err
	}
	s.DB.WithContext(ctx).Create(&model.MaterialAccessLog{MaterialID: m.ID, ViewerID: userID,
		Action: "upload"})
	return &m, nil
}

// MyCertifications lists the caller's requests with material metadata.
func (s *Service) MyCertifications(ctx context.Context, userID uint64) ([]map[string]interface{}, error) {
	var reqs []model.CertificationRequest
	if err := s.DB.WithContext(ctx).Where("user_id = ?", userID).Order("id DESC").Find(&reqs).Error; err != nil {
		return nil, err
	}
	out := make([]map[string]interface{}, 0, len(reqs))
	for _, r := range reqs {
		var mats []model.CertificationMaterial
		s.DB.WithContext(ctx).Select("id, request_id, kind, mime, size, created_at").
			Where("request_id = ?", r.ID).Find(&mats)
		out = append(out, map[string]interface{}{"request": r, "materials": mats})
	}
	return out, nil
}

// ListCertifications is the admin review queue.
func (s *Service) ListCertifications(ctx context.Context, status string, page, size int) ([]map[string]interface{}, map[string]interface{}, error) {
	q := s.DB.WithContext(ctx).Model(&model.CertificationRequest{})
	if status != "" && status != "all" {
		q = q.Where("status = ?", status)
	}
	var total int64
	q.Count(&total)
	var rows []model.CertificationRequest
	if err := q.Order("id ASC").Scopes(paginate(page, size)).Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	out := make([]map[string]interface{}, 0, len(rows))
	for _, r := range rows {
		u, _ := s.PublicUserByID(ctx, r.UserID, 0)
		var mats []model.CertificationMaterial
		s.DB.WithContext(ctx).Select("id, request_id, kind, mime, size").Where("request_id = ?", r.ID).Find(&mats)
		out = append(out, map[string]interface{}{"request": r, "user": u, "materials": mats})
	}
	return out, slicePage(page, size, total), nil
}

// ReviewCertification approves or rejects a request.
func (s *Service) ReviewCertification(ctx context.Context, actorID, requestID uint64, approve bool, note string, validMonths int) error {
	var req model.CertificationRequest
	if err := s.DB.WithContext(ctx).Take(&req, requestID).Error; err != nil {
		return ErrNotFound
	}
	if req.Status != "pending" {
		return Invalid("request already decided")
	}
	now := Now()
	status := "rejected"
	updates := map[string]interface{}{"reviewer_id": actorID, "review_note": truncate(note, 500),
		"reviewed_at": now}
	if approve {
		status = "approved"
		if validMonths > 0 {
			exp := now.AddDate(0, validMonths, 0)
			updates["expires_at"] = &exp
		}
	}
	updates["status"] = status
	if err := s.DB.WithContext(ctx).Model(&model.CertificationRequest{}).Where("id = ?", requestID).
		Updates(updates).Error; err != nil {
		return err
	}
	if approve {
		// VerifiedType is mirrored on the profile for fast rendering.
		s.DB.WithContext(ctx).Model(&model.UserProfile{}).Where("user_id = ?", req.UserID).
			Update("verified_type", req.Type)
		s.GrantBadge(ctx, req.UserID, "verified")
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "certification." + status, TargetType: "certification",
		TargetID: requestID, Detail: note})
	s.Notify(ctx, NotifyInput{UserID: req.UserID, Type: "system", ActorID: actorID,
		TargetType: "certification", TargetID: requestID,
		Title: "Verification " + status, Body: truncate(note, 200)})
	return nil
}

// MaterialURL issues a short-lived, audited link to a private material. Only
// the owner and staff may read it.
func (s *Service) MaterialURL(ctx context.Context, actorID uint64, isStaff bool, materialID uint64) (string, error) {
	var m model.CertificationMaterial
	if err := s.DB.WithContext(ctx).Take(&m, materialID).Error; err != nil {
		return "", ErrNotFound
	}
	var req model.CertificationRequest
	if err := s.DB.WithContext(ctx).Take(&req, m.RequestID).Error; err != nil {
		return "", ErrNotFound
	}
	if req.UserID != actorID && !isStaff {
		return "", ErrForbidden
	}
	s.DB.WithContext(ctx).Create(&model.MaterialAccessLog{MaterialID: m.ID, ViewerID: actorID,
		Action: "view"})
	ttl := 5 * time.Minute
	if isStaff {
		ttl = 15 * time.Minute
	}
	return s.Media.URL(m.MediaKey, ttl), nil
}

// ExpireCertifications downgrades profiles whose verification lapsed. Called
// from the scheduler.
func (s *Service) ExpireCertifications(ctx context.Context) (int, error) {
	var expired []model.CertificationRequest
	if err := s.DB.WithContext(ctx).Where("status = ? AND expires_at IS NOT NULL AND expires_at < ?", "approved", Now()).
		Limit(500).Find(&expired).Error; err != nil {
		return 0, err
	}
	for _, r := range expired {
		s.DB.WithContext(ctx).Model(&model.CertificationRequest{}).Where("id = ?", r.ID).Update("status", "expired")
		s.DB.WithContext(ctx).Model(&model.UserProfile{}).Where("user_id = ?", r.UserID).
			Update("verified_type", "")
	}
	return len(expired), nil
}
