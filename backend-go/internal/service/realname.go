package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/openforum/openforum/backend-go/internal/security"
)

// RealNameRequest is what a provider needs to check an identity. The ID number
// is passed through memory only and never logged.
type RealNameRequest struct {
	Name     string `json:"name"`
	IDNumber string `json:"id_number"`
	Scene    string `json:"scene"`
	UserID   uint64 `json:"user_id"`
}

// RealNameResult is the normalised answer every provider must return.
type RealNameResult struct {
	Matched    bool      `json:"matched"`
	Provider   string    `json:"provider"`
	Confidence string    `json:"confidence"` // high|medium|low|pending
	Reference  string    `json:"reference"`
	Message    string    `json:"message"`
	CheckedAt  time.Time `json:"checked_at"`
}

// RealNameProvider is the seam that lets an operator plug a commercial
// identity service (or the built-in offline checker) without touching the
// certification flow.
type RealNameProvider interface {
	Name() string
	Verify(ctx context.Context, req RealNameRequest) (RealNameResult, error)
}

const (
	realNameProviderLocal  = "local"
	realNameProviderManual = "manual"
	realNameProviderHTTP   = "http"
)

// realNameProvider resolves the configured provider. `local` is the default so
// a fresh install never calls out to the network.
func (s *Service) realNameProvider(ctx context.Context) RealNameProvider {
	kind := strings.ToLower(strings.TrimSpace(s.settingString(ctx, "certification.realname.provider", realNameProviderLocal)))
	switch kind {
	case realNameProviderManual:
		return manualRealNameProvider{}
	case realNameProviderHTTP:
		endpoint := s.settingString(ctx, "certification.realname.endpoint", "")
		secret := s.settingString(ctx, "certification.realname.secret", "")
		if endpoint == "" {
			return localRealNameProvider{}
		}
		return &httpRealNameProvider{endpoint: endpoint, secret: secret}
	default:
		return localRealNameProvider{}
	}
}

// localRealNameProvider performs the checks that are possible offline: number
// checksum, birth date plausibility, region prefix and name shape. It is honest
// about being weak evidence (confidence=low) and is meant for self-hosted
// communities that do not want to ship identity data to a third party.
type localRealNameProvider struct{}

// Name returns the provider key.
func (localRealNameProvider) Name() string { return realNameProviderLocal }

// Verify runs the offline checks.
func (localRealNameProvider) Verify(_ context.Context, req RealNameRequest) (RealNameResult, error) {
	res := RealNameResult{Provider: realNameProviderLocal, Confidence: "low", CheckedAt: Now()}
	if !validPersonName(req.Name) {
		res.Message = "name format is invalid"
		return res, nil
	}
	if !validIDNumber(req.IDNumber) {
		res.Message = "id number checksum failed"
		return res, nil
	}
	if err := checkIDBirthDate(req.IDNumber); err != nil {
		res.Message = err.Error()
		return res, nil
	}
	if err := checkIDRegion(req.IDNumber); err != nil {
		res.Message = err.Error()
		return res, nil
	}
	res.Matched = true
	res.Reference = "local:" + security.HMACHex("openforum-local-realname", req.IDNumber)[:16]
	res.Message = "offline checks passed; a reviewer may still ask for evidence"
	return res, nil
}

// manualRealNameProvider parks the request for a human. It never claims a
// match, so nothing is auto-approved.
type manualRealNameProvider struct{}

// Name returns the provider key.
func (manualRealNameProvider) Name() string { return realNameProviderManual }

// Verify returns a pending result.
func (manualRealNameProvider) Verify(_ context.Context, req RealNameRequest) (RealNameResult, error) {
	return RealNameResult{Matched: false, Provider: realNameProviderManual, Confidence: "pending",
		Message: "queued for manual review", CheckedAt: Now()}, nil
}

// httpRealNameProvider talks to an operator-supplied gateway. The request is
// signed with HMAC-SHA256 so the gateway can authenticate the instance, and the
// endpoint is SSRF-checked before every call.
type httpRealNameProvider struct {
	endpoint string
	secret   string
	client   *http.Client
}

