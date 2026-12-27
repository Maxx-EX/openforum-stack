// Package moderation holds the text filter that every post, comment, chat
// message and profile field passes through.
//
// The filter is deliberately boring and fast: one Aho-Corasick pass over the
// normalised text, so a 50k-character post is scanned in a few milliseconds and
// never costs a network round trip. It supports three outcomes per rule:
//
//	replace – the match is overwritten with asterisks and the text publishes
//	review  – the match is overwritten AND the content waits for a human
//	block   – the content is refused outright
//
// Two things make it survive real users. First, normalisation folds case,
// full-width characters, zero-width characters and inserted separators, so
// "S H I T", "ｓｈｉｔ" and "傻 逼" all match. Second, matches that fall inside a
// link to an open-source host (github.com, gitee.com, gitlab.com …) are ignored:
// naming or linking a repository must never be punished because a path happens
// to contain a rude word.
package moderation

import (
	_ "embed"
	"regexp"
	"strings"
	"unicode"
)

//go:embed words_zh.txt
var builtinZh string

//go:embed words_en.txt
var builtinEn string

// Levels understood by the engine.
const (
	LevelReplace = "replace"
	LevelReview  = "review"
	LevelBlock   = "block"
)

// Rule is one dictionary entry.
type Rule struct {
	Word     string
	Level    string
	Category string
}

// Hit is one match found in the scanned text. Start/End are rune offsets into
// the original string, so callers can mask without re-encoding.
type Hit struct {
	Word     string
	Level    string
	Category string
	Start    int
	End      int
}

// Filter is an immutable matcher. Build one per rule set and reuse it.
type Filter struct {
	rules []Rule
	root  *node
	// codeHosts are matched case-insensitively anywhere in the text; a hit
	// inside their URL token is dropped.
	codeHosts []string
}

type node struct {
	next map[rune]*node
	fail *node
	out  []int
}

// BuiltinRules parses the embedded Chinese and English lists. Lines starting
// with '#' are comments; the format is word|level|category.
func BuiltinRules() []Rule {
	out := make([]Rule, 0, 200)
	for _, block := range []string{builtinZh, builtinEn} {
		for _, line := range strings.Split(block, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.Split(line, "|")
			if len(parts) < 2 {
				continue
			}
			w := strings.TrimSpace(parts[0])
			lv := strings.TrimSpace(parts[1])
			cat := ""
			if len(parts) > 2 {
				cat = strings.TrimSpace(parts[2])
			}
			if w == "" {
				continue
			}
			if lv != LevelBlock && lv != LevelReview {
				lv = LevelReplace
			}
			out = append(out, Rule{Word: w, Level: lv, Category: cat})
		}
	}
	return out
}

// codeHostSuffixes are open-source / package-registry hosts whose URLs are
// exempt from masking.
var codeHostSuffixes = []string{
	"github.com", "githubusercontent.com", "gitlab.com", "gitee.com", "bitbucket.org",
	"codeberg.org", "sourceforge.net", "sr.ht", "savannah.gnu.org", "kernel.org",
	"npmjs.com", "pypi.org", "crates.io", "rubygems.org", "packagist.org",
	"maven.apache.org", "go.dev", "golang.org", "rust-lang.org", "python.org",
	"nodejs.org", "gnu.org", "apache.org", "opensource.org", "docker.com", "hub.docker.com",
	"raw.githubusercontent.com", "cdn.jsdelivr.net", "unpkg.com",
}

// NewFilter compiles a rule set. Duplicate words keep the first rule, so the
// caller can put operator rules before the built-ins to override them.
func NewFilter(rules []Rule) *Filter {
	f := &Filter{rules: make([]Rule, 0, len(rules)), codeHosts: codeHostSuffixes}
	seen := map[string]bool{}
	f.root = &node{next: map[rune]*node{}}
	for _, r := range rules {
		w := normalizeWord(r.Word)
		if w == "" || seen[w] {
			continue
		}
		seen[w] = true
		idx := len(f.rules)
		f.rules = append(f.rules, r)
		cur := f.root
		for _, ch := range w {
			nxt := cur.next[ch]
			if nxt == nil {
				nxt = &node{next: map[rune]*node{}}
				cur.next[ch] = nxt
			}
			cur = nxt
		}
		cur.out = append(cur.out, idx)
	}
	// Breadth-first fail-link construction: the classic linear-time AC build.
	queue := make([]*node, 0, 256)
	for _, child := range f.root.next {
		child.fail = f.root
		queue = append(queue, child)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for ch, child := range cur.next {
			fail := cur.fail
			for fail != nil && fail.next[ch] == nil {
				fail = fail.fail
			}
			if fail != nil && fail.next[ch] != nil && fail.next[ch] != child {
				child.fail = fail.next[ch]
			} else {
				child.fail = f.root
			}
			child.out = append(child.out, child.fail.out...)
			queue = append(queue, child)
		}
	}
	return f
}

