package qa

import (
	"errors"
	"testing"
)

func TestArabicVerificationLabels(t *testing.T) {
	for _, tc := range []struct {
		name, text, want string
		err              error
	}{
		{"login", "رمز الدخول: ٠٠٤٢٠١", "004201", nil},
		{"confirmation", "رمز التأكيد هو 004201", "004201", nil},
		{"authentication with prefix", "وبرمز المصادقة: ۰۰۴۲۰۱", "004201", nil},
		{"security", "رمز الأمان: 004201", "004201", nil},
		{"matching labels", "رمز الدخول: 004201؛ رمز التأكيد: ٠٠٤٢٠١", "004201", nil},
		{"conflicting labels", "رمز الدخول: 004201؛ رمز المصادقة: 987654", "", ErrAmbiguousCode},
		{"conflicting footer", "رمز التأكيد: 004201\n@example.test #987654", "", ErrAmbiguousCode},
		{"fragmented digits", "رمز الأمان: 004-201", "", ErrUnsupportedFormat},
		{"unsupported digits", "رمز الدخول: ००४२०१", "", ErrUnsupportedCode},
		{"embedded label", "يرمز الدخول للطلب 004201", "", ErrNoCode},
		{"label suffix", "رمز التأكيدات للطلب 004201", "", ErrNoCode},
		{"identifier suffix", "رمز الأمان_المرجعي 004201", "", ErrNoCode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := VerificationCode(tc.text)
			if got != tc.want || !errors.Is(err, tc.err) {
				t.Errorf("got %q, %v; want %q, %v", got, err, tc.want, tc.err)
			}
		})
	}
	code, err := EmailVerificationCode("رمز الدخول", "Use the following code: 004201")
	if code != "004201" || err != nil {
		t.Fatalf("Arabic subject did not establish verification context: %q, %v", code, err)
	}
}

func TestArabicLabelConnectorsDoNotPickUnrelatedNumbers(t *testing.T) {
	for _, tc := range []struct {
		name, text, want string
		err              error
	}{
		{"unrelated order number", "رمز الدخول سيتغير. رقم الطلب 123456", "", ErrNoCode},
		{"unrelated reference without period", "رمز الأمان غير متاح ورقم الطلب 123456", "", ErrNoCode},
		{"later valid label", "رمز الدخول سيتغير. رقم الطلب 123456؛ رمز التأكيد: 654321", "654321", nil},
		{"later valid label after order colon", "رمز الدخول سيتغير. رقم الطلب: 123456؛ OTP: 654321", "654321", nil},
		{"later valid label with no intervening number", "رمز الدخول سيتغير؛ رمز التأكيد: 654321", "654321", nil},
		{"later conflicting labels", "رمز الدخول سيتغير؛ رمز التأكيد: 654321؛ OTP: 987654", "", ErrAmbiguousCode},
		{"unsupported connector and footer", "رمز الدخول خلال دقيقتين: 123456\n@example.test #654321", "", ErrUnsupportedFormat},
		{"unsupported connector digits and footer", "رمز الأمان بكودك: ००४२०१\n@example.test #654321", "", ErrUnsupportedCode},
		{"later valid label matches footer", "رمز الدخول سيتغير؛ رمز التأكيد: 654321\n@example.test #654321", "654321", nil},
		{"later valid label conflicts with footer", "رمز الدخول سيتغير؛ رمز التأكيد: 654321\n@example.test #987654", "", ErrAmbiguousCode},
		{"unrelated alphanumeric reference before valid", "رمز الدخول سيتغير. رقم الطلب ABC123456؛ OTP: 654321", "654321", nil},
		{"alphanumeric code before valid", "رمز الدخول: ABC-123456؛ OTP: 654321", "", ErrUnsupportedFormat},
		{"punctuated alphanumeric code before valid", "رمز الدخول A.B123456؛ OTP: 654321", "", ErrUnsupportedFormat},
		{"spaced alphanumeric code before valid", "رمز الدخول: ABC 123456؛ OTP: 654321", "", ErrUnsupportedFormat},
		{"lowercase alphanumeric code before valid", "رمز الدخول: abc 123456؛ OTP: 654321", "", ErrUnsupportedFormat},
		{"alphanumeric code after valid", "OTP: 654321؛ رمز الدخول: ABC123456", "", ErrUnsupportedFormat},
		{"letters after code", "رمز التأكيد: 123456ABC؛ OTP: 654321", "", ErrUnsupportedFormat},
		{"unsupported digits before valid", "رمز الدخول: ००४२०१؛ OTP: 654321", "", ErrUnsupportedCode},
		{"unsupported connector digits before valid", "رمز الدخول بكودك: ००४२०१؛ OTP: 654321", "", ErrUnsupportedCode},
		{"unknown explicit candidate before valid", "رمز الدخول صالح لمدة دقيقة: 123456؛ OTP: 654321", "", ErrUnsupportedFormat},
		{"fragmented digits before valid", "رمز الأمان: 004-201؛ OTP: 654321", "", ErrUnsupportedFormat},
		{"natural owner and verb", "رمز الدخول الخاص بك هو: ٠٠٤٢٠١", "004201", nil},
		{"natural plural owner", "رمز التأكيد الخاص بكم هو 004201", "004201", nil},
		{"natural single use", "رمز المصادقة لمرة واحدة هو 004201", "004201", nil},
		{"natural following code", "رمز الأمان هو كالتالي: 004201", "004201", nil},
		{"direction marks", "رمز الدخول\u200f: \u200f٠٠٤٢٠١", "004201", nil},
		{"legacy label behavior", "رمز التحقق للطلب 123456", "123456", nil},
		{"legacy English behavior", "OTP for order 123456", "123456", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := VerificationCode(tc.text)
			if got != tc.want || !errors.Is(err, tc.err) {
				t.Errorf("got %q, %v; want %q, %v", got, err, tc.want, tc.err)
			}
		})
	}
}

func TestArabicLabelConnectorPreservesEmailFollowingCode(t *testing.T) {
	for _, tc := range []struct {
		body, want string
		err        error
	}{
		{"رمز الدخول سيتغير؛ following code: 654321", "654321", nil},
		{"رمز الدخول قادم following code: 654321", "654321", nil},
		{"رمز الدخول قادم following code: 654321؛ OTP: 987654", "", ErrAmbiguousCode},
		{"رمز الدخول قادم following code: ABC-123456", "", ErrUnsupportedFormat},
	} {
		got, err := EmailVerificationCode("رمز التأكيد", tc.body)
		if got != tc.want || !errors.Is(err, tc.err) {
			t.Errorf("body %q returned %q, %v; want %q, %v", tc.body, got, err, tc.want, tc.err)
		}
	}
}
