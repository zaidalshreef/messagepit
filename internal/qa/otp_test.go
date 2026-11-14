package qa

import (
	"errors"
	"testing"
)

func TestVerificationCode(t *testing.T) {
	for _, tc := range []struct {
		text, want string
		err        error
	}{
		{"Your verification code is 123456.", "123456", nil},
		{"Your OTP: 0123; OTP: 0123", "0123", nil},
		{"رمز التحقق هو 987654", "987654", nil},
		{"Order 123456 shipped", "", ErrNoCode},
		{"Verification code 123456 and OTP 987654", "", ErrAmbiguousCode},
		{"Your OTP is 12345678901", "", ErrNoCode},
	} {
		got, err := VerificationCode(tc.text)
		if got != tc.want || !errors.Is(err, tc.err) {
			t.Errorf("%q: got %q, %v; want %q, %v", tc.text, got, err, tc.want, tc.err)
		}
	}
}

func TestVerificationCodeWithArabicDigits(t *testing.T) {
	for _, tc := range []struct {
		name, text, want string
		err              error
	}{
		{"Arabic Indic and directional mark", "رمز التحقق هو \u200f٠١٢٣٤٥", "012345", nil},
		{"Eastern Arabic Indic", "Your OTP: ۰۱۲۳۴۵", "012345", nil},
		{"all Arabic Indic digits", "رمز التحقق: ٠١٢٣٤٥٦٧٨٩", "0123456789", nil},
		{"all Eastern Arabic Indic digits", "OTP: ۰۱۲۳۴۵۶۷۸۹", "0123456789", nil},
		{"mixed supported digits", "OTP: 0١۲٣٤۵", "012345", nil},
		{"same code in two scripts", "OTP: 012345; رمز التحقق: ٠١٢٣٤٥", "012345", nil},
		{"different codes in two scripts", "OTP: 123456; رمز التحقق: ٦٥٤٣٢١", "", ErrAmbiguousCode},
		{"eleven Arabic digits", "OTP: ١٢٣٤٥٦٧٨٩٠١", "", ErrNoCode},
		{"eleven mixed digits", "OTP: 1234567890١", "", ErrNoCode},
		{"three Arabic digits", "OTP: ١٢٣", "", ErrNoCode},
		{"Arabic digits followed by a letter", "OTP: ١٢٣٤x", "", ErrUnsupportedFormat},
		{"ASCII digits followed by an Arabic letter", "OTP: 1234س", "", ErrUnsupportedFormat},
		{"unlabelled Arabic digits", "Order ١٢٣٤٥٦ shipped", "", ErrNoCode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := VerificationCode(tc.text)
			if got != tc.want || !errors.Is(err, tc.err) {
				t.Errorf("got %q, %v; want %q, %v", got, err, tc.want, tc.err)
			}
		})
	}
}

func TestVerificationCodeRejectsUnsupportedDecimalDigits(t *testing.T) {
	for _, text := range []string{
		"OTP: १२३४५६",
		"OTP: 123456; OTP: १२३४५६",
		"OTP: १२३४५६; OTP: 123456",
		"OTP: 123४५६",
		"OTP: १२३४५६ and reference 789012",
	} {
		code, err := VerificationCode(text)
		if code != "" || err == nil || errors.Is(err, ErrNoCode) {
			t.Errorf("unsupported decimal digits returned %q, %v", code, err)
		}
	}
}

func TestVerificationCodeRejectsFragmentedCandidates(t *testing.T) {
	for _, tc := range []struct{ name, text string }{
		{"hyphen", "OTP: 1234-5678"},
		{"short first group", "OTP: 12-3456"},
		{"space", "OTP: 123 456"},
		{"punctuation", "OTP: 1234,5678"},
		{"spaces after punctuation", "OTP: 1234. 5678"},
		{"right-to-left mark", "رمز التحقق: ١٢٣٤\u200f٥٦٧٨"},
		{"zero-width joiner", "OTP: 1234\u200d5678"},
		{"combining mark", "OTP: 1234\u034f5678"},
		{"fragment before valid", "OTP: 1234-5678; OTP: 654321"},
		{"valid before fragment", "OTP: 654321; OTP: 1234-5678"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, err := VerificationCode(tc.text)
			if code != "" || !errors.Is(err, ErrUnsupportedFormat) {
				t.Errorf("fragmented candidate returned %q, %v", code, err)
			}
		})
	}
}

func TestVerificationCodeDoesNotReturnPartOfAnAlphanumericCandidate(t *testing.T) {
	for _, text := range []string{
		"OTP: ABC1234", "OTP: 1234ABC", "OTP: ABC-1234", "OTP: 1234-ABC",
		"OTP: ABC\u200f1234", "OTP: 1234\u200fABC",
	} {
		code, err := VerificationCode(text)
		if code != "" || !errors.Is(err, ErrUnsupportedFormat) {
			t.Errorf("alphanumeric candidate returned %q, %v", code, err)
		}
	}
	for _, text := range []string{
		"OTP: ABC1234; OTP: 654321", "OTP: 1234ABC; OTP: 654321", "OTP: 654321; OTP: 1234ABC",
		"OTP: ABC-1234; OTP: 654321", "OTP: 1234-ABC; OTP: 654321",
	} {
		code, err := VerificationCode(text)
		if code != "" || !errors.Is(err, ErrUnsupportedFormat) {
			t.Errorf("an alphanumeric candidate was ignored: %q, %v", code, err)
		}
	}
}

