// Package watermark bakes a visible attribution mark into uploaded images.
//
// The mark is a translucent plate with white text in the bottom-right corner: it
// survives re-saving, cropping to the right area still shows who made the image,
// and it never depends on the client cooperating. Two text modes exist because
// authors asked for both: their display name, or their stable site ID (useful
// for people who change nicknames, and readable even without a CJK font).
package watermark

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Modes accepted by the preferences API.
const (
	ModeOff  = "off"
	ModeName = "name"
	ModeID   = "id"
)

// ValidMode reports whether the preference value is supported.
func ValidMode(m string) bool {
	return m == ModeOff || m == ModeName || m == ModeID
}

// Supported reports whether this media type can be watermarked in place.
// Animated GIF and WebP are left untouched: re-encoding would either kill the
// animation or change the container.
func Supported(mime string) bool {
	switch mime {
	case "image/jpeg", "image/png":
		return true
	}
	return false
}

// Apply draws text onto the image and returns the re-encoded bytes.
// The MIME type is preserved; an empty text or an undecodable image returns the
// input untouched so an upload never fails because of the watermark.
func Apply(raw []byte, mime, text string) ([]byte, string, error) {
	text = strings.TrimSpace(text)
	if text == "" || !Supported(mime) {
		return raw, mime, nil
	}
	// Reject absurd dimensions before decoding: a 30000×30000 PNG would eat
	// gigabytes and stall the request for nothing.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width*cfg.Height > 40_000_000 {
		return raw, mime, nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return raw, mime, nil
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w < 64 || h < 64 {
		return raw, mime, nil
	}

	face := faceFor(w)
	if face == nil {
		return raw, mime, nil
	}
	defer face.Close()

	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(canvas, canvas.Bounds(), img, bounds.Min, draw.Src)

	size := float64(face.Metrics().Height.Round())
	if size <= 0 {
		size = 18
	}
	pad := int(size * 0.55)
	textW := font.MeasureString(face, text).Round()
	plateW := textW + pad*3
	plateH := int(size) + pad*2
	// Keep the plate inside very narrow images.
	if plateW > w-int(size) {
		plateW = w - int(size)
	}
	x0 := w - plateW - int(size*0.6)
	y0 := h - plateH - int(size*0.6)
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	// A soft dark plate keeps white text readable on both light and dark photos.
	// NRGBA, not RGBA: the color type is non-premultiplied, so a translucent
	// plate and the near-white text stay inside the valid range. Feeding
	// RGBA{255,255,255,236} (R greater than A) is an invalid premultiplied
	// color and the PNG encoder later un-multiplies it into fringe artifacts.
	plate := image.NewUniform(color.NRGBA{R: 12, G: 14, B: 18, A: 150})
	draw.Draw(canvas, image.Rect(x0, y0, x0+plateW, y0+plateH), plate, image.Point{}, draw.Over)

	d := &font.Drawer{
		Dst:  canvas,
		Src:  image.NewUniform(color.NRGBA{R: 255, G: 255, B: 255, A: 236}),
		Face: face,
		Dot:  fixed.P(x0+pad, y0+pad+int(size)*4/5),
	}
	d.DrawString(text)

	var out bytes.Buffer
	switch mime {
	case "image/png":
		if err := png.Encode(&out, canvas); err != nil {
			return raw, mime, err
		}
	default:
		if err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: 92}); err != nil {
			return raw, mime, err
		}
	}
	return out.Bytes(), mime, nil
}

func faceFor(width int) font.Face {
	tf := loadFont()
	if tf == nil {
		return nil
	}
	// Roughly 2.2% of the width: readable on a phone screenshot, not a billboard.
	size := float64(width) / 45
	if size < 15 {
		size = 15
	}
	if size > 46 {
		size = 46
	}
	face, err := opentype.NewFace(tf, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil
	}
	return face
}

// Renderable reports whether the currently loaded font has a glyph for every
// non-space rune. Chinese nicknames fall back to the ASCII site code when the
// container only has a Latin font, instead of drawing empty boxes.
func Renderable(text string) bool {
	f := loadFont()
	if f == nil {
		return false
	}
	var buf sfnt.Buffer
	for _, r := range text {
		if r == ' ' || r == '\t' {
			continue
		}
		idx, err := f.GlyphIndex(&buf, r)
		if err != nil || idx == 0 {
			return false
		}
	}
	return true
}

// FontAvailable reports whether a usable font was found. The UI uses it to
// explain why the option might be unavailable on a minimal container.
func FontAvailable() bool { return loadFont() != nil }

var (
	fontOnce sync.Once
	fontData *opentype.Font
	fontErr  error
)

//go:embed assets/NotoSans-Regular.ttf
var fallbackFont []byte

// FontPathEnv lets operators point at a specific TTF/OTF (or TTC) file.
const FontPathEnv = "OF_WATERMARK_FONT"

func loadFont() *opentype.Font {
	fontOnce.Do(func() {
		candidates := []string{}
		if p := strings.TrimSpace(os.Getenv(FontPathEnv)); p != "" {
			candidates = append(candidates, p)
		}
		candidates = append(candidates,
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc",
			"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/arphic/uming.ttc",
			"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
			"/usr/share/fonts/truetype/lato/Lato-Medium.ttf",
			"/System/Library/Fonts/PingFang.ttc",
			"C:\\Windows\\Fonts\\msyh.ttc",
		)
		// Last resort: any TTF/TTC under the usual roots.
		for _, root := range []string{"/usr/share/fonts", "/usr/local/share/fonts"} {
			_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
				if err != nil || info == nil || info.IsDir() {
					return nil
				}
				ext := strings.ToLower(filepath.Ext(path))
				if ext == ".ttf" || ext == ".otf" || ext == ".ttc" {
					candidates = append(candidates, path)
				}
				return nil
			})
		}
		for _, path := range candidates {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			f, err := parseFont(data)
			if err != nil || f == nil {
				continue
			}
			fontData = f
			return
		}
		// The embedded Noto Sans keeps Latin marks working on minimal
		// containers that ship no fonts at all (CI images, scratch base).
		if f, err := parseFont(fallbackFont); err == nil && f != nil {
			fontData = f
			return
		}
		fontErr = fmt.Errorf("no usable font found (set %s)", FontPathEnv)
	})
	return fontData
}

// parseFont handles both plain TTF/OTF and TrueType collections (.ttc), which is
// how Noto CJK ships on most Linux distributions.
func parseFont(data []byte) (*opentype.Font, error) {
	if f, err := opentype.Parse(data); err == nil {
		return f, nil
	}
	coll, err := sfnt.ParseCollection(data)
	if err != nil {
		return nil, err
	}
	if coll.NumFonts() == 0 {
		return nil, fmt.Errorf("empty font collection")
	}
	return coll.Font(0)
}
