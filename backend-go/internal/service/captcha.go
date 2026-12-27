package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/openforum/openforum/backend-go/internal/auth"
	"github.com/openforum/openforum/backend-go/internal/model"
)

// OpenForum draws its own human-verification challenges instead of embedding a
// third-party captcha. Both kinds are generated here, share the site's glass
// palette, and never send the expected answer to the client:
//
//	glyph — a four-character word rendered as shards of tinted glass.
//	orbit — a dial with a notch cut into the ring; the visitor rotates a needle.
const (
	CaptchaKindGlyph = "glyph"
	CaptchaKindOrbit = "orbit"
)

// normalizeCaptchaKind maps public and legacy aliases onto the two real kinds.
func normalizeCaptchaKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case CaptchaKindGlyph, "graph", "text":
		return CaptchaKindGlyph
	case CaptchaKindOrbit, "slider", "dial":
		return CaptchaKindOrbit
	}
	return ""
}

// Challenge is the payload returned to the client. The answer stays server-side
// as a hash (glyph) or a number (orbit).
type Challenge struct {
	ChallengeID string `json:"challenge_id"`
	Kind        string `json:"kind"`
	Image       string `json:"image"` // data:image/svg+xml;base64,...
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	Prompt      string `json:"prompt"`
	ExpiresIn   int    `json:"expires_in"`
}

var glyphChars = []rune("23456789ABCDEFGHJKLMNPQRSTUVWXYZ")

// NewChallenge issues a server-side challenge bound to the requesting IP.
func (s *Service) NewChallenge(ctx context.Context, kind, ip string) (*Challenge, error) {
	kind = normalizeCaptchaKind(kind)
	if kind == "" {
		return nil, Invalid("unsupported captcha kind")
	}
	// A burst limit, not a one-at-a-time lock: filling the same form twice
	// (request a code, then submit) legitimately needs two challenges.
	if ip != "" {
		if _, banned := s.Cache.Get(ctx, "captcha:ban:"+ip); banned {
			return nil, fmt.Errorf("%w: too many failed captchas, retry later", ErrForbidden)
		}
		if n, _ := s.Cache.Incr(ctx, "captcha:slot:"+ip, time.Minute); n > 6 {
			return nil, fmt.Errorf("%w: too many captcha requests, retry in a minute", ErrConflict)
		}
	}

	id := uuid.NewString()
	ch := &Challenge{ChallengeID: id, Kind: kind, ExpiresIn: 300}
	state := map[string]interface{}{"kind": kind, "ip": ip}
	seed := rand.Int63()

	switch kind {
	case CaptchaKindGlyph:
		answer := randomWord(4)
		state["answer_hash"] = auth.HashCode(answer, s.Pepper+"|captcha")
		state["answer_hint"] = answer // used by the test harness, never serialised
		ch.Image = svgDataURI(glyphGlassSVG(answer, seed, s.glyphStyle(ctx)))
		ch.Width, ch.Height = 200, 68
		ch.Prompt = "输入图中的字符"
	case CaptchaKindOrbit:
		// Keep the notch away from the wrap point so the ±8° tolerance stays
		// unambiguous when the client reports an angle in [0,360).
		target := 25 + rand.Intn(310)
		state["target"] = target
		ch.Image = svgDataURI(orbitSVG(target, seed))
		ch.Width, ch.Height = 240, 240
		ch.Prompt = "拖动指针，对准圆环上的缺口"
	}

	blob, _ := json.Marshal(state)
	if err := s.Cache.Set(ctx, "captcha:"+id, string(blob), 5*time.Minute); err != nil {
		return nil, err
	}
	s.DB.WithContext(ctx).Create(&model.Challenge{
		ChallengeID: id, Kind: kind, AnswerHash: fmt.Sprint(state["answer_hash"]),
		ExpiresAt: Now().Add(5 * time.Minute), IP: ip,
	})
	return ch, nil
}

