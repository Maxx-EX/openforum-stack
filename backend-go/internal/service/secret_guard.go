package service

import (
	"regexp"
	"strings"
)

// SecretMask is what the admin console receives in place of a stored secret.
// The real value never leaves the database through an API response: an admin
// can see *that* a secret is configured, and can replace or clear it, but can
// not read it back. That keeps a compromised admin session, a screen share or a
// browser cache from turning into a credential leak.
const SecretMask = "••••••••"

// secretKeyHints are the substrings that mark a setting as credential bearing.
// Keep this list explicit: guessing wrong in the "mask" direction only costs a
// little usability, guessing wrong the other way leaks a password.
var secretKeyHints = []string{
	"password", "passwd", "secret", "api_key", "apikey", "token",
	"private_key", "privatekey", "credential", "dsn", "webhook",
	"smtp_pass", "auth_code", "license_key", "access_key", "signing_key",
}

// publicKeyHints are suffixes that look secret but are safe to expose (VAPID
// public keys, OAuth client ids and similar).
var publicKeyHints = []string{"public_key", "publickey", "client_id"}

// IsSecretKey reports whether a system setting holds a credential.
func IsSecretKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		return false
	}
	for _, safe := range publicKeyHints {
		if strings.Contains(k, safe) {
			return false
		}
	}
	for _, hint := range secretKeyHints {
		if strings.Contains(k, hint) {
			return true
		}
	}
	return false
}

// settingKeyRe is the accepted shape of a setting key: dotted, lower case,
// no whitespace, no control characters, no SQL punctuation.
var settingKeyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,95}$`)

// validSettingKey rejects keys that could confuse the settings table or a
// downstream consumer of the dotted namespace.
func validSettingKey(key string) bool { return settingKeyRe.MatchString(key) }

// validSettingValue rejects values carrying NUL bytes or other control
// characters that break storage, logs and headered outputs.
func validSettingValue(v string) bool {
	if len(v) > 8192 {
		return false
	}
	for _, r := range v {
		if r == 0 || (r < 0x20 && r != '\n' && r != '\r' && r != '\t') {
			return false
		}
	}
	return true
}

// escapeLike neutralises the LIKE wildcards so a visitor typing "%" in a search
// box searches for a percent sign instead of scanning the whole table. The
// values are still bound as parameters; this only closes the wildcard abuse.
func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "%", `\%`)
	s = strings.ReplaceAll(s, "_", `\_`)
	return s
}

// likeEscape is the single character declared in LIKE ... ESCAPE so escapeLike's
// backslashes are honoured by both SQLite and PostgreSQL.
const likeEscape = `\`

// likePattern builds a bounded "%term%" pattern with escaped wildcards.
func likePattern(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes > 0 {
		r := []rune(s)
		if len(r) > maxRunes {
			s = string(r[:maxRunes])
		}
	}
	return "%" + escapeLike(s) + "%"
}

var auditSecretRe = regexp.MustCompile(`(?i)\b(password|passwd|secret|api_?key|token|private_?key|auth_?code)\s*[:=]\s*\S+`)

// redactAuditDetail scrubs credential looking fragments out of audit details
// written by older builds, so the tamper-evident log itself never becomes a
// credential store.
func redactAuditDetail(s string) string {
	if s == "" {
		return s
	}
	return auditSecretRe.ReplaceAllString(s, "$1=***")
}
