package router_test

import (
	"strings"
	"testing"
)

// mailPresets is the shape the admin panel renders.
type mailPresets struct {
	Presets []struct {
		Key          string `json:"key"`
		Label        string `json:"label"`
		Driver       string `json:"driver"`
		Host         string `json:"host"`
		Port         int    `json:"port"`
		Encryption   string `json:"encryption"`
		PasswordHint string `json:"password_hint"`
		Note         string `json:"note"`
	} `json:"presets"`
}

// TestMailPresetsMatchReality guards the "one-click" promise: the host, port and
// encryption a preset states must be the ones actually used.
func TestMailPresetsMatchReality(t *testing.T) {
	e := newEnv(t)
	e.install()

	var out mailPresets
	e.decode(e.must("GET", "/api/v1/admin/mail/presets", e.admin, nil, 0), &out)
	if len(out.Presets) < 6 {
		t.Fatalf("only %d presets", len(out.Presets))
	}

	want := map[string]struct {
		host string
		port int
		enc  string
	}{
		"qq":       {"smtp.qq.com", 465, "ssl"},
		"163":      {"smtp.163.com", 465, "ssl"},
		"gmail":    {"smtp.gmail.com", 587, "starttls"},
		"outlook":  {"smtp.office365.com", 587, "starttls"},
		"sendgrid": {"", 0, "none"},
	}
	seen := map[string]bool{}
	for _, p := range out.Presets {
		seen[p.Key] = true
		w, ok := want[p.Key]
		if !ok {
			continue
		}
		if p.Host != w.host || p.Port != w.port || p.Encryption != w.enc {
			t.Fatalf("preset %s = %s:%d %s, want %s:%d %s", p.Key, p.Host, p.Port, p.Encryption, w.host, w.port, w.enc)
		}
	}
	for k := range want {
		if !seen[k] {
			t.Fatalf("missing preset %s", k)
		}
	}

	// The authorization-code requirement must be spelled out for consumer
	// mailboxes: people try their login password otherwise.
	for _, p := range out.Presets {
		if p.Key == "qq" || p.Key == "163" {
			if !strings.Contains(p.PasswordHint, "授权") && !strings.Contains(p.PasswordHint, "密码") {
				t.Fatalf("preset %s does not explain the password field: %q", p.Key, p.PasswordHint)
			}
			if p.Note == "" {
				t.Fatalf("preset %s lacks a note", p.Key)
			}
		}
	}
}

// TestMailConfigureOneShot is the whole feature in one call: save host, port,
// credentials, sender and the email-code requirement, swap the live mailer and
// prove it by sending a test message (log driver here, so no network).
func TestMailConfigureOneShot(t *testing.T) {
	e := newEnv(t)
	e.install()

	// Before: log driver inherited from the test env, no email code required.
	var before struct {
		MailDriver        string `json:"mail_driver"`
		EmailCodeRequired bool   `json:"email_code_required"`
	}
	e.decode(e.must("GET", "/api/v1/auth/config", "", nil, 0), &before)
	if before.EmailCodeRequired {
		t.Fatal("email code should start disabled")
	}

	var res struct {
		Driver     string `json:"driver"`
		Configured bool   `json:"configured"`
		Saved      bool   `json:"saved"`
		Tested     bool   `json:"tested"`
		TestTo     string `json:"test_to"`
		TestErr    string `json:"test_error"`
	}
	e.decode(e.must("POST", "/api/v1/admin/mail/configure", e.admin, map[string]any{
		"provider":     "qq",
		"username":     "no-reply@example.com",
		"password":     "authorization-code",
		"from":         "OpenForum <no-reply@example.com>",
		"require_code": true,
		"test":         true,
		"test_to":      "admin@example.com",
	}, 0), &res)
	if res.Driver != "smtp" || !res.Saved {
		t.Fatalf("configure result = %+v", res)
	}
	// The QQ preset points at a public host: the test send fails in a sandbox,
	// but the settings must still be saved and reported, not rolled back.
	if res.Tested && res.TestTo == "" {
		t.Fatalf("test reported success without a recipient: %+v", res)
	}

	// Persisted settings now drive /auth/config, so the UI starts demanding the
	// code without a restart.
	var after struct {
		MailDriver        string `json:"mail_driver"`
		MailConfigured    bool   `json:"mail_configured"`
		EmailCodeRequired bool   `json:"email_code_required"`
	}
	e.decode(e.must("GET", "/api/v1/auth/config", "", nil, 0), &after)
	if after.MailDriver != "smtp" || !after.MailConfigured {
		t.Fatalf("auth config did not pick up the new mailer: %+v", after)
	}
	if !after.EmailCodeRequired {
		t.Fatalf("require_code did not enable email verification: %+v", after)
	}

	// Registration now refuses to proceed without the code.
	e.must("POST", "/api/v1/auth/register", "", map[string]any{
		"username": "nomail", "email": "nomail@example.com", "password": "Passw0rd!2345",
		"agree_terms": true, "captcha_ticket": e.solveCaptcha("glyph"),
	}, 40002)

	// Switching back to the log driver keeps the instance usable offline and
	// makes the code retrievable again.
	e.must("POST", "/api/v1/admin/mail/configure", e.admin, map[string]any{
		"provider": "log", "username": "dev@localhost", "from": "dev@localhost", "test": true,
	}, 0)
	var sent struct {
		DevCode string `json:"dev_code"`
	}
	e.decode(e.must("POST", "/api/v1/verification/send", "", map[string]any{
		"channel": "email", "target": "someone@example.com", "purpose": "register",
		"captcha_ticket": e.solveCaptcha("glyph"),
	}, 0), &sent)
	if len(sent.DevCode) != 6 {
		t.Fatalf("log driver must still expose dev_code, got %+v", sent)
	}
}

// TestMailConfigureValidation rejects half-filled setups instead of saving a
// mailer that cannot deliver.
func TestMailConfigureValidation(t *testing.T) {
	e := newEnv(t)
	e.install()

	e.must("POST", "/api/v1/admin/mail/configure", e.admin, map[string]any{
		"provider": "does-not-exist",
	}, 40002)

	// SMTP without a host.
	e.must("POST", "/api/v1/admin/mail/configure", e.admin, map[string]any{
		"provider": "custom", "username": "a@b.com", "password": "x",
	}, 40002)

	// SMTP without the authorization code.
	e.must("POST", "/api/v1/admin/mail/configure", e.admin, map[string]any{
		"provider": "qq", "username": "a@b.com", "password": "",
	}, 40002)

	// Username must be a full address so providers accept the login.
	e.must("POST", "/api/v1/admin/mail/configure", e.admin, map[string]any{
		"provider": "custom", "host": "smtp.example.com", "port": 587,
		"username": "no-reply", "password": "x", "from": "no-reply",
	}, 40002)

	// Operators only: a plain member is turned away.
	alice := e.registerUser("mailalice", "mailalice@example.com")
	e.must("POST", "/api/v1/admin/mail/configure", alice, map[string]any{
		"provider": "log",
	}, 40301)
}
