package router_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"testing"
)

// makeIDNumber builds a checksum-valid 18 digit number so the tests exercise the
// real validator instead of a hard-coded fixture.
func makeIDNumber(region string, year, month, day int, seq int) string {
	body := fmt.Sprintf("%s%04d%02d%02d%03d", region, year, month, day, seq)
	sum := 0
	weights := []int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}
	check := "10X98765432"
	for i := 0; i < 17; i++ {
		sum += int(body[i]-'0') * weights[i]
	}
	return body + string(check[sum%11])
}

// TestCertificationCatalogue pins the size and shape of the verification
// catalogue: at least 20 products, four categories, every entry with a badge.
func TestCertificationCatalogue(t *testing.T) {
	e := newEnv(t)
	e.install()

	var cat struct {
		Types []struct {
			Code     string   `json:"code"`
			Name     string   `json:"name"`
			Category string   `json:"category"`
			Requires []string `json:"requires"`
			Realname bool     `json:"realname"`
		} `json:"types"`
		Categories       []struct{ Code string } `json:"categories"`
		Count            int                     `json:"count"`
		RealnameProvider string                  `json:"realname_provider"`
	}
	e.decode(e.must("GET", "/api/v1/certification/types", "", nil, 0), &cat)

	if cat.Count < 20 || len(cat.Types) < 20 {
		t.Fatalf("catalogue too small: count=%d types=%d", cat.Count, len(cat.Types))
	}
	if len(cat.Categories) != 4 {
		t.Fatalf("want 4 categories, got %d", len(cat.Categories))
	}
	seen := map[string]bool{}
	var personal, org, platform, professional int
	for _, ct := range cat.Types {
		if seen[ct.Code] {
			t.Fatalf("duplicate code %s", ct.Code)
		}
		seen[ct.Code] = true
		if ct.Name == "" {
			t.Fatalf("type %s has no name", ct.Code)
		}
		switch ct.Category {
		case "personal":
			personal++
		case "organization":
			org++
		case "platform":
			platform++
		case "professional":
			professional++
		default:
			t.Fatalf("type %s has unknown category %q", ct.Code, ct.Category)
		}
	}
	if personal < 4 || org < 6 || platform < 5 || professional < 5 {
		t.Fatalf("category coverage too thin: %d/%d/%d/%d", personal, org, platform, professional)
	}
	for _, required := range []string{"real_name", "official", "enterprise", "media", "doctor", "lawyer", "developer"} {
		if !seen[required] {
			t.Fatalf("catalogue missing required type %q", required)
		}
	}
	if cat.RealnameProvider != "local" {
		t.Fatalf("default real-name provider = %q, want local", cat.RealnameProvider)
	}
}

