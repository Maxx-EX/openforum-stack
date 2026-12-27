package router_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// captchaAnswer reads the pending challenge out of the cache. Tests are allowed
// to do this because they share the process; a client only ever sees the image.
func captchaAnswer(t *testing.T, e *env, id string) string {
	t.Helper()
	raw, ok := e.svc.Cache.Get(context.Background(), "captcha:"+id)
	if !ok {
		t.Fatalf("challenge %s not in cache", id)
	}
	var state map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		t.Fatalf("challenge state: %v", err)
	}
	answer, _ := state["answer_hint"].(string)
	if answer == "" {
		t.Fatalf("challenge state has no answer: %s", raw)
	}
	return answer
}

// solveCaptcha runs the real two-step challenge flow and returns the ticket.
func (e *env) solveCaptcha(kind string) string {
	e.t.Helper()
	var ch struct {
		ChallengeID string `json:"challenge_id"`
		Image       string `json:"image"`
	}
	e.decode(e.must("GET", "/api/v1/captcha?kind="+kind, "", nil, 0), &ch)
	if ch.ChallengeID == "" || !strings.HasPrefix(ch.Image, "data:image/svg+xml;base64,") {
		e.t.Fatalf("challenge = %+v", ch)
	}
	var solved struct {
		Ticket string `json:"ticket"`
	}
	e.decode(e.must("POST", "/api/v1/captcha/solve", "", map[string]any{
		"challenge_id": ch.ChallengeID, "answer": captchaAnswer(e.t, e, ch.ChallengeID),
	}, 0), &solved)
	if solved.Ticket == "" {
		e.t.Fatal("solve returned no ticket")
	}
	return solved.Ticket
}

// TestAuthConfigAndCaptchaGate pins the contract the web client depends on:
// the config endpoint advertises the requirements, and registration refuses to
// proceed without a solved captcha.
func TestAuthConfigAndCaptchaGate(t *testing.T) {
	e := newEnv(t)
	e.install()

	var cfg struct {
		RegistrationEnabled bool   `json:"registration_enabled"`
		CaptchaRequired     bool   `json:"captcha_required"`
		CaptchaKind         string `json:"captcha_kind"`
		MailConfigured      bool   `json:"mail_configured"`
		MailDriver          string `json:"mail_driver"`
		PasswordMinLength   int64  `json:"password_min_length"`
	}
	e.decode(e.must("GET", "/api/v1/auth/config", "", nil, 0), &cfg)
	if !cfg.RegistrationEnabled || !cfg.CaptchaRequired || cfg.CaptchaKind != "glyph" {
		t.Fatalf("config = %+v", cfg)
	}
	if cfg.PasswordMinLength < 8 {
		t.Fatalf("password_min_length = %d", cfg.PasswordMinLength)
	}
	// The test env runs the log mailer: deliverable to the server log only, which
	// is exactly what the UI must warn about.
	if !cfg.MailConfigured || cfg.MailDriver != "log" {
		t.Fatalf("mail driver = %q configured=%v", cfg.MailDriver, cfg.MailConfigured)
	}

	// No ticket: rejected.
	e.must("POST", "/api/v1/auth/register", "", map[string]any{
		"username": "nocap", "email": "nocap@example.com", "password": "Passw0rd!2345", "agree_terms": true,
	}, 40002)

	// Wrong answer: rejected, and no ticket is issued.
	var ch struct {
		ChallengeID string `json:"challenge_id"`
	}
	e.decode(e.must("GET", "/api/v1/captcha?kind=glyph", "", nil, 0), &ch)
	e.must("POST", "/api/v1/captcha/solve", "", map[string]any{
		"challenge_id": ch.ChallengeID, "answer": "ZZZZ",
	}, 40002)

	// Correct answer: registration goes through.
	ticket := e.solveCaptcha("glyph")
	e.must("POST", "/api/v1/auth/register", "", map[string]any{
		"username": "withcap", "email": "withcap@example.com", "password": "Passw0rd!2345",
		"agree_terms": true, "captcha_ticket": ticket,
	}, 0)

	// A ticket is single use.
	e.must("POST", "/api/v1/auth/register", "", map[string]any{
		"username": "reuse", "email": "reuse@example.com", "password": "Passw0rd!2345",
		"agree_terms": true, "captcha_ticket": ticket,
	}, 40002)
}

