// Package qa provides small, deterministic helpers for test automation.
package qa

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	commonVerificationLabels = `[ht]?otp|verification code|security code|passcode|رمز التحقق`
	verificationLabels       = commonVerificationLabels + `|one[- ]time(?: password| code)?`
	verificationSubjects     = commonVerificationLabels + `|one[- ]time (?:password|code)`
)

var (
	ErrNoCode          = errors.New("no verification code found")
	ErrAmbiguousCode   = errors.New("more than one verification code found")
	ErrUnsupportedCode = errors.New("unsupported verification code digits")
	codePattern        = regexp.MustCompile(`(?i)(` + verificationLabels + `)[^\p{Nd}\r\n]{0,40}([\p{Nd}]+)`)
	emailCodePattern   = regexp.MustCompile(`(?i)(` + verificationLabels + `|following code)[^\p{Nd}\r\n]{0,40}([\p{Nd}]+)`)
	subjectPattern     = regexp.MustCompile(`(?i)(` + verificationSubjects + `)`)
)

// VerificationCode extracts a uniquely identified numeric verification code.
// Ambiguous messages are rejected instead of returning an arbitrary number.
func VerificationCode(text string) (string, error) {
	return verificationCode(text, codePattern)
}

// EmailVerificationCode accepts a "following code" instruction when the
// subject already identifies the email as a verification message.
func EmailVerificationCode(subject, body string) (string, error) {
	pattern := codePattern
	for offset := 0; offset < len(subject); {
		match := subjectPattern.FindStringIndex(subject[offset:])
		if match == nil {
			break
		}
		start, end := offset+match[0], offset+match[1]
		if validLabelBoundary(subject, start, end) {
			pattern = emailCodePattern
			break
		}
		_, size := utf8.DecodeRuneInString(subject[start:])
		offset = start + size
	}
	return verificationCode(subject+"\n"+body, pattern)
}

func verificationCode(text string, pattern *regexp.Regexp) (string, error) {
	var code string
	unsupported := false
	for offset := 0; offset < len(text); {
		match := pattern.FindStringSubmatchIndex(text[offset:])
		if match == nil {
			break
		}
		labelStart, labelEnd := offset+match[2], offset+match[3]
		if !validLabelBoundary(text, labelStart, labelEnd) {
			// Retry after the first rune so a later, valid label is not skipped.
			_, size := utf8.DecodeRuneInString(text[labelStart:])
			offset = labelStart + size
			continue
		}
		found := text[offset+match[4] : offset+match[5]]
		end := offset + match[5]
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

func validLabelBoundary(text string, start, end int) bool {
	return text[start:end] == "رمز التحقق" || englishLabelBoundary(text, start, end)
}

func englishLabelBoundary(text string, start, end int) bool {
	if start > 0 {
		previous, _ := utf8.DecodeLastRuneInString(text[:start])
		if isLabelWordRune(previous) {
			return false
		}
	}
	if end < len(text) {
		next, _ := utf8.DecodeRuneInString(text[end:])
		// Compact forms such as OTP1234 remain supported.
		if isLabelWordRune(next) && !unicode.IsDigit(next) {
			return false
		}
	}
	return true
}

func isLabelWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '_'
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
