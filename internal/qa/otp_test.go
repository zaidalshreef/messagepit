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
		{"Arabic digits followed by a letter", "OTP: ١٢٣٤x", "", ErrNoCode},
		{"ASCII digits followed by an Arabic letter", "OTP: 1234س", "", ErrNoCode},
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
