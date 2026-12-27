package router_test

import (
	"strings"
	"testing"
	"time"
)

// TestWordMaskingInPosts is the product contract for the dictionary: Chinese and
// English terms are replaced with asterisks before storage, open-source links are
// left alone, and the original words never come back from the API.
func TestWordMaskingInPosts(t *testing.T) {
	e := newEnv(t)
	e.install()
	alice := e.registerUser("wordalice", "wordalice@example.com")

	body := `<p>这段是傻逼的测试，this is fucking awful，</p><p>参考 https://github.com/foo/shit-filter 和 github.com/bar/fuck-utils</p>`
	var p struct {
		ID          uint64 `json:"id"`
		Title       string `json:"title"`
		ContentHTML string `json:"content_html"`
		ContentText string `json:"content_text"`
		Status      string `json:"status"`
	}
	e.decode(e.must("POST", "/api/v1/posts", alice, map[string]any{
		"title": "评测：傻逼与 fucking 都该打码", "content_html": body, "category_id": 1, "status": "published",
	}, 0), &p)

	if p.Status != "published" {
		t.Fatalf("mild words should publish after masking, status=%s", p.Status)
	}
	for _, bad := range []string{"傻逼", "fucking"} {
		if strings.Contains(p.Title, bad) || strings.Contains(p.ContentText, bad) || strings.Contains(p.ContentHTML, bad) {
			t.Fatalf("%q survived into storage: title=%q text=%q html=%q", bad, p.Title, p.ContentText, p.ContentHTML)
		}
	}
	if !strings.Contains(p.Title, "*") || !strings.Contains(p.ContentHTML, "*") {
		t.Fatalf("no asterisks: title=%q html=%q", p.Title, p.ContentHTML)
	}
	// Repository links must be byte-identical.
	for _, link := range []string{"https://github.com/foo/shit-filter", "github.com/bar/fuck-utils"} {
		if !strings.Contains(p.ContentHTML, link) {
			t.Fatalf("open-source link damaged: %q in %q", link, p.ContentHTML)
		}
	}

	// Obfuscated variants are caught too.
	var p2 struct {
		Title string `json:"title"`
	}
	e.decode(e.must("POST", "/api/v1/posts", alice, map[string]any{
		"title": "这里是 傻 逼 和 F U C K 的写法", "content_html": "<p>正文</p>", "category_id": 1, "status": "published",
	}, 0), &p2)
	if strings.Contains(p2.Title, "逼") || strings.Contains(strings.ToLower(p2.Title), "f u c k") {
		t.Fatalf("obfuscated words not masked: %q", p2.Title)
	}

	// Hard categories are still refused outright.
	_, env := e.do("POST", "/api/v1/posts", alice, map[string]any{
		"title": "出售海洛因", "content_html": "<p>联系我</p>", "category_id": 1, "status": "published",
	})
	if env.Code == 0 {
		t.Fatalf("blocked category accepted: %s", string(env.Data))
	}

	// Custom operator words participate immediately.
	e.must("POST", "/api/v1/admin/sensitive-words", e.admin, map[string]any{
		"word": "custombadword", "level": "replace", "category": "custom",
	}, 0)
	var p3 struct {
		ContentText string `json:"content_text"`
	}
	e.decode(e.must("POST", "/api/v1/posts", alice, map[string]any{
		"title": "custom", "content_html": "<p>a custombadword here</p>", "category_id": 1, "status": "published",
	}, 0), &p3)
	if strings.Contains(p3.ContentText, "custombadword") {
		t.Fatalf("custom word not masked: %q", p3.ContentText)
	}

	var q struct {
		Dictionary map[string]any `json:"dictionary"`
	}
	e.decode(e.must("GET", "/api/v1/admin/moderation", e.admin, nil, 0), &q)
	rules, _ := q.Dictionary["rules"].(float64)
	if rules < 150 {
		t.Fatalf("dictionary too small: %v rules", q.Dictionary["rules"])
	}
}

// TestWordMaskingLatency measures the end-to-end HTTP path for a large post and
// requires it to stay inside the five-second product budget by a wide margin.
func TestWordMaskingLatency(t *testing.T) {
	e := newEnv(t)
	e.install()
	alice := e.registerUser("speedalice", "speedalice@example.com")

	var b strings.Builder
	for b.Len() < 45_000 {
		b.WriteString("<p>正常的社区讨论内容，包含 github.com/openforum/openforum 链接和 fucking 以及 傻逼 这样的词。</p>")
	}
	start := time.Now()
	var p struct {
		ID uint64 `json:"id"`
	}
	e.decode(e.must("POST", "/api/v1/posts", alice, map[string]any{
		"title": "大文章打码速度", "content_html": b.String(), "category_id": 1, "status": "published",
	}, 0), &p)
	elapsed := time.Since(start)
	if elapsed > 5*time.Second {
		t.Fatalf("masking a 45k post took %v", elapsed)
	}
	t.Logf("45k post masked end-to-end in %v", elapsed.Round(time.Millisecond))
}
