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
