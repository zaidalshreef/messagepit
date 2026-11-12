package transport

import (
	"context"
	"errors"
	"net"
	"testing"
)

func TestInspectionDialRejectsNonGlobalAddressesBeforeDial(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // The dialer cannot contact a network, including on a failed test.
	for _, address := range []string{"0.0.0.1:443", "100.64.0.1:443", "192.0.0.8:443", "198.18.0.1:443", "[::ffff:100.127.255.254]:443", "[64:ff9b::6440:101]:443", "[64:ff9b:1::1]:443", "[2001:db8::1]:443", "[2002:a00:1::1]:443", "[fec0::1]:443"} {
		t.Run(address, func(t *testing.T) {
			_, err := InspectionDialContext(&net.Dialer{}, false)(ctx, "tcp", address)
			if !errors.Is(err, ErrInternalAddress) {
				t.Fatalf("got %v, want internal-address rejection", err)
			}
			_, err = InspectionDialContext(&net.Dialer{}, true)(ctx, "tcp", address)
			if errors.Is(err, ErrInternalAddress) || !errors.Is(err, context.Canceled) {
				t.Fatalf("explicit internal opt-in returned %v, want canceled dial", err)
			}
		})
	}
}

func TestInspectionDialFailsClosedOnInvalidResolution(t *testing.T) {
	lookupFailure := errors.New("synthetic lookup failure")
	cases := []struct {
		name string
		ips  []net.IPAddr
		err  error
		want error
	}{
		{"lookup failure", nil, lookupFailure, lookupFailure},
		{"empty result", nil, nil, nil},
		{"invalid address", []net.IPAddr{{}}, nil, ErrInternalAddress},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dials := 0
			lookup := func(context.Context, string) ([]net.IPAddr, error) { return tc.ips, tc.err }
			dial := func(context.Context, string, string) (net.Conn, error) {
				dials++
				return nil, errors.New("unexpected dial")
			}
			_, err := inspectionDialContext(lookup, dial, false)(context.Background(), "tcp", "failure.invalid:443")
			if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) || dials != 0 {
				t.Fatalf("unexpected result: error=%v dials=%d", err, dials)
			}
		})
	}
}
