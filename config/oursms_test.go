package config

import (
	"strings"
	"testing"
)

func TestOurSMSBindValidation(t *testing.T) {
	resetAuthentication(t)
	previous, previousLocal := OurSMSListen, LocalAuth
	LocalAuth = false
	t.Cleanup(func() { OurSMSListen, LocalAuth = previous, previousLocal })
	for _, test := range []struct {
		address string
		valid   bool
	}{
		{"", true},
		{"127.0.0.1:8201", true},
		{"not-a-bind-address", false},
	} {
		OurSMSListen = test.address
		err := VerifyConfig()
		if test.valid && err != nil {
			t.Fatalf("valid adapter bind was rejected: %v", err)
		}
		if !test.valid && (err == nil || !strings.Contains(err.Error(), "[oursms]")) {
			t.Fatalf("invalid adapter bind was accepted: %v", err)
		}
	}
}
