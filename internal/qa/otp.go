// Package qa provides small, deterministic helpers for test automation.
package qa

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrNoCode          = errors.New("no verification code found")
	ErrAmbiguousCode   = errors.New("more than one verification code found")
	ErrUnsupportedCode = errors.New("unsupported verification code digits")
	codePattern        = regexp.MustCompile(`(?i)(?:otp|one[- ]time(?: password| code)?|verification code|security code|passcode|رمز التحقق)[^\p{Nd}\r\n]{0,40}([\p{Nd}]+)`)
)

// VerificationCode extracts a uniquely identified numeric verification code.
// Ambiguous messages are rejected instead of returning an arbitrary number.
func VerificationCode(text string) (string, error) {
	var code string
	unsupported := false
	for offset := 0; offset < len(text); {
		match := codePattern.FindStringSubmatchIndex(text[offset:])
		if match == nil {
			break
		}
		found := text[offset+match[2] : offset+match[3]]
		end := offset + match[3]
		offset += match[1]
		length := utf8.RuneCountInString(found)
		if length < 4 || length > 10 {
			continue
		}
		if end < len(text) {
			next, _ := utf8.DecodeRuneInString(text[end:])
			if unicode.IsLetter(next) || unicode.IsMark(next) || next == '_' {
				continue
			}
		}
		found, ok := normalizeCode(found)
		if !ok {
			unsupported = true
			continue
		}
		if code != "" && code != found {
			return "", ErrAmbiguousCode
		}
		code = found
	}
	if unsupported {
		return "", ErrUnsupportedCode
	}
	if code == "" {
		return "", ErrNoCode
	}
	return code, nil
}

// normalizeCode preserves leading zeroes while making supported digit sets comparable.
func normalizeCode(code string) (string, bool) {
	var result strings.Builder
	result.Grow(len(code))
	for _, digit := range code {
		switch {
		case digit >= '0' && digit <= '9':
			result.WriteByte(byte(digit))
		case digit >= '٠' && digit <= '٩':
			result.WriteByte(byte('0' + digit - '٠'))
		case digit >= '۰' && digit <= '۹':
			result.WriteByte(byte('0' + digit - '۰'))
		default:
			return "", false
		}
	}
	return result.String(), true
}