func TestVerificationCodeRetainsOrdinaryBoundaries(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"OTP: 004201 expires in 5 minutes", "004201"},
		{"OTP: \u200f٠٠٤٢٠١", "004201"},
		{"OTP: 004201\n2026", "004201"},
		{"OTP: 004201; 5 minutes", "004201"},
		{"OTP: 004201.", "004201"},
	} {
		code, err := VerificationCode(tc.text)
		if code != tc.want || err != nil {
			t.Errorf("%q: got %q, %v; want %q", tc.text, code, err, tc.want)
		}
	}
}

func TestVerificationCodeRequiresEnglishLabelBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, text, want string
		err              error
	}{
		{"embedded in word", "Hotpot order 123456", "", ErrNoCode},
		{"label suffix", "OTPology reference 123456", "", ErrNoCode},
		{"identifier", "customer_otp_ref 123456", "", ErrNoCode},
		{"unicode prefix", "سOTP: 123456", "", ErrNoCode},
		{"combining mark prefix", "a\u0301OTP: 123456", "", ErrNoCode},
		{"invalid label before valid", "Hotpot order 123456; OTP: 654321", "654321", nil},
		{"invalid suffix before valid", "OTPology 123456; verification code: 654321", "654321", nil},
		{"compact OTP", "OTP123456", "123456", nil},
		{"time-based OTP", "TOTP: ٠١٢٣٤٥", "012345", nil},
		{"counter-based OTP", "HOTP: 987654", "987654", nil},
		{"Arabic attached preposition", "استخدم برمز التحقق: ٠١٢٣٤٥", "012345", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := VerificationCode(tc.text)
			if got != tc.want || !errors.Is(err, tc.err) {
				t.Errorf("got %q, %v; want %q, %v", got, err, tc.want, tc.err)
			}
		})
	}
}

func TestVerificationCodeRequiresArabicLabelBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, text, want string
		err              error
	}{
		{"plain", "رمز التحقق: ٠١٢٣٤٥", "012345", nil},
		{"attached preposition", "استخدم برمز التحقق: ٠١٢٣٤٥", "012345", nil},
		{"attached conjunction", "ورمز التحقق: ٠١٢٣٤٥", "012345", nil},
		{"combined prefix", "وبرمز التحقق: ٠١٢٣٤٥", "012345", nil},
		{"compact code", "رمز التحقق٠١٢٣٤٥", "012345", nil},
		{"embedded in Arabic word", "يرمز التحقق للطلب 123456", "", ErrNoCode},
		{"embedded after Latin letter", "xرمز التحقق للطلب 123456", "", ErrNoCode},
		{"embedded after digit", "7رمز التحقق للطلب 123456", "", ErrNoCode},
		{"label suffix", "رمز التحققات للطلب 123456", "", ErrNoCode},
		{"identifier suffix", "رمز التحقق_المرجعي 123456", "", ErrNoCode},
		{"bad label before valid", "يرمز التحقق للطلب 123456؛ رمز التحقق: 654321", "654321", nil},
		{"distinct valid labels", "OTP: 123456؛ ورمز التحقق: 654321", "", ErrAmbiguousCode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := VerificationCode(tc.text)
			if got != tc.want || !errors.Is(err, tc.err) {
				t.Errorf("got %q, %v; want %q, %v", got, err, tc.want, tc.err)
			}
		})
	}
}

func TestEmailVerificationCodeUsesSubjectContext(t *testing.T) {
	for _, tc := range []struct {
		name, subject, body, want string
		err                       error
	}{
		{"Senaei email", "Senaei One-time Password", "Please use the following code to complete your request: 004201", "004201", nil},
		{"Senaei four-digit email", "Senaei One-time Password", "Please use the following code to complete your request: 0042", "0042", nil},
		{"one-time code subject", "Your one-time code", "Please use the following code: 004201", "004201", nil},
		{"Arabic subject", "رمز التحقق", "Please use the following code: ٠٠٤٢٠١", "004201", nil},
		{"Arabic subject with attached prefix", "برمز التحقق", "Please use the following code: ٠٠٤٢٠١", "004201", nil},
		{"Arabic label inside subject word", "يرمز التحقق للطلب", "Please use the following code: 004201", "", ErrNoCode},
		{"Arabic label with subject suffix", "رمز التحققات للطلب", "Please use the following code: 004201", "", ErrNoCode},
		{"one-time offer is not context", "One-time offer", "Use the following code: 004201", "", ErrNoCode},
		{"no subject context", "Order update", "Please use the following code: 004201", "", ErrNoCode},
		{"false subject context", "Hotpot order", "Please use the following code: 004201", "", ErrNoCode},
		{"valid subject after false label", "Hotpot OTP request", "Please use the following code: 004201", "004201", nil},
		{"unrelated number", "Senaei One-time Password", "Order number: 004201", "", ErrNoCode},
		{"different codes", "Senaei One-time Password", "Please use the following code: 004201. OTP: 987654", "", ErrAmbiguousCode},
		{"unsupported digits", "Senaei One-time Password", "Please use the following code: ००४२०१. OTP: 004201", "", ErrUnsupportedCode},
		{"fragmented following code", "Senaei One-time Password", "Please use the following code: 004-201", "", ErrUnsupportedFormat},
		{"fragmented Arabic following code", "رمز التحقق", "Please use the following code: ٠٠٤\u200f٢٠١", "", ErrUnsupportedFormat},
		{"normal code without context", "Order update", "OTP: 004201", "004201", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := EmailVerificationCode(tc.subject, tc.body)
			if got != tc.want || !errors.Is(err, tc.err) {
				t.Errorf("got %q, %v; want %q, %v", got, err, tc.want, tc.err)
			}
		})
	}
	if got, err := VerificationCode("Please use the following code: 004201"); got != "" || !errors.Is(err, ErrNoCode) {
		t.Fatal("generic SMS text was treated as an OTP")
	}
}
