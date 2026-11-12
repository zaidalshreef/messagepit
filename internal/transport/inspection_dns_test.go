package transport

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// localDNS serves only synthetic responses over loopback; no public DNS or
// target is contacted. The callback selects A records for each A query.
func localDNS(t *testing.T, answers func(int32) [][4]byte, ipv6 [][16]byte) (*net.Resolver, *atomic.Int32) {
	t.Helper()
	server, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var queries atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		for {
			n, peer, err := server.ReadFrom(buf)
			if err != nil {
				return
			}
			var parser dnsmessage.Parser
			header, err := parser.Start(buf[:n])
			if err != nil {
				continue
			}
			question, err := parser.Question()
			if err != nil {
				continue
			}
			response := dnsmessage.Message{
				Header:    dnsmessage.Header{ID: header.ID, Response: true, RecursionAvailable: true},
				Questions: []dnsmessage.Question{question},
			}
			if question.Type == dnsmessage.TypeA {
				for _, address := range answers(queries.Add(1)) {
					response.Answers = append(response.Answers, dnsmessage.Resource{
						Header: dnsmessage.ResourceHeader{Name: question.Name, Class: dnsmessage.ClassINET},
						Body:   &dnsmessage.AResource{A: address},
					})
				}
			}
			if question.Type == dnsmessage.TypeAAAA {
				for _, address := range ipv6 {
					response.Answers = append(response.Answers, dnsmessage.Resource{
						Header: dnsmessage.ResourceHeader{Name: question.Name, Class: dnsmessage.ClassINET},
						Body:   &dnsmessage.AAAAResource{AAAA: address},
					})
				}
			}
			packet, err := response.Pack()
			if err == nil {
				_, _ = server.WriteTo(packet, peer)
			}
		}
	}()
	t.Cleanup(func() {
		_ = server.Close()
		<-done
	})
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "udp4", server.LocalAddr().String())
		},
	}
	return resolver, &queries
}

func TestInspectionDialRejectsMixedDNSAnswers(t *testing.T) {
	cases := []struct {
		name string
		ipv4 [][4]byte
		ipv6 [][16]byte
	}{
		{"IPv4", [][4]byte{{8, 8, 8, 8}, {127, 0, 0, 1}}, nil},
		{"IPv4 and IPv6", [][4]byte{{8, 8, 8, 8}}, [][16]byte{{0xfd, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}}},
	}
	for _, tc := range cases {
		for _, publicFirst := range []bool{true, false} {
			t.Run(tc.name+"/"+map[bool]string{true: "public first", false: "private first"}[publicFirst], func(t *testing.T) {
				resolver, _ := localDNS(t, func(int32) [][4]byte { return tc.ipv4 }, tc.ipv6)
				lookup := func(ctx context.Context, host string) ([]net.IPAddr, error) {
					ips, err := resolver.LookupIPAddr(ctx, host)
					if err != nil {
						return nil, err
					}
					if len(ips) != 2 {
						return nil, errors.New("synthetic DNS did not return both addresses")
					}
					// Resolvers may sort addresses; exercise both orders explicitly.
					if (ips[0].IP.IsLoopback() || ips[0].IP.IsPrivate()) == publicFirst {
						ips[0], ips[1] = ips[1], ips[0]
					}
					return ips, nil
				}
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				dials := 0
				dial := func(context.Context, string, string) (net.Conn, error) {
					dials++
					return nil, errors.New("unexpected dial")
				}
				_, err := inspectionDialContext(lookup, dial, false)(ctx, "tcp", "mixed.invalid.:443")
				if !errors.Is(err, ErrInternalAddress) || dials != 0 {
					t.Fatalf("mixed DNS results: error=%v dials=%d", err, dials)
				}
			})
		}
	}
}

func TestInspectionDialPinsResolvedAddressDuringDNSRebinding(t *testing.T) {
	resolver, queries := localDNS(t, func(n int32) [][4]byte {
		if n == 1 {
			return [][4]byte{{8, 8, 8, 8}}
		}
		return [][4]byte{{127, 0, 0, 1}}
	}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stopped := errors.New("synthetic dial stopped")
	address := ""
	dial := func(_ context.Context, _ string, target string) (net.Conn, error) {
		address = target
		return nil, stopped
	}
	_, err := inspectionDialContext(resolver.LookupIPAddr, dial, false)(ctx, "tcp", "rebind.invalid.:443")
	if !errors.Is(err, stopped) || address != "8.8.8.8:443" || queries.Load() != 1 {
		t.Fatalf("dial did not use the first checked address: error=%v address=%s queries=%d", err, address, queries.Load())
	}
	// A later DNS lookup really does return a different, internal address.
	second, err := resolver.LookupIPAddr(ctx, "rebind.invalid.")
	if err != nil || len(second) != 1 || !second[0].IP.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Fatalf("synthetic rebinding did not occur: addresses=%v error=%v", second, err)
	}
}

func TestInspectionDialChecksRedirectDestination(t *testing.T) {
	var privateHits atomic.Int32
	private := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		privateHits.Add(1)
	}))
	defer private.Close()
	public := httptest.NewServer(http.RedirectHandler(private.URL, http.StatusFound))
	defer public.Close()

	lookup := func(_ context.Context, host string) ([]net.IPAddr, error) {
		switch host {
		case "public.invalid":
			return []net.IPAddr{{IP: net.IPv4(8, 8, 8, 8)}}, nil
		case "127.0.0.1":
			return []net.IPAddr{{IP: net.IPv4(127, 0, 0, 1)}}, nil
		default:
			return nil, errors.New("unexpected synthetic hostname")
		}
	}
	dials := 0
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		dials++
		if address != "8.8.8.8:80" {
			return nil, errors.New("unexpected synthetic destination")
		}
		return (&net.Dialer{}).DialContext(ctx, network, public.Listener.Addr().String())
	}
	transport := &http.Transport{DialContext: inspectionDialContext(lookup, dial, false)}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	_, err := client.Get("http://public.invalid/")
	if !errors.Is(err, ErrInternalAddress) || dials != 1 || privateHits.Load() != 0 {
		t.Fatalf("redirect was not blocked: error=%v dials=%d private hits=%d", err, dials, privateHits.Load())
	}
}
