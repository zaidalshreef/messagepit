package callbackpolicy

import (
	"context"
	"net"
	"net/http"
)

// Transport rechecks the approved destination before and after resolving it.
// It never uses a proxy and limits the receiver's response headers.
func Transport(authorize func(context.Context) (Destination, error)) *http.Transport {
	return &http.Transport{
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 64 << 10,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			destination, err := authorize(ctx)
			if err != nil {
				return nil, err
			}
			return destination.DialContextRechecked(ctx, network, address, authorize)
		},
	}
}
