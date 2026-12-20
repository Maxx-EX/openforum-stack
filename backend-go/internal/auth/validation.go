package auth

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
)

var (
	usernameRe = regexp.MustCompile(`^[A-Za-z0-9_]{3,32}$`)
	emailRe    = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)
)

// ValidUsername enforces 3-32 letters, digits or underscores.
func ValidUsername(s string) bool { return usernameRe.MatchString(s) }

// ValidEmail is a pragmatic RFC-lite check (the address is verified by email).
func ValidEmail(s string) bool {
	if len(s) > 190 {
		return false
	}
	return emailRe.MatchString(strings.TrimSpace(s))
}

// ValidatePasswordStrength requires length plus a mix of character classes.
func ValidatePasswordStrength(pw string) error {
	if len(pw) < 8 {
		return errors.New("password must be at least 8 characters")
	}
	if len(pw) > 128 {
		return errors.New("password must be at most 128 characters")
	}
	var upper, lower, digit, other bool
	for _, r := range pw {
		switch {
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsLower(r):
			lower = true
		case unicode.IsDigit(r):
			digit = true
		default:
			other = true
		}
	}
	classes := 0
	for _, ok := range []bool{upper, lower, digit, other} {
		if ok {
			classes++
		}
	}
	if classes < 3 {
		return errors.New("password must combine at least three of upper case, lower case, digits and symbols")
	}
	if isCommonPassword(pw) {
		return errors.New("this password is too common")
	}
	return nil
}

var commonPasswords = map[string]bool{
	"password123": true, "12345678": true, "qwerty123": true, "admin123": true,
	"letmein123": true, "welcome123": true, "abc12345": true, "password1": true,
}

func isCommonPassword(pw string) bool { return commonPasswords[strings.ToLower(pw)] }
