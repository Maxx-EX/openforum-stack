package watermark

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func samplePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func solidPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 70, G: 90, B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestApplyMarksBottomRight(t *testing.T) {
	if !FontAvailable() {
		t.Fatal("no font available; embedded fallback should always load")
	}
	raw := samplePNG(t, 640, 480)
	out, mime, err := Apply(raw, "image/png", "© Alice")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if mime != "image/png" {
		t.Fatalf("mime changed: %s", mime)
	}
	if bytes.Equal(out, raw) {
		t.Fatal("image unchanged, watermark not drawn")
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if img.Bounds().Dx() != 640 || img.Bounds().Dy() != 480 {
		t.Fatalf("dimensions changed: %v", img.Bounds())
	}
	// The plate darkens the bottom-right corner; the top-left stays intact.
	if !sameColour(img.At(5, 5), color.RGBA{5, 5, 128, 255}) {
		t.Fatalf("top-left pixel was modified")
	}
	bottom := img.At(620, 460)
	r, g, b, _ := bottom.RGBA()
	// The original pixel there is (108, 204, 128); the translucent plate pulls
	// every channel down, and the white glyphs sit inside that plate.
	if uint8(r>>8) >= 108 {
		t.Fatalf("bottom-right plate missing: %v", bottom)
	}
	_ = g
	_ = b
}

func TestApplySkipsUnsupportedAndSmall(t *testing.T) {
	raw := samplePNG(t, 640, 480)
	if out, _, _ := Apply(raw, "image/gif", "© Alice"); !bytes.Equal(out, raw) {
		t.Fatal("gif should pass through untouched")
	}
	if out, _, _ := Apply(raw, "image/png", ""); !bytes.Equal(out, raw) {
		t.Fatal("empty text should pass through untouched")
	}
	tiny := samplePNG(t, 32, 32)
	if out, _, _ := Apply(tiny, "image/png", "© Alice"); !bytes.Equal(out, tiny) {
		t.Fatal("tiny image should pass through untouched")
	}
}

func TestRenderable(t *testing.T) {
	if !Renderable("© Alice") {
		t.Fatal("latin text should be renderable with the embedded font")
	}
	if Renderable("© 张三") == FontAvailable() && Renderable("© 张三") {
		// Not an error: a CJK font may be installed. Only assert it does not panic.
	}
}

func sameColour(a color.Color, want color.RGBA) bool {
	r, g, b, _ := a.RGBA()
	return uint8(r>>8) == want.R && uint8(g>>8) == want.G && uint8(b>>8) == want.B
}

// A hollow, outline-only glyph means the text color was built as an invalid
// premultiplied RGBA (R > A). The mark must be solid white inside strokes.
func TestTextIsSolidNotOutline(t *testing.T) {
	raw := solidPNG(t, 900, 600)
	out, mime, err := Apply(raw, "image/png", "© admin")
	if err != nil || mime != "image/png" {
		t.Fatalf("apply: %v %s", err, mime)
	}
	img, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	b := img.Bounds()
	// Inside the plate: solid white pixels are neutral, while the broken
	// premultiplied color produced wildly split channels like (255, 0, 1).
	solid, split := 0, 0
	for y := b.Dy() - 100; y < b.Dy(); y++ {
		for x := b.Dx() - 320; x < b.Dx(); x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			r8, g8, b8 := int(r>>8), int(g>>8), int(bl>>8)
			lo := min(r8, min(g8, b8))
			hi := max(r8, max(g8, b8))
			if lo > 200 {
				solid++
			}
			if hi > 240 && hi-lo > 60 {
				split++
			}
		}
	}
	if solid < 80 {
		t.Fatalf("watermark text looks hollow: only %d solid pixels", solid)
	}
	if split > 0 {
		t.Fatalf("found %d pixels with invalid premultiplied colors", split)
	}
}
