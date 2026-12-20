// Package security holds the cross-cutting protection primitives: HTML
// sanitisation, AES-GCM field encryption, CSRF tokens, outbound URL guards and
// upload validation.
package security

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/microcosm-cc/bluemonday"
)

// Sanitizer strips script vectors from user submitted HTML.
type Sanitizer struct{ policy *bluemonday.Policy }

// NewSanitizer builds the rich-text allow-list policy. It is deliberately
// stricter than the editor defaults: no scripts, no styles, no event handlers,
// no iframes except the platform player, and only http(s)/mailto links.
func NewSanitizer() *Sanitizer {
	p := bluemonday.UGCPolicy()
	p.AllowAttrs("class").Matching(bluemonday.SpaceSeparatedTokens).OnElements("pre", "code", "span", "div")
	p.AllowAttrs("data-lang").OnElements("pre", "code")
	p.AllowAttrs("data-video-id").OnElements("div")
	p.AllowAttrs("controls", "preload", "poster", "src").OnElements("video")
	p.AllowAttrs("alt", "title", "width", "height", "loading").OnElements("img")
	p.AllowElements("figure", "figcaption", "table", "thead", "tbody", "tr", "th", "td", "hr", "del", "ins", "mark", "kbd", "math", "mrow", "mi", "mn", "mo", "msup", "sub")
	p.AllowAttrs("class").OnElements("math", "mrow", "mi", "mn", "mo", "msup", "sub")
	p.RequireNoFollowOnLinks(true)
	p.RequireNoReferrerOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	return &Sanitizer{policy: p}
}

// HTML sanitises untrusted HTML.
func (s *Sanitizer) HTML(in string) string { return s.policy.Sanitize(in) }

// Text strips all tags and normalises whitespace.
func (s *Sanitizer) Text(in string) string {
	out := s.policy.Sanitize(in)
	out = stripTags(out)
	return strings.Join(strings.Fields(out), " ")
}

func stripTags(in string) string {
	var b strings.Builder
	depth := 0
	for _, r := range in {
		switch r {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// Cipher provides authenticated encryption for sensitive stored fields
// (TOTP secrets, ID numbers). The key is derived from the app secret.
type Cipher struct{ aead cipher.AEAD }

// NewCipher builds an AES-256-GCM cipher from an arbitrary secret.
func NewCipher(secret string) (*Cipher, error) {
	if len(secret) < 16 {
		return nil, errors.New("encryption secret must be at least 16 characters")
	}
	sum := sha256.Sum256([]byte("openforum-field-encryption|" + secret))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Cipher{aead: aead}, nil
}

// Encrypt returns base64(nonce|ciphertext).
func (c *Cipher) Encrypt(plain string) (string, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	out := c.aead.Seal(nonce, nonce, []byte(plain), nil)
	return base64.RawStdEncoding.EncodeToString(out), nil
}

// Decrypt reverses Encrypt.
func (c *Cipher) Decrypt(enc string) (string, error) {
	raw, err := base64.RawStdEncoding.DecodeString(enc)
	if err != nil {
		return "", err
	}
	ns := c.aead.NonceSize()
	if len(raw) < ns {
		return "", errors.New("ciphertext too short")
	}
	plain, err := c.aead.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// CSRF issues and verifies double-submit tokens. The cookie holds the raw
// token; the client echoes it in the X-CSRF-Token header.
func CSRFGenerate() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// CSRFEqual compares tokens in constant time.
func CSRFEqual(a, b string) bool {
	if len(a) == 0 || len(b) == 0 || len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// ErrBlockedURL is returned by ValidateOutboundURL for disallowed targets.
var ErrBlockedURL = errors.New("outbound url rejected")

// ValidateOutboundURL blocks SSRF: only http/https, no credentials, and no
// private, loopback, link-local or metadata addresses (resolved synchronously).
func ValidateOutboundURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return ErrBlockedURL
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ErrBlockedURL
	}
	if u.User != nil || u.Hostname() == "" {
		return ErrBlockedURL
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".local") {
		return ErrBlockedURL
	}
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return ErrBlockedURL
	}
	for _, ip := range ips {
		if isPrivate(ip) {
			return ErrBlockedURL
		}
	}
	return nil
}

func isPrivate(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsPrivate() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	// 169.254.169.254 and friends are covered by link-local, but check the
	// carrier-grade NAT range too.
	if ip4 := ip.To4(); ip4 != nil && ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
		return true
	}
	return false
}

// AllowedImageTypes maps accepted image MIME types to their magic prefixes.
var AllowedImageTypes = map[string][]byte{
	"image/jpeg": {0xFF, 0xD8, 0xFF},
	"image/png":  {0x89, 0x50, 0x4E, 0x47},
	"image/gif":  {'G', 'I', 'F', '8'},
	"image/webp": {'R', 'I', 'F', 'F'},
}

// AllowedVideoTypes maps accepted video MIME types to magic prefixes.
var AllowedVideoTypes = map[string][]byte{
	"video/mp4":       {0x00, 0x00, 0x00},
	"video/webm":      {0x1A, 0x45, 0xDF, 0xA3},
	"video/quicktime": {0x00, 0x00, 0x00},
}

// CheckMagic validates the leading bytes of a payload against its declared
// MIME type. A mismatch means the upload is lying about its content type.
func CheckMagic(mime string, head []byte) error {
	var prefixes [][]byte
	if p, ok := AllowedImageTypes[mime]; ok {
		prefixes = append(prefixes, p)
	}
	if p, ok := AllowedVideoTypes[mime]; ok {
		prefixes = append(prefixes, p)
	}
	if len(prefixes) == 0 {
		return fmt.Errorf("mime %q not allowed", mime)
	}
	for _, p := range prefixes {
		if len(head) >= len(p) && bytes.Equal(head[:len(p)], p) {
			return nil
		}
	}
	// ISO-BMFF (mp4/mov) has a variable ftyp box; accept when "ftyp" appears
	// within the first 16 bytes.
	if strings.HasPrefix(mime, "video/") && len(head) >= 12 && bytes.Contains(head[:16], []byte("ftyp")) {
		return nil
	}
	return errors.New("file content does not match declared type")
}

// SafeJoin prevents path traversal when composing storage paths.
func SafeJoin(base, rel string) (string, error) {
	if strings.Contains(rel, "..") || strings.HasPrefix(rel, "/") {
		return "", errors.New("invalid path")
	}
	clean := strings.TrimPrefix(strings.ReplaceAll(rel, "\\", "/"), "./")
	return base + "/" + clean, nil
}

// RandomName returns a collision-resistant storage file name keeping the ext.
func RandomName(ext string) string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	ext = strings.TrimPrefix(strings.ToLower(ext), ".")
	if ext != "" {
		ext = "." + ext
	}
	return hex.EncodeToString(b) + ext
}

// HMACHex returns a hex encoded HMAC-SHA256 of msg under key.
func HMACHex(key, msg string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(msg))
	return hex.EncodeToString(mac.Sum(nil))
}
