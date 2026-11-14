package qa

import (
	"errors"
	"testing"
)

func TestSMSOriginBoundVerificationCode(t *testing.T) {
	for _, tc := range []struct {
		name, text, want string
		err              error
	}{
		{"footer only", "@example.test #004201", "004201", nil},
		{"human text first", "004201 is your Example code.\n\n@example.test #004201", "004201", nil},
		{"CRLF", "Use your code.\r\n@example.test #004201", "004201", nil},
		{"Arabic digits", "@example.test #٠٠٤٢٠١", "004201", nil},
		{"embedded web host", "@example.test #004201 @login.example.test", "004201", nil},
		{"embedded app host", "@example.test #004201 %login.example.test", "004201", nil},
		{"minimum length", "@localhost #0001", "0001", nil},
		{"maximum length", "@xn--example-9d0a.test #٠١٢٣٤٥٦٧٨٩", "0123456789", nil},
		{"same labeled value", "OTP: 004201\n@example.test #٠٠٤٢٠١", "004201", nil},
		{"different labeled value", "OTP: 004201\n@example.test #987654", "", ErrAmbiguousCode},
		{"short labeled candidate", "OTP: 123\n@example.test #004201", "", ErrUnsupportedFormat},
		{"long labeled candidate", "OTP: 12345678901\n@example.test #004201", "", ErrUnsupportedFormat},
		{"short label without footer", "OTP: 123", "", ErrNoCode},
		{"unsupported digits", "OTP: 004201\n@example.test #००४२०१", "", ErrUnsupportedCode},
		{"alphanumeric footer", "OTP: 004201\n@example.test #ABC123", "", ErrUnsupportedFormat},
		{"fragmented footer", "OTP: 004201\n@example.test #004-201", "", ErrUnsupportedFormat},
		{"short footer", "OTP: 004201\n@example.test #123", "", ErrUnsupportedFormat},
		{"long footer", "OTP: 004201\n@example.test #12345678901", "", ErrUnsupportedFormat},
		{"double separator", "OTP: 004201\n@example.test  #987654", "", ErrUnsupportedFormat},
		{"space before footer", "OTP: 004201\n @example.test #987654", "", ErrUnsupportedFormat},
		{"tab before footer", "OTP: 004201\n\t@example.test #987654", "", ErrUnsupportedFormat},
		{"unicode space before footer", "OTP: 004201\n\u00a0@example.test #987654", "", ErrUnsupportedFormat},
		{"direction mark before footer", "OTP: 004201\n\u200f@example.test #987654", "", ErrUnsupportedFormat},
		{"combining mark before footer", "OTP: 004201\n\u034f@example.test #987654", "", ErrUnsupportedFormat},
		{"missing code marker", "OTP: 004201\n@example.test 987654", "", ErrUnsupportedFormat},
		{"missing marker and tab", "OTP: 004201\n@example.test\t٩٨٧٦٥٤", "", ErrUnsupportedFormat},
		{"missing marker and unicode space", "OTP: 004201\n@example.test\u00a0987654", "", ErrUnsupportedFormat},
		{"unicode line separator", "OTP: 004201\u2028@example.test #987654", "", ErrUnsupportedFormat},
		{"unicode line separator without label", "Your code\u2028@example.test #004201", "", ErrUnsupportedFormat},
		{"scheme in host", "OTP: 004201\n@https://example.test #987654", "", ErrUnsupportedFormat},
		{"port in host", "OTP: 004201\n@example.test:8080 #987654", "", ErrUnsupportedFormat},
		{"invalid embedded host", "OTP: 004201\n@example.test #004201 @bad..test", "", ErrUnsupportedFormat},
		{"trailing text", "OTP: 004201\n@example.test #987654 comment", "", ErrUnsupportedFormat},
		{"trailing line", "OTP: 004201\n@example.test #987654\nsignature", "", ErrUnsupportedFormat},
		{"trailing newline", "OTP: 004201\n@example.test #987654\n", "", ErrUnsupportedFormat},
		{"embedded in text", "Contact @example.test #004201", "", ErrNoCode},
		{"non-final marker", "@example.test #004201\nother", "", ErrUnsupportedFormat},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := VerificationCode(tc.text)
			if got != tc.want || !errors.Is(err, tc.err) {
				t.Fatalf("got %q, %v; want %q, %v", got, err, tc.want, tc.err)
			}
		})
	}
}

func TestSMSDomainFooterDoesNotChangeEmailExtraction(t *testing.T) {
	code, err := EmailVerificationCode("Verification code", "OTP: 004201\n@example.test #987654")
	if err != nil || code != "004201" {
		t.Fatal("SMS-only footer handling changed email extraction")
	}
}
