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
	labelPattern         = regexp.MustCompile(`(?i)(?:` + verificationLabels + `)`)
	emailLabelPattern    = regexp.MustCompile(`(?i)(?:` + verificationLabels + `|following code)`)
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
		label, connector := text[labelStart:labelEnd], text[labelEnd:start]
		if crossesVerificationStatement(connector) {
			// A later number belongs to another statement. Start searching again
			// after this label so a subsequent label can still identify a code.
			_, size := utf8.DecodeRuneInString(text[labelStart:])
			offset = labelStart + size
			continue
		}
		if strings.HasPrefix(label, "رمز ") && label != "رمز التحقق" && !validArabicCodeConnector(connector) {
			if containsVerificationLabel(text, labelEnd, start, pattern == emailCodePattern) {
				// Do not consume a later recognized label and its code.
				_, size := utf8.DecodeRuneInString(text[labelStart:])
				offset = labelStart + size
				continue
			}
			_, supported := normalizeCode(found)
			length := utf8.RuneCountInString(found)
			if !supported && length >= 4 && length <= 10 {
				unsupported = true
				offset += match[1]
			} else if rejectInvalidLength || likelyArabicAlphanumericCode(connector) || explicitArabicCodeConnector(connector) {
				// A possible code with an unsupported format must not be hidden
				// by a later code or an origin-bound footer.
				unsupportedFormat = true
				offset += match[1]
			} else {
				_, size := utf8.DecodeRuneInString(text[labelStart:])
				offset = labelStart + size
			}
			continue
		}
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

func crossesVerificationStatement(connector string) bool {
	afterPeriod := false
	for _, r := range connector {
		if isCodeLineBreak(r) || strings.ContainsRune("!?؟;؛", r) {
			return true
		}
		if r == '.' {
			afterPeriod = true
			continue
		}
		if afterPeriod {
			if unicode.Is(unicode.Cf, r) || unicode.IsMark(r) {
				continue
			}
			if unicode.IsSpace(r) {
				return true
			}
			afterPeriod = false
		}
	}
	return false
}

func explicitArabicCodeConnector(connector string) bool {
	// A colon commonly introduces the code, but a sentence boundary before it
	// suggests the number belongs to a different statement.
	hasColon := false
	for _, r := range connector {
		if isCodeLineBreak(r) || strings.ContainsRune(".؛;!?؟", r) {
			return false
		}
		if r == ':' || r == '：' {
			hasColon = true
		}
	}
	return hasColon
}

func containsVerificationLabel(text string, start, end int, emailContext bool) bool {
	labels := labelPattern
	if emailContext {
		labels = emailLabelPattern
	}
	for start < end {
		match := labels.FindStringIndex(text[start:end])
		if match == nil {
			return false
		}
		first, last := start+match[0], start+match[1]
		if validLabelBoundary(text, first, last) {
			return true
		}
		_, size := utf8.DecodeRuneInString(text[first:])
		start = first + size
	}
	return false
}

// Additional Arabic labels need a direct, recognizable connection to the
// number; otherwise a later order or account number can be mistaken for a code.
func validArabicCodeConnector(value string) bool {
	var words strings.Builder
	for _, r := range value {
		switch {
		case isCodeLineBreak(r):
			return false
		case unicode.Is(unicode.Cf, r):
		case unicode.IsSpace(r) || strings.ContainsRune(":：=()[]،-‐‑‒–−", r):
			words.WriteByte(' ')
		case unicode.IsLetter(r) || unicode.IsMark(r):
			words.WriteRune(r)
		default:
			return false
		}
	}
	switch strings.Join(strings.Fields(words.String()), " ") {
	case "", "هو", "هي", "الخاص بك", "الخاص بك هو", "الخاص بكم", "الخاص بكم هو",
		"الخاصة بك", "الخاصة بك هي", "الخاصة بكم", "الخاصة بكم هي", "المؤقت", "المؤقت هو",
		"لمرة واحدة", "لمرة واحدة هو", "هو التالي", "هو الآتي", "التالي", "الآتي", "كالتالي", "كالآتي", "هو كالتالي", "هو كالآتي":
		return true
	default:
		return false
	}
}

// Retain unsupported-format handling for a likely alphanumeric code directly
// after an otherwise valid connector, including a separated ASCII prefix.
func likelyArabicAlphanumericCode(connector string) bool {
	runes := []rune(connector)
	end := len(runes)
	for end > 0 && (unicode.IsSpace(runes[end-1]) || isCodeJoiner(runes[end-1])) {
		end--
	}
	start := end
	for start > 0 && (isLabelWordRune(runes[start-1]) || isCodeJoiner(runes[start-1]) || strings.ContainsRune("./", runes[start-1])) {
		start--
	}
	if start == end || !validArabicCodeConnector(string(runes[:start])) {
		return false
	}
	if wordBeforeDigits(connector) {
		return true
	}
	for _, r := range runes[start:end] {
		if (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') {
			return false
		}
	}
	return true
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
