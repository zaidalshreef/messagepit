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
		{"192.0.0.1", true},
		{"192.0.0.8", true},
		{"192.0.0.9", false},
		{"192.0.0.10", false},
		{"192.0.0.11", true},
		{"192.0.0.170", true},
		{"192.0.0.171", true},
		{"192.0.1.1", false},
		{"192.0.2.1", true},
		{"192.31.196.1", false},
		{"192.52.193.1", false},
		{"192.88.99.2", true},
		{"192.88.99.3", false},
		{"192.175.48.1", false},
		{"198.51.100.1", true},
		{"203.0.113.1", true},
		{"::ffff:100.64.1.1", true},
		{"::ffff:198.18.0.1", true},
		{"::ffff:192.0.0.9", false},
		{"64:ff9b::6440:101", true},
		{"64:ff9b::a00:1", true},
		{"64:ff9b::7f00:1", true},
		{"64:ff9b::a9fe:a9fe", true},
		{"64:ff9b::e000:1", true},
		{"64:ff9b::c612:1", true},
		{"64:ff9b::c000:8", true},
		{"64:ff9b::c000:9", false},
		{"64:ff9b::808:808", false},
		{"64:ff9b:1::1", true},
		{"64:ff9b:1:ffff::1", true},
		{"64:ff9b:2::1", false},
		{"::8.8.8.8", true},
		{"100::1", true},
		{"100:0:0:1::1", true},
		{"2001::1", true},
		{"2001:1::1", false},
		{"2001:1::2", false},
		{"2001:1::3", false},
		{"2001:1::4", true},
		{"2001:2::1", true},
		{"2001:3::1", false},
		{"2001:3:ffff:ffff:ffff:ffff:ffff:ffff", false},
		{"2001:4:111::1", true},
		{"2001:4:112::1", false},
		{"2001:4:113::1", true},
		{"2001:1f::1", true},
		{"2001:20::1", false},
		{"2001:2f:ffff:ffff:ffff:ffff:ffff:ffff", false},
		{"2001:30::1", false},
		{"2001:40::1", true},
		{"2001:db8::1", true},
		{"2002:a00:1::1", true},
		{"2002:6440:101::1", true},
		{"2002:a9fe:a9fe::1", true},
		{"2002:c000:8::1", true},
		{"2002:c000:9::1", false},
		{"2002:808:808::1", false},
		{"2620:4f:8000::1", false},
		{"3fff::1", true},
		{"5f00::1", true},
		{"fec0::1", true},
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
