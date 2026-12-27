package moderation

import (
	"strings"
	"testing"
	"time"
)

func runeIndex(hay, needle []rune) int {
	for i := 0; i+len(needle) <= len(hay); i++ {
		match := true
		for j := range needle {
			if hay[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func mustFilter(t *testing.T) *Filter {
	t.Helper()
	return NewFilter(BuiltinRules())
}

// TestMaskChineseAndEnglish is the core contract: both languages are detected
// and replaced with asterisks, and the original word is gone.
func TestMaskChineseAndEnglish(t *testing.T) {
	f := mustFilter(t)
	cases := []struct{ in, hit string }{
		{"你这个人真是傻逼", "傻逼"},
		{"this is fucking awful", "fucking"},
		{"卖淫嫖娼都是违法的", "卖淫"},
		{"buy cocaine here", "cocaine"},
		{"赌博吗，六合彩走起", "六合彩"},
	}
	for _, c := range cases {
		out, hits := f.Scan(c.in)
		if len(hits) == 0 {
			t.Fatalf("no hit for %q", c.in)
		}
		if strings.Contains(out, c.hit) {
			t.Fatalf("word %q survived masking: %q", c.hit, out)
		}
		if !strings.Contains(out, "*") {
			t.Fatalf("no asterisks in %q", out)
		}
		// Rune count is preserved so surrounding formatting never shifts.
		if len([]rune(out)) != len([]rune(c.in)) {
			t.Fatalf("masking changed length: %q → %q", c.in, out)
		}
		// The clean parts stay readable.
		runeIn := []rune(c.in)
		runeHit := []rune(c.hit)
		if i := runeIndex(runeIn, runeHit); i > 0 && !strings.HasPrefix(out, string(runeIn[:i])) {
			t.Fatalf("clean prefix lost: %q", out)
		}
	}
}

// TestObfuscatedVariants covers the usual evasions.
func TestObfuscatedVariants(t *testing.T) {
	f := mustFilter(t)
	for _, in := range []string{
		"傻 逼",
		"傻*逼",
		"傻-逼",
		"傻　逼",      // ideographic space
		"傻\u200b逼", // zero-width space
		"ｓｈｉｔ",     // full width
		"S H I T",
		"s.h.i.t.",
		"ＦＵＣＫ",
	} {
		out, hits := f.Scan(in)
		if len(hits) == 0 {
			t.Fatalf("evasion not detected: %q", in)
		}
		if strings.Contains(strings.ToLower(out), "shit") || strings.Contains(out, "逼") {
			t.Fatalf("evasion survived: %q → %q", in, out)
		}
	}
}

// TestOpenSourceLinksAreExempt: a repository URL must survive even when the path
// or the surrounding sentence contains a banned word.
func TestOpenSourceLinksAreExempt(t *testing.T) {
	f := mustFilter(t)
	texts := []string{
		"参考实现：https://github.com/foo/shit-filter 这个项目很好",
		"克隆 https://gitee.com/bar/fuck-utils 即可",
		"npm 包 https://www.npmjs.com/package/bitch-cli",
		"代码在 github.com/team/porn-detector 上开源",
		"`fuckingSnippet()` 是示例",
	}
	for _, in := range texts {
		out, hits := f.Scan(in)
		if len(hits) != 0 {
			t.Fatalf("link/text %q was flagged: %+v", in, hits)
		}
		if out != in {
			t.Fatalf("exempt text changed: %q → %q", in, out)
		}
	}

	// The same word outside the link is still masked.
	out, hits := f.Scan("https://github.com/foo/shit-filter 但这段话里 shit 还是脏话")
	if len(hits) == 0 || !strings.Contains(out, "*") {
		t.Fatalf("word outside link not masked: %q", out)
	}
	if !strings.Contains(out, "github.com/foo/shit-filter") {
		t.Fatalf("link was damaged: %q", out)
	}
}

// TestSeverity pins the aggregation order.
func TestSeverity(t *testing.T) {
	if got := Severity([]Hit{{Level: LevelReplace}, {Level: LevelReview}}); got != LevelReview {
		t.Fatalf("severity = %q", got)
	}
	if got := Severity([]Hit{{Level: LevelReplace}, {Level: LevelBlock}}); got != LevelBlock {
		t.Fatalf("severity = %q", got)
	}
	if got := Severity(nil); got != "" {
		t.Fatalf("empty severity = %q", got)
	}
}

// TestScanLatency assimilates a 50k-character post stuffed with terms: the whole
// scan must finish well inside the five-second budget the product promises.
func TestScanLatency(t *testing.T) {
	f := mustFilter(t)
	var b strings.Builder
	for b.Len() < 50_000 {
		b.WriteString("这是一段正常的社区讨论内容，包含代码片段 github.com/openforum/openforum 和链接。")
		b.WriteString("以及 fucking 这种英文脏话，还有 傻逼 这类中文脏话。")
	}
	text := b.String()
	start := time.Now()
	out, hits := f.Scan(text)
	elapsed := time.Since(start)
	if elapsed > 2*time.Second {
		t.Fatalf("scan took %v for %d bytes", elapsed, len(text))
	}
	if len(hits) == 0 {
		t.Fatal("no hits in a text full of banned words")
	}
	if !strings.Contains(out, "*") {
		t.Fatal("nothing masked")
	}
	t.Logf("scanned %d bytes with %d rules in %v, %d hits", len(text), f.RuleCount(), elapsed.Round(time.Microsecond), len(hits))
}

func BenchmarkScan(b *testing.B) {
	f := NewFilter(BuiltinRules())
	text := strings.Repeat("正常的社区讨论内容 with some fucking words and 傻逼 phrases. ", 500)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f.Scan(text)
	}
}