// TestOrbitCaptcha covers the dial challenge: the notch is cut into the ring
// image and only the server knows its angle, so tolerance and rejection both
// have to hold.
func TestOrbitCaptcha(t *testing.T) {
	e := newEnv(t)
	e.install()

	var ch struct {
		ChallengeID string `json:"challenge_id"`
		Kind        string `json:"kind"`
		Width       int    `json:"width"`
		Height      int    `json:"height"`
		Prompt      string `json:"prompt"`
	}
	e.decode(e.must("GET", "/api/v1/captcha?kind=orbit", "", nil, 0), &ch)
	if ch.Kind != "orbit" || ch.Width != 240 || ch.Height != 240 {
		t.Fatalf("challenge = %+v", ch)
	}
	if ch.Prompt == "" {
		t.Fatal("orbit challenge must describe what to do")
	}
	raw, _ := e.svc.Cache.Get(context.Background(), "captcha:"+ch.ChallengeID)
	var state map[string]interface{}
	_ = json.Unmarshal([]byte(raw), &state)
	target, _ := state["target"].(float64)

	// Far off the notch: rejected.
	e.must("POST", "/api/v1/captcha/solve", "", map[string]any{
		"challenge_id": ch.ChallengeID, "answer": "0",
	}, 40002)

	// A retry is allowed immediately (people mistype), so the same IP can ask
	// for another challenge right away.
	var ch2 struct {
		ChallengeID string `json:"challenge_id"`
	}
	e.decode(e.must("GET", "/api/v1/captcha?kind=orbit", "", nil, 0), &ch2)
	if ch2.ChallengeID == "" || ch2.ChallengeID == ch.ChallengeID {
		t.Fatal("retry must issue a new challenge")
	}
	raw2, _ := e.svc.Cache.Get(context.Background(), "captcha:"+ch2.ChallengeID)
	var state2 map[string]interface{}
	_ = json.Unmarshal([]byte(raw2), &state2)
	target2, _ := state2["target"].(float64)

	// Within tolerance solves.
	var ok struct {
		Ticket string `json:"ticket"`
	}
	e.decode(e.must("POST", "/api/v1/captcha/solve", "", map[string]any{
		"challenge_id": ch2.ChallengeID, "answer": fmt.Sprintf("%.0f", target2+5),
	}, 0), &ok)
	if ok.Ticket == "" {
		t.Fatal("dial within tolerance should solve")
	}
	_ = target
}

// TestEmailCodeRegistration walks the whole sign-up path with an email code:
// request a code, reject a wrong one, then register and read the session.
func TestEmailCodeRegistration(t *testing.T) {
	e := newEnv(t)
	e.install()

	// Make email codes mandatory (mail is not configured, so the service falls
	// back to a development code instead of failing).
	e.must("PUT", "/api/v1/admin/settings", e.admin, map[string]any{
		"key": "registration.email_code", "value": "true",
	}, 0)

	ticket := e.solveCaptcha("glyph")
	var sent struct {
		Sent    bool   `json:"sent"`
		DevCode string `json:"dev_code"`
	}
	e.decode(e.must("POST", "/api/v1/verification/send", "", map[string]any{
		"channel": "email", "target": "newbie@example.com", "purpose": "register",
		"captcha_ticket": ticket,
	}, 0), &sent)
	if !sent.Sent || len(sent.DevCode) != 6 {
		t.Fatalf("send = %+v", sent)
	}

	// Cooldown: a second send inside 60s is refused (after passing the captcha).
	e.must("POST", "/api/v1/verification/send", "", map[string]any{
		"channel": "email", "target": "newbie@example.com", "purpose": "register",
		"captcha_ticket": e.solveCaptcha("glyph"),
	}, 40901)

	// A mandatory code cannot be skipped.
	e.must("POST", "/api/v1/auth/register", "", map[string]any{
		"username": "newbie", "email": "newbie@example.com", "password": "Passw0rd!2345",
		"agree_terms": true, "captcha_ticket": e.solveCaptcha("glyph"),
	}, 40002)

	// Wrong code is rejected and counted.
	e.must("POST", "/api/v1/auth/register", "", map[string]any{
		"username": "newbie", "email": "newbie@example.com", "password": "Passw0rd!2345",
		"agree_terms": true, "code": "000000", "captcha_ticket": e.solveCaptcha("glyph"),
	}, 40002)

	var out struct {
		AccessToken string `json:"access_token"`
		User        struct {
			Username    string `json:"username"`
			Permissions []string
		} `json:"user"`
	}
	e.decode(e.must("POST", "/api/v1/auth/register", "", map[string]any{
		"username": "newbie", "email": "newbie@example.com", "password": "Passw0rd!2345",
		"agree_terms": true, "code": sent.DevCode, "captcha_ticket": e.solveCaptcha("glyph"),
	}, 0), &out)
	if out.User.Username != "newbie" {
		t.Fatalf("registered user = %+v", out.User)
	}

	// The code is burned: it cannot be used twice.
	e.must("POST", "/api/v1/auth/register", "", map[string]any{
		"username": "second", "email": "second@example.com", "password": "Passw0rd!2345",
		"agree_terms": true, "code": sent.DevCode, "captcha_ticket": e.solveCaptcha("glyph"),
	}, 40002)
}

// TestSensitiveSendNeedsTicket keeps the anonymous send endpoint closed without
// a solved challenge.
func TestSensitiveSendNeedsTicket(t *testing.T) {
	e := newEnv(t)
	e.install()

	e.must("POST", "/api/v1/verification/send", "", map[string]any{
		"channel": "email", "target": "x@example.com", "purpose": "reset_password",
	}, 40002)

	e.must("POST", "/api/v1/verification/send", "", map[string]any{
		"channel": "email", "target": "not-an-email", "purpose": "reset_password",
		"captcha_ticket": e.solveCaptcha("glyph"),
	}, 40002)
}
