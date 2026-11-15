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
	commonVerificationLabels = `[ht]?otp|verification code|security code|passcode|رمز (?:التحقق|التأكيد|الدخول|المصادقة|الأمان)`
	verificationLabels       = commonVerificationLabels + `|one[- ]time(?: password| code)?`
	verificationSubjects     = commonVerificationLabels + `|one[- ]time (?:password|code)`
)

var (
	ErrNoCode            = errors.New("no verification code found")
	ErrAmbiguousCode     = errors.New("more than one verification code found")
	ErrUnsupportedCode   = errors.New("unsupported verification code digits")
	ErrUnsupportedFormat = errors.New("unsupported verification code format")
	codePattern          = regexp.MustCompile(`(?i)(` + verificationLabels + `)[^\p{Nd}\r\n]{0,40}([\p{Nd}]+)`)
	emailCodePattern     = regexp.MustCompile(`(?i)(` + verificationLabels + `|following code)[^\p{Nd}\r\n]{0,40}([\p{Nd}]+)`)
	subjectPattern       = regexp.MustCompile(`(?i)(` + verificationSubjects + `)`)
)

// VerificationCode extracts a uniquely identified numeric verification code.
// Ambiguous messages are rejected instead of returning an arbitrary number.
func VerificationCode(text string) (string, error) {
	footer, footerErr := smsDomainCode(text)
	// A recognized footer must not hide a labeled candidate of another length.
	labeled, labelErr := verificationCode(text, codePattern, footerErr == nil)
	if errors.Is(labelErr, ErrAmbiguousCode) {
		return "", ErrAmbiguousCode
	}
	if errors.Is(labelErr, ErrUnsupportedCode) || errors.Is(footerErr, ErrUnsupportedCode) {
		return "", ErrUnsupportedCode
	}
	if errors.Is(labelErr, ErrUnsupportedFormat) || errors.Is(footerErr, ErrUnsupportedFormat) {
		return "", ErrUnsupportedFormat
	}
	if errors.Is(footerErr, ErrNoCode) {
		return labeled, labelErr
	}
	if footerErr != nil {
		return "", footerErr
	}
	if errors.Is(labelErr, ErrNoCode) {
		return footer, nil
	}
	if labelErr != nil {
		return "", labelErr
	}
	if labeled != footer {
		return "", ErrAmbiguousCode
	}
	return labeled, nil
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
	return verificationCode(subject+"\n"+body, pattern, false)
}

func verificationCode(text string, pattern *regexp.Regexp, rejectInvalidLength bool) (string, error) {
	var code string
	unsupported := false
	unsupportedFormat := false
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
		start := offset + match[4]
		end := offset + match[5]
		found := text[start:end]
		offset += match[1]
		if separatedDigitFollows(text[end:]) {
			unsupportedFormat = true
			continue
		}
		if wordBeforeDigits(text[labelEnd:start]) || wordAfterDigits(text[end:]) {
			unsupportedFormat = true
			continue
		}
		length := utf8.RuneCountInString(found)
		if length < 4 || length > 10 {
			if rejectInvalidLength {
				unsupportedFormat = true
			}
			continue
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
	if unsupportedFormat {
		return "", ErrUnsupportedFormat
	}
	if code == "" {
		return "", ErrNoCode
	}
	return code, nil
}

func wordBeforeDigits(text string) bool {
	for len(text) > 0 {
		r, size := utf8.DecodeLastRuneInString(text)
		if !isCodeJoiner(r) {
			return isLabelWordRune(r)
		}
		text = text[:len(text)-size]
	}
	return false
}

func wordAfterDigits(text string) bool {
	for _, r := range text {
		if !isCodeJoiner(r) {
			return isLabelWordRune(r)
		}
	}
	return false
}

func isCodeJoiner(r rune) bool {
	return unicode.Is(unicode.Cf, r) || strings.ContainsRune("-‐‑‒–−", r)
}

func isCodeLineBreak(r rune) bool {
	switch r {
	case '\r', '\n', '\v', '\f', '\u0085', '\u2028', '\u2029':
		return true
	}
	return false
}

// Treat nearby digit groups as ambiguous rather than returning the first group.
func separatedDigitFollows(text string) bool {
	separated := false
	for _, r := range text {
		if unicode.Is(unicode.Nd, r) {
			return separated
		}
		if isCodeLineBreak(r) {
			return false
		}
		if unicode.IsSpace(r) || unicode.IsMark(r) || isCodeJoiner(r) || strings.ContainsRune("/.,:", r) {
			separated = true
			continue
		}
		return false
	}
	return false
}

func validLabelBoundary(text string, start, end int) bool {
	if strings.HasPrefix(text[start:end], "رمز ") {
		return arabicLabelBoundary(text, start, end)
	}
	return englishLabelBoundary(text, start, end)
}

func arabicLabelBoundary(text string, start, end int) bool {
	if !labelSuffixBoundary(text, end) {
		return false
	}
	// Permit common attached Arabic prefixes without accepting an embedded label.
	prefixStart := start
	for count := 0; prefixStart > 0; count++ {
		previous, size := utf8.DecodeLastRuneInString(text[:prefixStart])
		if !isLabelWordRune(previous) {
			break
		}
		if count == 4 {
			return false
		}
		prefixStart -= size
	}
	prefix := text[prefixStart:start]
	if first, size := utf8.DecodeRuneInString(prefix); first == 'و' || first == 'ف' {
		prefix = prefix[size:]
	}
	switch prefix {
	case "", "ب", "ل", "ك", "ال", "بال", "كال", "لل":
		return true
	default:
		return false
	}
}

func englishLabelBoundary(text string, start, end int) bool {
	if start > 0 {
		previous, _ := utf8.DecodeLastRuneInString(text[:start])
		if isLabelWordRune(previous) {
			return false
		}
	}
	return labelSuffixBoundary(text, end)
}

func labelSuffixBoundary(text string, end int) bool {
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