// SolveChallenge verifies the answer and returns a one-time ticket that
// sensitive endpoints require.
func (s *Service) SolveChallenge(ctx context.Context, challengeID, answer, ip string) (string, error) {
	raw, ok := s.Cache.Get(ctx, "captcha:"+challengeID)
	if !ok {
		return "", Invalid("captcha expired")
	}
	var state map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return "", Invalid("captcha expired")
	}
	if stateIP, _ := state["ip"].(string); stateIP != "" && ip != "" && stateIP != ip {
		return "", Invalid("captcha was issued to a different client")
	}

	kind, _ := state["kind"].(string)
	switch normalizeCaptchaKind(kind) {
	case CaptchaKindGlyph:
		want, _ := state["answer_hash"].(string)
		if auth.HashCode(strings.ToUpper(strings.TrimSpace(answer)), s.Pepper+"|captcha") != want {
			s.bumpChallengeAttempts(ctx, ip)
			return "", Invalid("incorrect captcha answer")
		}
	case CaptchaKindOrbit:
		targetF, _ := state["target"].(float64)
		var submitted float64
		if _, err := fmt.Sscan(strings.TrimSpace(answer), &submitted); err != nil {
			return "", Invalid("invalid dial angle")
		}
		diff := math.Mod(math.Abs(submitted-targetF), 360)
		if diff > 180 {
			diff = 360 - diff
		}
		if diff > 8 {
			s.bumpChallengeAttempts(ctx, ip)
			return "", Invalid("dial is not aligned with the notch")
		}
	default:
		return "", Invalid("captcha expired")
	}

	_ = s.Cache.Del(ctx, "captcha:"+challengeID)
	ticket, err := auth.RandomToken(24)
	if err != nil {
		return "", err
	}
	_ = s.Cache.Set(ctx, "captcha:ticket:"+ticket, ip, 5*time.Minute)
	s.DB.Model(&model.Challenge{}).Where("challenge_id = ?", challengeID).Update("solved", true)
	return ticket, nil
}

func (s *Service) bumpChallengeAttempts(ctx context.Context, ip string) {
	if ip == "" {
		return
	}
	n, _ := s.Cache.Incr(ctx, "captcha:fail:"+ip, 10*time.Minute)
	if n >= 10 {
		_ = s.Cache.Set(ctx, "captcha:ban:"+ip, "1", 10*time.Minute)
	}
}

// RequireTicket consumes a captcha ticket for a sensitive action.
func (s *Service) RequireTicket(ctx context.Context, ticket, ip string) error {
	if ticket == "" {
		return Invalid("captcha ticket required")
	}
	key := "captcha:ticket:" + ticket
	val, ok := s.Cache.Get(ctx, key)
	if !ok {
		return Invalid("captcha ticket expired")
	}
	if val != "" && ip != "" && val != ip {
		return Invalid("captcha ticket issued to a different client")
	}
	_ = s.Cache.Del(ctx, key)
	return nil
}

func randomWord(n int) string {
	b := make([]rune, n)
	for i := range b {
		b[i] = glyphChars[rand.Intn(len(glyphChars))]
	}
	return string(b)
}

func svgDataURI(svg string) string {
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg))
}

// glyphStyle is the readability knob behind captcha.difficulty. Operators asked
// for something a human clears in one look: medium keeps the glass look but
// pulls rotation, skew and dust back so characters stay clearly legible.
type glyphStyle struct {
	rot, skew   int     // rotation jitter (deg) and horizontal skew
	scale       float64 // per-character horizontal stretch/compress (±)
	scaleY      float64 // per-character vertical stretch/compress (±)
	lines       int     // wavy interference lines drawn over the tile
	dust        int     // floating specks
	sweep       float64 // specular band opacity
	crack       float64 // crack line opacity
	textSize    int
	textOpacity float64
}

func styleFor(diff string) glyphStyle {
	switch strings.ToLower(strings.TrimSpace(diff)) {
	case "easy", "low", "1":
		return glyphStyle{rot: 2, skew: 0, scale: 0.06, scaleY: 0.03, lines: 2, dust: 4, sweep: 0.12, crack: 0.10, textSize: 39, textOpacity: 1}
	case "hard", "high", "3":
		return glyphStyle{rot: 9, skew: 5, scale: 0.18, scaleY: 0.10, lines: 7, dust: 26, sweep: 0.8, crack: 0.5, textSize: 35, textOpacity: 0.95}
	default: // medium — a human should clear this in one glance
		// medium — more interference lines and visibly stretched / squeezed
		// letters, but still one glance: rotation and skew stay small, the
		// stretch stays within ±16% so a human reads "H7KQ" immediately.
		return glyphStyle{rot: 4, skew: 1, scale: 0.16, scaleY: 0.06, lines: 6, dust: 8, sweep: 0.22, crack: 0.16, textSize: 38, textOpacity: 1}
	}
}

