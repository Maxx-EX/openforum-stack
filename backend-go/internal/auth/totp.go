package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// TOTP implements RFC 6238 (SHA-1, 6 digits, 30s step) without external deps.
type TOTP struct {
	Step   int64
	Digits int
	Skew   int64 // number of steps tolerated before/after now
}

// NewTOTP returns the platform default (30s, 6 digits, +/-1 step).
func NewTOTP() TOTP { return TOTP{Step: 30, Digits: 6, Skew: 1} }

// GenerateSecret returns a base32 secret without padding.
func (t TOTP) GenerateSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b), nil
}

// CodeAt computes the code for a given counter value.
func (t TOTP) CodeAt(secret string, counter int64) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return "", fmt.Errorf("decode totp secret: %w", err)
	}
	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, uint64(counter))
	mac := hmac.New(sha1.New, key)
	mac.Write(buf)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	bin := (uint32(sum[offset])&0x7f)<<24 |
		uint32(sum[offset+1])<<16 |
		uint32(sum[offset+2])<<8 |
		uint32(sum[offset+3])
	mod := uint32(1)
	for i := 0; i < t.Digits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", t.Digits, bin%mod), nil
}

// Validate checks a submitted code against the current time window.
func (t TOTP) Validate(secret, code string) bool {
	code = strings.TrimSpace(strings.ReplaceAll(code, " ", ""))
	if len(code) != t.Digits {
		return false
	}
	counter := time.Now().Unix() / t.Step
	for d := -t.Skew; d <= t.Skew; d++ {
		want, err := t.CodeAt(secret, counter+d)
		if err != nil {
			return false
		}
		if hmac.Equal([]byte(want), []byte(code)) {
			return true
		}
	}
	return false
}

// ProvisioningURL builds the otpauth:// URI consumed by authenticator apps.
func (t TOTP) ProvisioningURL(issuer, account, secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprint(t.Digits))
	q.Set("period", fmt.Sprint(t.Step))
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// GenerateBackupCodes returns n plaintext recovery codes; callers store hashes.
func GenerateBackupCodes(n int) ([]string, error) {
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		raw := make([]byte, 5)
		if _, err := rand.Read(raw); err != nil {
			return nil, err
		}
		enc := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
		out = append(out, enc[:5]+"-"+enc[5:])
	}
	return out, nil
}
