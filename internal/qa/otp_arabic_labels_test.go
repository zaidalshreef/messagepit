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
