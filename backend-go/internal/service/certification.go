package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// CertificationInput is the submission payload for verification. Exactly which
// fields matter depends on the requested type's declared requirements.
type CertificationInput struct {
	Type     string            `json:"type"` // any code from the catalogue
	RealName string            `json:"real_name"`
	IDNumber string            `json:"id_number"`
	OrgName  string            `json:"org_name"`
	Contact  string            `json:"contact"`
	Consent  bool              `json:"consent"`
	Extra    map[string]string `json:"extra"`
}

// SubmitCertification validates a request against the catalogue, runs the
// real-name provider when the type needs it, and files the request for review.
// Sensitive identifiers are encrypted at rest; only masked copies are stored in
// clear text and the plaintext never leaves this function.
func (s *Service) SubmitCertification(ctx context.Context, userID uint64, in CertificationInput) (*model.CertificationRequest, error) {
	if !s.Cfg.ModuleEnabled("certification") {
		return nil, fmt.Errorf("%w: certification is disabled on this instance", ErrNotConfigured)
	}
	t, err := certTypeOrFail(in.Type)
	if err != nil {
		return nil, err
	}
	in.RealName = strings.TrimSpace(in.RealName)
	in.IDNumber = strings.ToUpper(strings.TrimSpace(in.IDNumber))
	in.OrgName = strings.TrimSpace(in.OrgName)
	in.Contact = strings.TrimSpace(in.Contact)
	if err := validateCertInput(t, in); err != nil {
		return nil, err
	}

	// One open request per type, and an approved one blocks re-application
	// until it expires.
	var existing []model.CertificationRequest
	if err := s.DB.WithContext(ctx).Where("user_id = ? AND type = ? AND status IN ?", userID, t.Code,
		[]string{"pending", "approved"}).Find(&existing).Error; err != nil {
		return nil, err
	}
	for _, e := range existing {
		if e.Status == "approved" {
			return nil, fmt.Errorf("%w: this certification is already active", ErrConflict)
		}
		return nil, fmt.Errorf("%w: you already have a pending request for this type", ErrConflict)
	}

	req := model.CertificationRequest{UserID: userID, Type: t.Code, Status: "pending",
		RealName: in.RealName, OrgName: s.San.Text(in.OrgName), Contact: s.San.Text(in.Contact),
		RealNameMasked: MaskName(in.RealName)}
	if in.IDNumber != "" {
		encID, err := s.Cipher.Encrypt(in.IDNumber)
		if err != nil {
			return nil, err
		}
		req.IDNumberEnc = encID
		req.IDMasked = MaskIDNumber(in.IDNumber)
	}
	payload := map[string]string{}
	for k, v := range in.Extra {
		if !extraKeyRe.MatchString(k) {
			continue
		}
		payload[k] = truncate(s.San.Text(v), 300)
	}
	payload["consent_at"] = Now().Format(time.RFC3339)

	// Real-name gate. `local` and `http` can reject outright; `manual` only
	// parks the request, so nothing is approved without a human.
	if t.RealName {
		prov := s.realNameProvider(ctx)
		req.RealNameMethod = prov.Name()
		res, err := prov.Verify(ctx, RealNameRequest{Name: in.RealName, IDNumber: in.IDNumber,
			Scene: "cert." + t.Code, UserID: userID})
		if err != nil {
			return nil, err
		}
		req.RealNameResult = mustJSON(res)
		if prov.Name() != realNameProviderManual && !res.Matched {
			return nil, Invalid("real-name verification failed: %s", res.Message)
		}
	}

	raw, _ := json.Marshal(payload)
	req.Payload = string(raw)

	// AI precheck only annotates the request; it can never approve or reject.
	if s.AI != nil && s.Cfg.ModuleEnabled("ai_moderation") {
		text := fmt.Sprintf("%s %s %s %s", certLabel(t.Code), in.RealName, in.OrgName, in.Contact)
		if res, err := s.AI.Moderate(ctx, "certification", text); err == nil {
			req.AIPrecheck = mustJSON(res)
		}
	}
	if err := s.DB.WithContext(ctx).Create(&req).Error; err != nil {
		return nil, err
	}
	s.Audit(ctx, AuditEvent{ActorID: userID, Action: "certification.submit", TargetType: "certification",
		TargetID: req.ID, Detail: t.Code})

	if t.AutoApprove {
		if err := s.ReviewCertification(ctx, userID, req.ID, true, "auto approved", 0); err != nil {
			return nil, err
		}
	}
	return &req, nil
}

var extraKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// CertificationCatalog is the public list of verification products with the
// provider mode, so the UI can explain how a type will be checked.
func (s *Service) CertificationCatalog(ctx context.Context) map[string]interface{} {
	prov := s.realNameProvider(ctx).Name()
	types := CertTypes()
	out := make([]map[string]interface{}, 0, len(types))
	for _, t := range types {
		out = append(out, map[string]interface{}{
			"code": t.Code, "name": t.Name, "category": t.Category, "icon": t.Icon,
			"summary": t.Summary, "requires": t.Requires, "materials": t.Materials,
			"valid_months": t.ValidMonths, "realname": t.RealName, "orgs_only": t.OrgsOnly,
		})
	}
	var approved int64
	s.DB.WithContext(ctx).Model(&model.CertificationRequest{}).Where("status = ?", "approved").Count(&approved)
	return map[string]interface{}{"types": out, "categories": CertCategories(),
		"count": len(types), "realname_provider": prov, "approved_total": approved,
		"enabled": s.Cfg.ModuleEnabled("certification")}
}

func certIcon(code string) string {
	if t, ok := CertTypeByCode(code); ok {
		return t.Icon
	}
	return "认证"
}

// certSteps renders the review pipeline for the applicant UI.
func certSteps(code, status string) []map[string]interface{} {
	out := []map[string]interface{}{
		{"key": "submit", "label": "提交申请", "done": true},
		{"key": "realname", "label": "实名核验", "done": status != "pending"},
		{"key": "review", "label": "人工材料审核", "done": status == "approved" || status == "rejected"},
		{"key": "badge", "label": "标识生效", "done": status == "approved"},
	}
	return out
}

// certRealName exposes the masked identity plus the provider verdict to the
// owner and to reviewers, never the plaintext.
func certRealName(r model.CertificationRequest) map[string]interface{} {
	out := map[string]interface{}{"name": r.RealNameMasked, "id": r.IDMasked,
		"method": r.RealNameMethod}
	var res RealNameResult
	if r.RealNameResult != "" && json.Unmarshal([]byte(r.RealNameResult), &res) == nil {
		out["matched"] = res.Matched
		out["confidence"] = res.Confidence
		out["message"] = res.Message
	}
	return out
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
	up, err := sniffUpload(mime, r)
	if err != nil {
		return nil, err
	}
	switch up.mime {
	case "image/jpeg", "image/png", "image/webp", "application/pdf":
	default:
		return nil, Invalid("unsupported material type")
	}
	key := fmt.Sprintf("private/cert/%d/%s-%s%s", requestID, NewPublicID(), kind, up.ext)
	// Buffer to hash while storing.
	hasher := sha256.New()
	tee := io.TeeReader(io.LimitReader(up.reader, 10<<20+1), hasher)
	if err := s.Media.Put(ctx, key, tee, size, up.mime); err != nil {
		return nil, err
	}
	m := model.CertificationMaterial{RequestID: requestID, Kind: kind, MediaKey: key,
		SHA256: hex.EncodeToString(hasher.Sum(nil)), Mime: up.mime, Size: size, Encrypted: false}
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
		out = append(out, map[string]interface{}{"request": r, "materials": mats,
			"type_name": certLabel(r.Type), "type_icon": certIcon(r.Type),
			"steps": certSteps(r.Type, r.Status), "realname": certRealName(r)})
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
		out = append(out, map[string]interface{}{"request": r, "user": u, "materials": mats,
			"type_name": certLabel(r.Type), "realname": certRealName(r)})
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
		months := validMonths
		if t, ok := CertTypeByCode(req.Type); ok && months <= 0 {
			months = t.ValidMonths
		}
		if months > 0 {
			exp := now.AddDate(0, months, 0)
			updates["expires_at"] = &exp
		} else {
			updates["expires_at"] = nil
		}
	}
	updates["status"] = status
	if err := s.DB.WithContext(ctx).Model(&model.CertificationRequest{}).Where("id = ?", requestID).
		Updates(updates).Error; err != nil {
		return err
	}
	if approve {
		// VerifiedType is mirrored on the profile for fast rendering; the badge
		// code comes from the catalogue so every type has its own mark.
		badge := "verified"
		if t, ok := CertTypeByCode(req.Type); ok && t.Badge != "" {
			badge = t.Badge
		}
		s.DB.WithContext(ctx).Model(&model.UserProfile{}).Where("user_id = ?", req.UserID).
			Update("verified_type", req.Type)
		s.GrantBadge(ctx, req.UserID, badge)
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
