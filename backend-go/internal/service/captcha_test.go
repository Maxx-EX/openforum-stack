package service

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestStyleForDifficulty(t *testing.T) {
	easy := styleFor("easy")
	med := styleFor("medium")
	hard := styleFor("hard")
	if !(easy.rot < med.rot && med.rot < hard.rot) {
		t.Fatalf("rotation should grow with difficulty: %d %d %d", easy.rot, med.rot, hard.rot)
	}
	if !(easy.dust < med.dust && med.dust < hard.dust) {
		t.Fatalf("dust should grow: %d %d %d", easy.dust, med.dust, hard.dust)
	}
	if med.textSize < 36 {
		t.Fatalf("medium text too small to read at a glance: %d", med.textSize)
	}
	if styleFor("nonsense").rot != med.rot {
		t.Fatal("unknown difficulty must fall back to medium")
	}
}

// Medium must stay readable: limited rotation, limited skew and a glyph big
// enough for a 200x68 tile.
func TestGlyphSVGMediumIsLegible(t *testing.T) {
	svg := glyphGlassSVG("H7KQ", 42, styleFor("medium"))
	if !strings.Contains(svg, `font-size="38"`) {
		t.Fatal("medium glyph size not applied")
	}
	// Medium must stay glance-readable: no big rotation, no heavy skew.
	for _, bad := range []string{`rotate(5 `, `rotate(-5 `, `rotate(8 `, `skewX(3)`, `skewX(-3)`} {
		if strings.Contains(svg, bad) {
			t.Fatalf("medium style too distorted: %s", bad)
		}
	}
	// Characters are centred in their pane, otherwise they drift apart.
	if strings.Count(svg, `text-anchor="middle"`) != 8 {
		t.Fatalf("glyphs not centred: %d anchors", strings.Count(svg, `text-anchor="middle"`))
	}
	// More interference than before: six wavy curves plus scratches, and every
	// glyph carries a horizontal/vertical stretch factor.
	if n := strings.Count(svg, `<path d="M-4 `); n < 6 {
		t.Fatalf("medium should draw at least 6 wavy lines, got %d", n)
	}
	if !strings.Contains(svg, "scale(") {
		t.Fatal("medium should stretch glyphs horizontally")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(svgDataURI(svg), "data:image/svg+xml;base64,"))
	if err != nil || !strings.Contains(string(raw), "H") {
		t.Fatalf("svg data uri round trip failed: %v", err)
	}
}