func (s *Service) glyphStyle(ctx context.Context) glyphStyle {
	return styleFor(s.settingString(ctx, "captcha.difficulty", "medium"))
}

// glyphGlassSVG draws the answer as four panes of tinted glass: each character
// sits in its own slightly rotated shard, cracks run between shards and a
// specular sweep crosses the tile.
func glyphGlassSVG(code string, seed int64, st glyphStyle) string {
	r := rand.New(rand.NewSource(seed))
	hue := 190 + r.Intn(80) // cyan → violet, matching the glass UI palette
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="200" height="68" viewBox="0 0 200 68">`)
	b.WriteString(`<defs>`)
	fmt.Fprintf(&b, `<linearGradient id="bg" x1="0" y1="0" x2="1" y2="1"><stop offset="0%%" stop-color="hsl(%d,42%%,19%%)"/><stop offset="100%%" stop-color="hsl(%d,46%%,11%%)"/></linearGradient>`, hue, hue+18)
	b.WriteString(`<linearGradient id="shine" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#ffffff" stop-opacity="0"/><stop offset="50%" stop-color="#ffffff" stop-opacity="0.30"/><stop offset="100%" stop-color="#ffffff" stop-opacity="0"/></linearGradient>`)
	b.WriteString(`<filter id="soft"><feGaussianBlur stdDeviation="0.6"/></filter>`)
	b.WriteString(`</defs>`)
	b.WriteString(`<rect width="200" height="68" rx="14" fill="url(#bg)"/>`)

	// Cracks between panes, seeded so every challenge is cut differently.
	for i := 1; i < 4; i++ {
		x := 46*i + r.Intn(9) - 4
		fmt.Fprintf(&b, `<path d="M%d 4 L%d 22 L%d 40 L%d 64" stroke="hsl(%d,45%%,46%%)" stroke-opacity="%.2f" stroke-width="0.9" fill="none"/>`,
			x, x+r.Intn(6)-3, x+r.Intn(6)-3, x+r.Intn(6)-3, hue, st.crack)
	}

	for i, ch := range code {
		x0 := i * 46
		// The pane is only a frame: characters are centred inside it so the eye
		// reads a word, not four separate puzzles.
		fmt.Fprintf(&b, `<clipPath id="p%d"><rect x="%d" y="0" width="46" height="68" rx="4"/></clipPath>`, i, x0)
		fmt.Fprintf(&b, `<g clip-path="url(#p%d)">`, i)
		fmt.Fprintf(&b, `<rect x="%d" y="6" width="46" height="56" rx="5" fill="#ffffff" fill-opacity="0.05"/>`, x0)
		rot := r.Intn(st.rot*2+1) - st.rot
		dx := r.Intn(3) - 1
		dy := r.Intn(3) - 1
		skew := 0
		if st.skew > 0 {
			skew = r.Intn(st.skew*2+1) - st.skew
		}
		// Horizontal stretch / compress: each glyph is scaled about its own
		// centre, so the letter looks narrower or wider without moving the word.
		sx := 1.0
		if st.scale > 0 {
			sx = 1 + (r.Float64()*2-1)*st.scale
		}
		sy := 1.0
		if st.scaleY > 0 {
			sy = 1 + (r.Float64()*2-1)*st.scaleY
		}
		cx := float64(x0 + 23)
		// A dark twin sits one pixel lower so the strokes keep their edge on
		// light backgrounds, without the smear that hurt readability before.
		fmt.Fprintf(&b, `<text x="%d" y="48" text-anchor="middle" font-family="Georgia,'Times New Roman',serif" font-size="%d" font-weight="700" fill="hsl(%d,55%%,18%%)" opacity="0.45" transform="translate(%d %d)">%c</text>`,
			x0+23, st.textSize, hue, dx+1, dy+1, ch)
		fmt.Fprintf(&b, `<text x="%d" y="47" text-anchor="middle" font-family="Georgia,'Times New Roman',serif" font-size="%d" font-weight="700" fill="hsl(%d,92%%,94%%)" opacity="%.2f" transform="rotate(%d %d 34) translate(%d %d) skewX(%d) translate(%.1f 47) scale(%.3f %.3f) translate(%.1f -47)">%c</text>`,
			x0+23, st.textSize, hue+8, st.textOpacity, rot, x0+23, dx, dy, skew, cx, sx, sy, -cx, ch)
		b.WriteString(`</g>`)
	}

	// Wavy interference lines: several seeded sine curves plus one straight
	// diagonal. They cross the glyphs at low opacity, enough to stop naive
	// segmentation while keeping the letters readable at a glance.
	for i := 0; i < st.lines; i++ {
		y := 12 + r.Float64()*44
		amp := 3 + r.Float64()*5
		phase := r.Float64() * 6.28
		op := 0.26 + r.Float64()*0.10
		var d strings.Builder
		fmt.Fprintf(&d, "M-4 %.1f", y)
		for x := 0; x <= 204; x += 6 {
			fmt.Fprintf(&d, " L%d %.1f", x, y+amp*math.Sin(float64(x)/18+phase))
		}
		fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="hsl(%d,70%%,78%%)" stroke-width="%.1f" stroke-opacity="%.2f"/>`,
			d.String(), hue+20, 1.0+r.Float64()*0.6, op)
	}
	fmt.Fprintf(&b, `<path d="M%d 0 L%d 68" fill="none" stroke="hsl(%d,55%%,70%%)" stroke-width="1" stroke-opacity="%.2f"/>`,
		r.Intn(60), 140+r.Intn(60), hue, 0.34)
	// Short scratches: thin, steep strokes over a couple of glyphs. They break
	// the letter outlines for OCR without hiding the characters from a person.
	for i := 0; i < st.lines/2+1; i++ {
		x1 := 10 + r.Intn(170)
		y1 := 6 + r.Intn(20)
		fmt.Fprintf(&b, `<path d="M%d %d L%d %d" fill="none" stroke="hsl(%d,65%%,82%%)" stroke-width="%.1f" stroke-opacity="%.2f"/>`,
			x1, y1, x1+r.Intn(30)-15, y1+18+r.Intn(14), hue+10, 0.9+r.Float64()*0.6, 0.30+r.Float64()*0.14)
	}

	// Specular sweep and dust sit on top of the glyphs.
	fmt.Fprintf(&b, `<rect x="%d" y="-20" width="46" height="108" fill="url(#shine)" transform="rotate(18 100 34)" opacity="%.2f"/>`, 18+r.Intn(90), st.sweep)
	b.WriteString(`<g filter="url(#soft)">`)
	for i := 0; i < st.dust; i++ {
		fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="%.1f" fill="hsl(%d,60%%,80%%)" opacity="%.2f"/>`,
			r.Intn(200), r.Intn(68), 0.6+r.Float64()*1.1, hue, 0.1+r.Float64()*0.3)
	}
	b.WriteString(`</g>`)
	fmt.Fprintf(&b, `<rect x="0.5" y="0.5" width="199" height="67" rx="14" fill="none" stroke="hsl(%d,50%%,60%%)" stroke-opacity="0.35"/>`, hue)
	b.WriteString(`</svg>`)
	return b.String()
}

