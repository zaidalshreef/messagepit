package qa

import (
	"errors"
	"testing"
)

func TestVerificationCodeStopsAtStatementBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, text, want string
		err              error
	}{
		{"english period", "Your OTP expired. Order number: 123456", "", ErrNoCode},
		{"arabic period", "رمز التحقق سيتغير. رقم الطلب 123456", "", ErrNoCode},
		{"english semicolon", "OTP expired; order: 123456", "", ErrNoCode},
		{"arabic semicolon", "رمز التحقق منتهي؛ رقم الطلب 123456", "", ErrNoCode},
		{"question mark", "OTP expired؟ Order 123456", "", ErrNoCode},
		{"unicode line separator", "OTP expired\u2028Order 123456", "", ErrNoCode},
		{"direction mark after stop", "OTP expired.\u200f Order 123456", "", ErrNoCode},
		{"later valid code", "OTP expired. Order 123456; OTP: ٠٠٤٢٠١", "004201", nil},
		{"later valid after unrelated unsupported digits", "OTP expired. Order १२३४५६; OTP: 004201", "004201", nil},
		{"later label without preceding number", "OTP expired. OTP: 004201", "004201", nil},
		{"later conflict", "OTP expired. OTP: 004201; verification code: 987654", "", ErrAmbiguousCode},
		{"earlier valid code", "OTP: 004201; verification code expired. Order 123456", "004201", nil},
		{"dotted domain", "OTP for demo.example.test is 004201", "004201", nil},
		{"ordinary arabic", "رمز التحقق هو ٠٠٤٢٠١", "004201", nil},
		{"footer after unrelated number", "OTP expired. Order 123456\n@example.test #004201", "004201", nil},
		{"later code conflicts with footer", "OTP expired. OTP: 004201\n@example.test #987654", "", ErrAmbiguousCode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := VerificationCode(tc.text)
			if got != tc.want || !errors.Is(err, tc.err) {
				t.Errorf("got %q, %v; want %q, %v", got, err, tc.want, tc.err)
			}
		})
	}
}

func TestEmailVerificationCodeStopsAtStatementBoundary(t *testing.T) {
	for _, tc := range []struct {
		body, want string
		err        error
	}{
		{"The following code expired. Order: 123456", "", ErrNoCode},
		{"The following code expired. Order: 123456; OTP: 004201", "004201", nil},
		{"The following code: 004201", "004201", nil},
	} {
		got, err := EmailVerificationCode("Verification code", tc.body)
		if got != tc.want || !errors.Is(err, tc.err) {
			t.Errorf("got %q, %v; want %q, %v", got, err, tc.want, tc.err)
		}
	}
}
