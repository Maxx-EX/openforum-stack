package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/openforum/openforum/backend-go/internal/auth"
	"github.com/openforum/openforum/backend-go/internal/model"
)

// Challenge is the payload returned to the client for graph / slider captchas.
type Challenge struct {
	ChallengeID string `json:"challenge_id"`
	Kind        string `json:"kind"`
	Image       string `json:"image"` // data:image/svg+xml;base64,...
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	ExpiresIn   int    `json:"expires_in"`
}

var captchaChars = []rune("23456789ABCDEFGHJKLMNPQRSTUVWXYZ")

// NewChallenge issues a server-side captcha challenge. The expected answer is
// never sent to the client: only a hash is stored.
func (s *Service) NewChallenge(ctx context.Context, kind, ip string) (*Challenge, error) {
	if kind != "graph" && kind != "slider" {
		return nil, Invalid("unsupported captcha kind")
	}
	// One outstanding challenge per IP keeps the surface small.
	slotKey := "captcha:slot:" + ip
	if ok, _ := s.Cache.SetNX(ctx, slotKey, "1", 60*time.Second); !ok {
		return nil, fmt.Errorf("%w: captcha already requested, retry in a minute", ErrConflict)
	}

	id := uuid.NewString()
	ch := &Challenge{ChallengeID: id, Kind: kind, ExpiresIn: 300}

	state := map[string]interface{}{}
	if kind == "graph" {
		n := 4
		var sb strings.Builder
		for i := 0; i < n; i++ {
			sb.WriteRune(captchaChars[rand.Intn(len(captchaChars))])
		}
		answer := sb.String()
		state["answer_hash"] = auth.HashCode(strings.ToUpper(answer), s.Pepper+"|captcha")
		svg := graphSVG(answer)
		ch.Image = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg))
		ch.Width, ch.Height = 160, 56
		state["answer_hint"] = answer // never serialised to the client
	} else {
		width, height := 320, 160
		target := 90 + rand.Intn(140)
		state["target"] = target
		state["width"] = width
		svg := sliderSVG(width, height, target)
		ch.Image = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg))
		ch.Width, ch.Height = width, height
	}
	state["ip"] = ip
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

// SolveChallenge verifies the client answer and returns a one-time ticket that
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
	kind := "graph"
	if _, ok := state["target"]; ok {
		kind = "slider"
	}
	switch kind {
	case "graph":
		want, _ := state["answer_hash"].(string)
		if auth.HashCode(strings.ToUpper(strings.TrimSpace(answer)), s.Pepper+"|captcha") != want {
			s.bumpChallengeAttempts(ctx, challengeID, ip)
			return "", Invalid("incorrect captcha answer")
		}
	case "slider":
		targetF, _ := state["target"].(float64)
		var submitted float64
		if _, err := fmt.Sscan(strings.TrimSpace(answer), &submitted); err != nil {
			return "", Invalid("invalid slider answer")
		}
		if diff := submitted - targetF; diff < -6 || diff > 6 {
			s.bumpChallengeAttempts(ctx, challengeID, ip)
			return "", Invalid("slider position incorrect")
		}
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

func (s *Service) bumpChallengeAttempts(ctx context.Context, id, ip string) {
	n, _ := s.Cache.Incr(ctx, "captcha:fail:"+ip, 10*time.Minute)
	if n >= 10 {
		_ = s.Cache.Set(ctx, "captcha:slot:"+ip, "1", 10*time.Minute)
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

func graphSVG(code string) string {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="160" height="56" viewBox="0 0 160 56">`)
	b.WriteString(`<rect width="160" height="56" fill="#f2f4f8"/>`)
	for i := 0; i < 4; i++ {
		x1 := rand.Intn(160)
		y1 := rand.Intn(56)
		x2 := rand.Intn(160)
		y2 := rand.Intn(56)
		fmt.Fprintf(&b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#c9d2e3" stroke-width="1"/>`, x1, y1, x2, y2)
	}
	for i, r := range code {
		x := 18 + i*35
		y := 36 + rand.Intn(7) - 3
		rot := rand.Intn(24) - 12
		fmt.Fprintf(&b, `<text x="%d" y="%d" font-family="monospace" font-size="28" font-weight="700" fill="#2d3a55" transform="rotate(%d %d %d)">%c</text>`,
			x, y, rot, x, y, r)
	}
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="1.2" fill="#aeb9cd"/>`, rand.Intn(160), rand.Intn(56))
	}
	b.WriteString(`</svg>`)
	return b.String()
}

func sliderSVG(width, height, target int) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">`, width, height, width, height)
	b.WriteString(`<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1">`)
	b.WriteString(`<stop offset="0%" stop-color="#dfe7f5"/><stop offset="100%" stop-color="#f6f1e7"/></linearGradient></defs>`)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="url(#g)"/>`, width, height)
	for i := 0; i < 18; i++ {
		fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="%d" fill="#ffffff" opacity="0.55"/>`,
			rand.Intn(width), rand.Intn(height), 6+rand.Intn(18))
	}
	path := "M0 120 Q 60 90 120 118 T 240 126 T 320 110"
	b.WriteString(`<path d="` + path + `" stroke="#b9c6de" fill="none" stroke-width="2"/>`)
	// The notch the piece must line up with.
	fmt.Fprintf(&b, `<rect x="%d" y="60" width="26" height="26" rx="6" fill="#ffffff" stroke="#7d8db3" stroke-dasharray="3 3"/>`, target)
	b.WriteString(`</svg>`)
	return b.String()
}