// Name returns the provider key.
func (p *httpRealNameProvider) Name() string { return realNameProviderHTTP }

// Verify posts the identity and maps the answer.
func (p *httpRealNameProvider) Verify(ctx context.Context, req RealNameRequest) (RealNameResult, error) {
	if err := security.ValidateOutboundURL(p.endpoint); err != nil {
		return RealNameResult{}, fmt.Errorf("%w: real-name endpoint is not allowed", ErrNotConfigured)
	}
	body, _ := json.Marshal(req)
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(body))
	if err != nil {
		return RealNameResult{}, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("X-OF-Signature", "sha256="+security.HMACHex(p.secret, string(body)))
	hreq.Header.Set("X-OF-Scene", req.Scene)
	cli := p.client
	if cli == nil {
		cli = &http.Client{Timeout: 8 * time.Second}
	}
	resp, err := cli.Do(hreq)
	if err != nil {
		return RealNameResult{}, fmt.Errorf("%w: real-name gateway unreachable", ErrUpstream)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	if resp.StatusCode >= 300 {
		return RealNameResult{}, fmt.Errorf("%w: real-name gateway returned %d", ErrUpstream, resp.StatusCode)
	}
	var payload struct {
		Matched    bool   `json:"matched"`
		Reference  string `json:"reference"`
		Message    string `json:"message"`
		Confidence string `json:"confidence"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return RealNameResult{}, fmt.Errorf("%w: real-name gateway returned malformed json", ErrUpstream)
	}
	if payload.Confidence == "" {
		payload.Confidence = "medium"
	}
	return RealNameResult{Matched: payload.Matched, Provider: realNameProviderHTTP,
		Confidence: payload.Confidence, Reference: truncate(payload.Reference, 120),
		Message: truncate(payload.Message, 240), CheckedAt: Now()}, nil
}

// checkIDBirthDate validates the embedded date of birth.
func checkIDBirthDate(id string) error {
	year := atoiSafe(id[6:10])
	month := atoiSafe(id[10:12])
	day := atoiSafe(id[12:14])
	if year < 1900 || month < 1 || month > 12 || day < 1 || day > 31 {
		return errors.New("id number birth date is invalid")
	}
	birth := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if birth.After(Now().AddDate(-10, 0, 0)) {
		return errors.New("id number birth date is too recent")
	}
	return nil
}

// checkIDRegion rejects the 00/99 placeholder prefixes that never appear in
// real administrative division codes.
func checkIDRegion(id string) error {
	prov := atoiSafe(id[0:2])
	if prov < 11 || prov > 82 {
		return errors.New("id number region prefix is invalid")
	}
	return nil
}

func atoiSafe(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return -1
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// MaskIDNumber keeps the first 4 and last 4 digits, hiding the birth date.
func MaskIDNumber(id string) string {
	id = strings.TrimSpace(id)
	if len(id) < 10 {
		return "****"
	}
	return id[:4] + strings.Repeat("*", len(id)-8) + id[len(id)-4:]
}

// MaskName keeps the first character of a name.
func MaskName(name string) string {
	r := []rune(strings.TrimSpace(name))
	if len(r) == 0 {
		return "**"
	}
	if len(r) == 1 {
		return string(r[0]) + "*"
	}
	return string(r[0]) + strings.Repeat("*", len(r)-1)
}

// MaskEmail hides the local part of an address for admin listings.
func MaskEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return email
	}
	local := email[:at]
	if len(local) <= 2 {
		return local[:1] + "***" + email[at:]
	}
	return local[:2] + "***" + email[at:]
}

// MaskPhone keeps the first three and last two digits.
func MaskPhone(phone string) string {
	if len(phone) < 7 {
		return phone
	}
	return phone[:3] + strings.Repeat("*", len(phone)-5) + phone[len(phone)-2:]
}
