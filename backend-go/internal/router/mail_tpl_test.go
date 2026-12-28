package router_test

import "testing"

// TestMailTemplates lets staff rewrite the code mail from the console, rejects
// a template without the placeholder, and keeps the shipped default available.
func TestMailTemplates(t *testing.T) {
	e := newEnv(t)
	e.install()

	var tpl struct {
		VerifySubject string `json:"verify_subject"`
		VerifyHTML    string `json:"verify_html"`
		Defaults      struct {
			VerifyHTML string `json:"verify_html"`
		} `json:"defaults"`
	}
	e.decode(e.must("GET", "/api/v1/admin/mail/templates", e.admin, nil, 0), &tpl)
	if tpl.VerifyHTML == "" || tpl.Defaults.VerifyHTML == "" {
		t.Fatalf("defaults missing: %+v", tpl)
	}

	e.decode(e.must("POST", "/api/v1/admin/mail/templates", e.admin, map[string]any{
		"verify_subject": "{{site}} 验证码",
		"verify_html":    "<p>你好，验证码是 <b>{{code}}</b></p>",
	}, 0), &tpl)
	if tpl.VerifySubject != "{{site}} 验证码" || tpl.VerifyHTML != "<p>你好，验证码是 <b>{{code}}</b></p>" {
		t.Fatalf("not saved: %+v", tpl)
	}

	e.must("POST", "/api/v1/admin/mail/templates", e.admin, map[string]any{
		"verify_html": "<p>没有占位符</p>",
	}, 40002)

	// "-" restores the shipped default for that one field.
	e.decode(e.must("POST", "/api/v1/admin/mail/templates", e.admin, map[string]any{
		"verify_html": "-",
	}, 0), &tpl)
	if tpl.VerifyHTML != tpl.Defaults.VerifyHTML {
		t.Fatalf("restore failed: %q", tpl.VerifyHTML)
	}
}