// RuleCount reports how many distinct rules are compiled.
func (f *Filter) RuleCount() int { return len(f.rules) }

// Scan walks the text and returns the masked copy plus the matches that were
// not exempted. The input is never modified.
func (f *Filter) Scan(text string) (string, []Hit) {
	if f == nil || len(f.rules) == 0 || text == "" {
		return text, nil
	}
	orig := []rune(text)
	norm := make([]rune, 0, len(orig))
	// idx[i] is the index in orig of the i-th normalised rune.
	idx := make([]int, 0, len(orig))
	for i, r := range orig {
		n, keep := foldRune(r)
		if !keep {
			continue
		}
		norm = append(norm, n)
		idx = append(idx, i)
	}
	hits := f.walk(norm, idx)
	// A second pass on the compacted form catches "傻 逼", "s-h-i-t" and
	// "傻*逼" style insertions. Compacted matches are mapped back through the
	// same index table.
	comp := make([]rune, 0, len(norm))
	cidx := make([]int, 0, len(norm))
	for i, r := range norm {
		if isSeparator(r) {
			continue
		}
		comp = append(comp, r)
		cidx = append(cidx, idx[i])
	}
	if len(comp) != len(norm) {
		hits = append(hits, f.walkCompacted(comp, cidx, orig)...)
	}
	hits = f.filterProtected(text, orig, hits)
	if len(hits) == 0 {
		return text, nil
	}
	masked := make([]rune, len(orig))
	copy(masked, orig)
	for _, h := range hits {
		for i := h.Start; i < h.End && i < len(masked); i++ {
			masked[i] = '*'
		}
	}
	return string(masked), hits
}

// Severity collapses several hits into the strongest action required.
func Severity(hits []Hit) string {
	level := ""
	for _, h := range hits {
		switch h.Level {
		case LevelBlock:
			return LevelBlock
		case LevelReview:
			level = LevelReview
		default:
			if level == "" {
				level = LevelReplace
			}
		}
	}
	return level
}

func (f *Filter) walk(norm []rune, idx []int) []Hit {
	hits := make([]Hit, 0, 4)
	cur := f.root
	for i, r := range norm {
		for cur != f.root && cur.next[r] == nil {
			cur = cur.fail
		}
		if nxt := cur.next[r]; nxt != nil {
			cur = nxt
		} else {
			cur = f.root
		}
		for _, ri := range cur.out {
			rule := f.rules[ri]
			l := len([]rune(normalizeWord(rule.Word)))
			if l == 0 || i-l+1 < 0 {
				continue
			}
			hits = append(hits, Hit{Word: rule.Word, Level: rule.Level, Category: rule.Category,
				Start: idx[i-l+1], End: idx[i] + 1})
		}
	}
	return hits
}

// walkCompacted reports matches whose characters were separated by punctuation
// or whitespace in the original text. The width of the original span is used as
// the masking range.
func (f *Filter) walkCompacted(comp []rune, cidx []int, orig []rune) []Hit {
	var hits []Hit
	cur := f.root
	for i, r := range comp {
		for cur != f.root && cur.next[r] == nil {
			cur = cur.fail
		}
		if nxt := cur.next[r]; nxt != nil {
			cur = nxt
		} else {
			cur = f.root
		}
		for _, ri := range cur.out {
			rule := f.rules[ri]
			l := len([]rune(normalizeWord(rule.Word)))
			if l == 0 || i-l+1 < 0 {
				continue
			}
			start := cidx[i-l+1]
			end := cidx[i] + 1
			// Only accept spans that actually contained separators, otherwise
			// the direct pass already reported them.
			if end-start <= l {
				continue
			}
			// Refuse spans that swallowed sentence punctuation: "好。傻" must
			// not become "好。傻" → match across a full stop boundary is noise.
			ownRunes := 0
			for j := start; j < end && j < len(orig); j++ {
				if !isSeparator(foldKeep(orig[j])) {
					ownRunes++
				}
			}
			if ownRunes != l {
				continue
			}
			hits = append(hits, Hit{Word: rule.Word, Level: rule.Level, Category: rule.Category,
				Start: start, End: end})
		}
	}
	return hits
}