// TestCertificationFlowRealName walks the identity path: bad id rejected, valid
// id accepted with masking, duplicate refused, staff approval grants the type.
func TestCertificationFlowRealName(t *testing.T) {
	e := newEnv(t)
	e.install()
	alice := e.registerUser("certalice", "certalice@example.com")

	// A wrong checksum must be refused before it ever reaches a reviewer.
	e.must("POST", "/api/v1/certification", alice, map[string]any{
		"type": "real_name", "real_name": "张三", "id_number": "510101199001011234", "consent": true,
	}, 40002)

	id := makeIDNumber("510101", 1990, 1, 1, 123)
	var created struct {
		ID             uint64 `json:"id"`
		RealNameMasked string `json:"real_name_masked"`
		IDMasked       string `json:"id_masked"`
		RealNameMethod string `json:"realname_method"`
		RealName       string `json:"real_name"`
		IDNumberEnc    string `json:"id_number_enc"`
	}
	e.decode(e.must("POST", "/api/v1/certification", alice, map[string]any{
		"type": "real_name", "real_name": "张三", "id_number": id, "consent": true,
	}, 0), &created)
	if created.ID == 0 {
		t.Fatal("no request id")
	}
	if created.RealNameMasked != "张*" {
		t.Fatalf("masked name = %q", created.RealNameMasked)
	}
	if created.IDMasked != id[:4]+"**********"+id[14:] {
		t.Fatalf("masked id = %q for %q", created.IDMasked, id)
	}
	if created.RealNameMethod != "local" {
		t.Fatalf("realname method = %q", created.RealNameMethod)
	}
	// The plaintext identity must never be serialised.
	if created.RealName != "" || created.IDNumberEnc != "" {
		t.Fatalf("plaintext identity leaked in response: %+v", created)
	}

	// Same type twice is a conflict, not a second pending row.
	e.must("POST", "/api/v1/certification", alice, map[string]any{
		"type": "real_name", "real_name": "张三", "id_number": id, "consent": true,
	}, 40901)

	var mine []struct {
		TypeName string `json:"type_name"`
		Request  struct {
			ID     uint64 `json:"id"`
			Status string `json:"status"`
		} `json:"request"`
		Realname struct {
			Matched bool   `json:"matched"`
			ID      string `json:"id"`
		} `json:"realname"`
	}
	e.decode(e.must("GET", "/api/v1/certification", alice, nil, 0), &mine)
	if len(mine) != 1 || mine[0].TypeName != "实名认证" {
		t.Fatalf("my certifications = %+v", mine)
	}
	if !mine[0].Realname.Matched || mine[0].Realname.ID != created.IDMasked {
		t.Fatalf("realname verdict not surfaced: %+v", mine[0].Realname)
	}

	// Staff approves; the profile picks up the verified type.
	e.must("POST", fmt.Sprintf("/api/v1/admin/certifications/%d", created.ID), e.admin,
		map[string]any{"approve": true, "note": "ok"}, 0)

	var me struct {
		VerifiedType string `json:"verified_type"`
	}
	e.decode(e.must("GET", "/api/v1/me", alice, nil, 0), &me)
	if me.VerifiedType != "real_name" {
		t.Fatalf("verified_type = %q, want real_name", me.VerifiedType)
	}

	// A second application for an approved type is refused.
	e.must("POST", "/api/v1/certification", alice, map[string]any{
		"type": "real_name", "real_name": "张三", "id_number": id, "consent": true,
	}, 40901)
}

// TestCertificationOrgRequirements checks the declarative requirement engine.
func TestCertificationOrgRequirements(t *testing.T) {
	e := newEnv(t)
	e.install()
	bob := e.registerUser("certbob", "certbob@example.com")

	// Enterprise needs a licence number and contact details.
	e.must("POST", "/api/v1/certification", bob, map[string]any{
		"type": "enterprise", "org_name": "示例科技有限公司",
	}, 40002)

	e.must("POST", "/api/v1/certification", bob, map[string]any{
		"type": "enterprise", "org_name": "示例科技有限公司",
		"contact": "hr@example.com", "extra": map[string]string{"license_no": "91110000MA00XXXX0X"},
	}, 0)

	// Unknown codes are rejected instead of creating an unbounded enum.
	e.must("POST", "/api/v1/certification", bob, map[string]any{
		"type": "made_up_type", "org_name": "示例",
	}, 40002)
}

// TestPinCommentRequiresPostAuthor is the regression test for a real IDOR we
// found during the audit: any member could pin their own comment on a stranger's
// post.
func TestPinCommentRequiresPostAuthor(t *testing.T) {
	e := newEnv(t)
	e.install()
	owner := e.registerUser("pinowner", "pinowner@example.com")
	intruder := e.registerUser("pinintruder", "pinintruder@example.com")

	var post struct {
		ID uint64 `json:"id"`
	}
	e.decode(e.must("POST", "/api/v1/posts", owner, map[string]any{
		"title": "Pin me", "content_html": "<p>body</p>", "status": "published",
	}, 0), &post)

	var comment struct {
		ID uint64 `json:"id"`
	}
	e.decode(e.must("POST", fmt.Sprintf("/api/v1/posts/%d/comments", post.ID), intruder, map[string]any{
		"content": "please pin me",
	}, 0), &comment)

	e.must("POST", fmt.Sprintf("/api/v1/comments/%d/pin", comment.ID), intruder, nil, 40301)
	e.must("POST", fmt.Sprintf("/api/v1/comments/%d/pin?value=true", comment.ID), owner, nil, 0)
	// Moderators keep the ability to curate any thread.
	e.must("POST", fmt.Sprintf("/api/v1/comments/%d/pin?value=false", comment.ID), e.admin, nil, 0)
}

