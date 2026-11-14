package mailaddress

import (
	"net/mail"
	"testing"
)

func TestKeyPreservesParsedLocalPart(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		same bool
	}{
		{"User@example.test", "user@example.test", false},
		{"User@EXAMPLE.test", "User@example.test", true},
		{"σ@example.test", "ς@example.test", false},
		{`"User@tag"@EXAMPLE.test`, `"User@tag"@example.test`, true},
		{`"User@tag"@example.test`, `"user@tag"@example.test`, false},
		{`"User"@example.test`, `User@EXAMPLE.test`, true},
		{"user@ÉXAMPLE.test", "user@éxample.test", false},
	} {
		left, err := mail.ParseAddress(tc.a)
		if err != nil {
			t.Fatal(err)
		}
		right, err := mail.ParseAddress(tc.b)
		if err != nil {
			t.Fatal(err)
		}
		if got := Key(left.Address) == Key(right.Address); got != tc.same {
			t.Errorf("Key(%q) == Key(%q) = %t", tc.a, tc.b, got)
		}
	}
}
