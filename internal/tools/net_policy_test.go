package tools

import (
	"net"
	"testing"
)

func TestInternalIPBlocksSelectedNonGlobalRangesAndMappedForms(t *testing.T) {
	if !IsInternalIP(nil) {
		t.Fatal("invalid IP must not be treated as an allowed destination")
	}
	cases := []struct {
		address string
		blocked bool
	}{
		{"100.63.255.255", false},
		{"0.0.0.1", true},
		{"0.255.255.255", true},
		{"1.0.0.1", false},
		{"100.64.0.0", true},
		{"100.100.1.2", true},
		{"100.127.255.255", true},
		{"100.128.0.0", false},
		{"::ffff:100.64.1.1", true},
		{"::ffff:198.18.0.1", true},
		{"64:ff9b::6440:101", true},
		{"64:ff9b::a00:1", true},
		{"64:ff9b::7f00:1", true},
		{"64:ff9b::a9fe:a9fe", true},
		{"64:ff9b::e000:1", true},
		{"64:ff9b::c612:1", true},
		{"64:ff9b::808:808", false},
		{"64:ff9b:1::1", true},
		{"64:ff9b:1:ffff::1", true},
		{"64:ff9b:2::1", false},
		{"198.18.0.1", true},
		{"198.19.255.255", true},
		{"198.20.0.1", false},
		{"240.0.0.1", true},
		{"255.255.255.255", true},
		{"127.0.0.1", true},
		{"10.0.0.1", true},
		{"fd00::1", true},
		{"8.8.8.8", false},
		{"2606:4700:4700::1111", false},
	}
	for _, tc := range cases {
		t.Run(tc.address, func(t *testing.T) {
			ip := net.ParseIP(tc.address)
			if ip == nil {
				t.Fatal("invalid test address")
			}
			if got := IsInternalIP(ip); got != tc.blocked {
				t.Fatalf("address blocked=%v, want %v", got, tc.blocked)
			}
		})
	}
}