// uploadFile posts a multipart body with an explicit filename and content type.
func (e *env) uploadFile(token, path, filename, contentType string, payload []byte) (*httptest.ResponseRecorder, envelope) {
	e.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	h := make(map[string][]string)
	h["Content-Disposition"] = []string{fmt.Sprintf(`form-data; name="file"; filename="%s"`, filename)}
	h["Content-Type"] = []string{contentType}
	part, err := w.CreatePart(h)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := part.Write(payload); err != nil {
		e.t.Fatal(err)
	}
	_ = w.WriteField("kind", "image")
	w.Close()

	req := httptest.NewRequest("POST", path, &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("User-Agent", "openforum-test")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.engine.ServeHTTP(rec, req)
	var env envelope
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	return rec, env
}

// TestUploadRejectsDisguisedPayload proves the magic-byte check: an HTML body
// renamed to .jpg with an image Content-Type must not be stored.
func TestUploadRejectsDisguisedPayload(t *testing.T) {
	e := newEnv(t)
	e.install()
	alice := e.registerUser("uploadalice", "uploadalice@example.com")

	rec, env := e.uploadFile(alice, "/api/v1/media", "avatar.jpg", "image/jpeg",
		[]byte("<html><script>alert(1)</script></html>"))
	if env.Code != 40002 {
		t.Fatalf("disguised html: want 40002, got %d body=%s", env.Code, rec.Body.String())
	}

	// A real PNG header passes and is stored with a sniffed extension.
	png := append([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, make([]byte, 64)...)
	// The filename claims .exe; only the sniffed bytes decide how it is stored.
	rec, env = e.uploadFile(alice, "/api/v1/media", "avatar.exe", "image/png", png)
	if env.Code != 0 {
		t.Fatalf("real png: want 0, got %d body=%s", env.Code, rec.Body.String())
	}
	var out struct {
		Key  string `json:"key"`
		Mime string `json:"mime"`
	}
	e.decode(env, &out)
	if out.Mime != "image/png" {
		t.Fatalf("sniffed mime = %q", out.Mime)
	}
	if len(out.Key) < 4 || out.Key[len(out.Key)-4:] != ".png" {
		t.Fatalf("stored key must use the sniffed extension, got %q", out.Key)
	}
}

// TestLoginForcesCaptchaAfterFailures locks the anti-stuffing gate: five bad
// passwords force a captcha before the correct password is even considered.
func TestLoginForcesCaptchaAfterFailures(t *testing.T) {
	e := newEnv(t)
	e.install()
	e.registerUser("lockbob", "lockbob@example.com")

	for i := 0; i < 5; i++ {
		e.must("POST", "/api/v1/auth/login", "", map[string]any{
			"identifier": "lockbob", "password": "wrong-password",
		}, 40301)
	}
	_, env := e.do("POST", "/api/v1/auth/login", "", map[string]any{
		"identifier": "lockbob", "password": "Passw0rd!2345",
	})
	if env.Code != 40003 {
		t.Fatalf("want captcha_required 40003, got %d (%s)", env.Code, env.Message)
	}
	ticket := e.solveCaptcha("glyph")
	e.must("POST", "/api/v1/auth/login", "", map[string]any{
		"identifier": "lockbob", "password": "Passw0rd!2345", "captcha_ticket": ticket,
	}, 0)
}

// TestAdminSecretsAreMasked makes sure the panel never renders raw secrets or
// full addresses by default.
func TestAdminSecretsAreMasked(t *testing.T) {
	e := newEnv(t)
	e.install()
	e.must("PUT", "/api/v1/admin/settings", e.admin, map[string]any{
		"key": "mail.password", "value": "super-secret-authorisation-code",
	}, 0)

	var settings []struct {
		Key        string `json:"key"`
		Value      string `json:"value"`
		Secret     bool   `json:"secret"`
		Configured bool   `json:"configured"`
	}
	e.decode(e.must("GET", "/api/v1/admin/settings", e.admin, nil, 0), &settings)
	for _, s := range settings {
		if s.Key == "mail.password" {
			if !s.Secret || s.Value == "super-secret-authorisation-code" {
				t.Fatalf("mail.password leaked: %+v", s)
			}
			if !s.Configured {
				t.Fatal("secret should still advertise that it is configured")
			}
		}
	}

	var users struct {
		Items []struct {
			Username string `json:"username"`
			Email    string `json:"email"`
		} `json:"items"`
	}
	e.decode(e.must("GET", "/api/v1/admin/users", e.admin, nil, 0), &users)
	for _, u := range users.Items {
		if u.Email != "" && !contains(u.Email, "***") {
			t.Fatalf("admin user list leaked a full address: %s", u.Email)
		}
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && bytes.Contains([]byte(s), []byte(sub))
}