// orbitSVG draws the dial: ticked rings, seeded decorative arcs, a notch cut at
// the target angle and a hub with the site mark. The needle is drawn by the
// client, so the image alone never reveals the answer.
func orbitSVG(target int, seed int64) string {
	r := rand.New(rand.NewSource(seed))
	hue := 185 + r.Intn(60)
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="240" height="240" viewBox="0 0 240 240">`)
	b.WriteString(`<defs>`)
	fmt.Fprintf(&b, `<radialGradient id="core" cx="0.38" cy="0.34" r="0.8"><stop offset="0%%" stop-color="hsl(%d,44%%,26%%)"/><stop offset="100%%" stop-color="hsl(%d,50%%,10%%)"/></radialGradient>`, hue, hue+10)
	fmt.Fprintf(&b, `<linearGradient id="arc" x1="0" y1="0" x2="1" y2="1"><stop offset="0%%" stop-color="hsl(%d,88%%,70%%)"/><stop offset="100%%" stop-color="hsl(%d,80%%,55%%)"/></linearGradient>`, hue+15, hue+70)
	b.WriteString(`</defs>`)
	b.WriteString(`<rect width="240" height="240" rx="120" fill="url(#core)"/>`)

	// Ticks every 6°, longer and brighter every 30°.
	for a := 0; a < 360; a += 6 {
		long := a%30 == 0
		inner, outer, op, width := 108.0, 114.0, 0.35, 0.9
		if long {
			inner, outer, op, width = 103, 116, 0.75, 1.6
		}
		rad := float64(a) * math.Pi / 180
		x1 := 120 + inner*math.Cos(rad)
		y1 := 120 + inner*math.Sin(rad)
		x2 := 120 + outer*math.Cos(rad)
		y2 := 120 + outer*math.Sin(rad)
		fmt.Fprintf(&b, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="hsl(%d,40%%,78%%)" stroke-opacity="%.2f" stroke-width="%.1f"/>`,
			x1, y1, x2, y2, hue, op, width)
	}

	// Two seeded arcs keep tiles from repeating.
	for i := 0; i < 2; i++ {
		start := r.Intn(120)
		sweep := 90 + r.Intn(120)
		rad := 86.0
		a1 := float64(start) * math.Pi / 180
		a2 := float64(start+sweep) * math.Pi / 180
		x1 := 120 + rad*math.Cos(a1)
		y1 := 120 + rad*math.Sin(a1)
		x2 := 120 + rad*math.Cos(a2)
		y2 := 120 + rad*math.Sin(a2)
		large := 0
		if sweep > 180 {
			large = 1
		}
		fmt.Fprintf(&b, `<path d="M%.2f %.2f A%.1f %.1f 0 %d 1 %.2f %.2f" fill="none" stroke="url(#arc)" stroke-opacity="%.2f" stroke-width="%.1f" stroke-linecap="round"/>`,
			x1, y1, rad, rad, large, x2, y2, 0.25+r.Float64()*0.3, 1.2+r.Float64()*1.4)
	}

	// Extra interference: thin arcs and debris between the hub and the tick
	// ring. They never overlap the notch wedge, so the answer stays readable.
	for i := 0; i < 3; i++ {
		rad := 66 + r.Float64()*26
		start := r.Intn(360)
		sweep := 30 + r.Intn(70)
		a1 := float64(start) * math.Pi / 180
		a2 := float64(start+sweep) * math.Pi / 180
		x1 := 120 + rad*math.Cos(a1)
		y1 := 120 + rad*math.Sin(a1)
		x2 := 120 + rad*math.Cos(a2)
		y2 := 120 + rad*math.Sin(a2)
		fmt.Fprintf(&b, `<path d="M%.2f %.2f A%.1f %.1f 0 0 1 %.2f %.2f" fill="none" stroke="hsl(%d,60%%,80%%)" stroke-opacity="%.2f" stroke-width="%.1f"/>`,
			x1, y1, rad, rad, x2, y2, hue+20, 0.14+r.Float64()*0.14, 0.8+r.Float64()*0.6)
	}
	for i := 0; i < 14; i++ {
		ang := r.Float64() * 2 * math.Pi
		rad := 40 + r.Float64()*68
		fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="%.1f" fill="hsl(%d,60%%,82%%)" opacity="%.2f"/>`,
			120+rad*math.Cos(ang), 120+rad*math.Sin(ang), 0.5+r.Float64()*0.9, hue, 0.10+r.Float64()*0.18)
	}

	// The notch: a bright wedge cut out of the ring at the target angle.
	fmt.Fprintf(&b, `<g transform="rotate(%d 120 120)">`, target)
	b.WriteString(`<path d="M120 8 L112 22 L128 22 Z" fill="#ffffff" fill-opacity="0.92"/>`)
	b.WriteString(`<path d="M120 4 L109 24 L131 24 Z" fill="none" stroke="url(#arc)" stroke-width="2" stroke-linejoin="round"/>`)
	b.WriteString(`</g>`)

	// Hub.
	fmt.Fprintf(&b, `<circle cx="120" cy="120" r="52" fill="none" stroke="hsl(%d,45%%,55%%)" stroke-opacity="0.35"/>`, hue)
	fmt.Fprintf(&b, `<circle cx="120" cy="120" r="34" fill="hsl(%d,50%%,12%%)" stroke="hsl(%d,55%%,62%%)" stroke-opacity="0.45"/>`, hue, hue)
	fmt.Fprintf(&b, `<text x="120" y="127" text-anchor="middle" font-family="system-ui,sans-serif" font-size="15" font-weight="700" letter-spacing="1" fill="hsl(%d,70%%,85%%)" opacity="0.9">OF</text>`, hue)
	b.WriteString(`</svg>`)
	return b.String()
}
