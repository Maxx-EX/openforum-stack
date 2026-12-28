package service

import "testing"

func TestRenderMail(t *testing.T) {
	out := renderMail("Hi {{username}}, code {{code}} on {{site}}. {{unknown}}",
		map[string]string{"username": "ada", "code": "123456", "site": "OpenForum"})
	want := "Hi ada, code 123456 on OpenForum. {{unknown}}"
	if out != want {
		t.Fatalf("render = %q, want %q", out, want)
	}
}