var urlRe = regexp.MustCompile(`(?i)(?:https?://|www\.)[^\s<>"'（）【】\[\]，。；！？]+`)

// filterProtected drops hits inside open-source links, inline code and plain
// URLs that point at one of the code hosts.
func (f *Filter) filterProtected(text string, orig []rune, hits []Hit) []Hit {
	if len(hits) == 0 {
		return hits
	}
	protected := make([][2]int, 0, 8)
	// One pass gives us byte→rune offsets for every URL range below.
	byteToRune := make(map[int]int, len(text))
	ri := 0
	for bi := range text {
		byteToRune[bi] = ri
		ri++
	}
	if loc := urlRe.FindAllStringIndex(text, -1); len(loc) > 0 {
		for _, m := range loc {
			start, ok := byteToRune[m[0]]
			if !ok {
				continue
			}
			end := ri
			if v, ok := byteToRune[m[1]]; ok {
				end = v
			}
			low := strings.ToLower(text[m[0]:m[1]])
			for _, host := range f.codeHosts {
				if strings.Contains(low, host) {
					protected = append(protected, [2]int{start, end})
					break
				}
			}
		}
	}
	// Bare host mentions without a scheme, e.g. "github.com/user/repo".
	lowerText := strings.ToLower(text)
	for _, host := range f.codeHosts {
		for off := 0; ; {
			p := strings.Index(lowerText[off:], host)
			if p < 0 {
				break
			}
			abs := off + p
			start := abs
			for start > 0 && !isURLBoundary(text[start-1]) {
				start--
			}
			end := abs + len(host)
			for end < len(text) && !isURLBoundary(text[end]) {
				end++
			}
			s, ok1 := byteToRune[start]
			e, ok2 := byteToRune[end]
			if ok1 && ok2 {
				protected = append(protected, [2]int{s, e})
			}
			off = abs + len(host)
		}
	}
	// Inline code spans `...`
	for i := 0; i < len(orig); i++ {
		if orig[i] == '`' {
			for j := i + 1; j < len(orig); j++ {
				if orig[j] == '`' {
					protected = append(protected, [2]int{i, j + 1})
					i = j
					break
				}
			}
		}
	}
	if len(protected) == 0 {
		return dedupeHits(hits)
	}
	out := hits[:0]
	for _, h := range hits {
		keep := true
		for _, p := range protected {
			if h.Start >= p[0] && h.End <= p[1] {
				keep = false
				break
			}
		}
		if keep {
			out = append(out, h)
		}
	}
	return dedupeHits(out)
}

func dedupeHits(hits []Hit) []Hit {
	seen := map[[2]int]bool{}
	out := hits[:0]
	for _, h := range hits {
		k := [2]int{h.Start, h.End}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, h)
	}
	return out
}

func isURLBoundary(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '"', '\'', '<', '>', '(', ')', ',':
		return true
	}
	// Any byte with the high bit set starts (or continues) a multi-byte rune.
	// Treating it as a boundary keeps the scan from swallowing Chinese
	// punctuation that follows a link.
	return b >= 0x80
}

func foldKeep(r rune) rune {
	n, _ := foldRune(r)
	return n
}

// foldRune normalises one rune: lower case ASCII, full-width → half-width,
// zero-width characters dropped.
func foldRune(r rune) (rune, bool) {
	switch {
	case r >= 0xFF01 && r <= 0xFF5E:
		r = r - 0xFF01 + 0x21
	case r == 0x3000:
		return ' ', true
	case r >= 0x200B && r <= 0x200F, r == 0x2060, r == 0xFEFF:
		return 0, false
	}
	if r >= 'A' && r <= 'Z' {
		r = r - 'A' + 'a'
	}
	return r, true
}

func normalizeWord(w string) string {
	out := make([]rune, 0, len(w))
	for _, r := range w {
		n, keep := foldRune(r)
		if !keep || isSeparator(n) {
			continue
		}
		out = append(out, n)
	}
	return string(out)
}

func isSeparator(r rune) bool {
	if r == 0 {
		return true
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return false
	}
	return true
}
