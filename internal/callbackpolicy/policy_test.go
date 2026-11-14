package callbackpolicy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePolicy(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "callbacks.json")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPolicyRequiresExactEnvironmentAndURL(t *testing.T) {
	path := writePolicy(t, `{"targets":[{"environment_id":"env-a","url":"http://receiver.test:8123/status?case=one","allowed_ips":["127.0.0.1/32"]},{"environment_id":"env-a","url":"http://other.test/status","allowed_ips":["10.1.2.3/32"]}]}`)
	policy, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := policy.Destination("env-a", "http://receiver.test:8123/status?case=one"); !ok {
		t.Fatal("approved destination was rejected")
	}
	if _, ok := policy.Destination("env-a", "http://other.test/status"); !ok {
		t.Fatal("a second approved destination in the environment was rejected")
	}
	for _, tc := range []struct{ environment, url string }{
		{"env-b", "http://receiver.test:8123/status?case=one"},
		{"env-a", "http://receiver.test:8123/status?case=two"},
		{"env-a", "http://receiver.test:8123/other"},
	} {
		if _, ok := policy.Destination(tc.environment, tc.url); ok {
			t.Fatalf("unexpected approval for %+v", tc)
		}
	}
}

func TestPolicyListsOnlyEnvironmentDestinationsInStableOrder(t *testing.T) {
	path := writePolicy(t, `{"targets":[{"environment_id":"env-a","url":"http://z.test/events","allowed_ips":["127.0.0.1/32"]},{"environment_id":"env-b","url":"http://other.test/events","allowed_ips":["127.0.0.1/32"]},{"environment_id":"env-a","url":"http://a.test/events","allowed_ips":["127.0.0.1/32"]}]}`)
	policy, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	urls := policy.EnvironmentURLs("env-a")
	if len(urls) != 2 || urls[0] != "http://a.test/events" || urls[1] != "http://z.test/events" {
		t.Fatalf("wrong environment destinations: %v", urls)
	}
	if urls := policy.EnvironmentURLs("missing"); len(urls) != 0 {
		t.Fatalf("unknown environment received %d destinations", len(urls))
	}
}

func TestPolicyRejectsInvalidConfiguration(t *testing.T) {
	for _, content := range []string{
		`null`,
		`{}`,
		`{"targets":[{"environment_id":"a","url":"http://user:secret@host/path","allowed_ips":["127.0.0.1/32"]}]}`,
		`{"targets":[{"environment_id":"a","url":"http://host/path#fragment","allowed_ips":["127.0.0.1/32"]}]}`,
		`{"targets":[{"environment_id":"a","url":"file:///etc/passwd","allowed_ips":["127.0.0.1/32"]}]}`,
		`{"targets":[{"environment_id":"a","url":"http://host/","allowed_ips":[]}]}`,
		`{"targets":[{"environment_id":"a","url":"http://host/","allowed_ips":["invalid"]}]}`,
		`{"targets":[{"environment_id":"a","url":"http://host/","allowed_ips":["127.0.0.1/32"]},{"environment_id":"a","url":"http://host/","allowed_ips":["10.0.0.0/8"]}]}`,
		`{"targets":[],"unexpected":true}`,
		`{"targets":[]} {"targets":[]}`,
		strings.Repeat(" ", 65537),
	} {
		if _, err := Load(writePolicy(t, content)); err == nil {
			t.Fatalf("accepted invalid policy %q", content[:min(len(content), 100)])
		}
	}
}

func TestPolicyRejectsAmbiguousFields(t *testing.T) {
	target := `{"environment_id":"a","url":"http://receiver.test/status","allowed_ips":["127.0.0.1/32"]}`
	for name, content := range map[string]string{
		"duplicate root":            `{"targets":[],"targets":[` + target + `]}`,
		"case variant root":         `{"targets":[],"TARGETS":[` + target + `]}`,
		"Unicode case variant root": `{"targets":[],"target\u017f":[` + target + `]}`,
		"escaped duplicate root":    `{"targets":[],"\u0074argets":[` + target + `]}`,
		"duplicate URL":             `{"targets":[{"environment_id":"a","url":"http://other.test/","url":"http://receiver.test/status","allowed_ips":["127.0.0.1/32"]}]}`,
		"case variant URL":          `{"targets":[{"environment_id":"a","url":"http://other.test/","URL":"http://receiver.test/status","allowed_ips":["127.0.0.1/32"]}]}`,
		"case variant environment":  `{"targets":[{"environment_id":"other","ENVIRONMENT_ID":"a","url":"http://receiver.test/status","allowed_ips":["127.0.0.1/32"]}]}`,
		"case variant ranges":       `{"targets":[{"environment_id":"a","url":"http://receiver.test/status","allowed_ips":["10.0.0.0/8"],"ALLOWED_IPS":["127.0.0.1/32"]}]}`,
		"unpaired surrogate":        `{"targets":[{"environment_id":"a\ud800","url":"http://receiver.test/status","allowed_ips":["127.0.0.1/32"]}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(writePolicy(t, content)); err == nil {
				t.Fatal("accepted an ambiguous policy")
			}
		})
	}
	if _, err := Load(writePolicy(t, `{"targets":[`+target+`]}`)); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
}

func TestPolicyAcceptsDocumentedMaximumTargetsAndRanges(t *testing.T) {
	allowed := make([]string, 32)
	for i := range allowed {
		allowed[i] = "127.0.0.1/32"
	}
	targets := make([]map[string]any, 100)
	for i := range targets {
		targets[i] = map[string]any{"environment_id": "a", "url": fmt.Sprintf("http://receiver.test/%d", i), "allowed_ips": allowed}
	}
	data, err := json.Marshal(map[string]any{"targets": targets})
	if err != nil || len(data) > maxPolicyBytes {
		t.Fatalf("invalid maximum-size fixture: %v", err)
	}
	policy, err := Load(writePolicy(t, string(data)))
	if err != nil || len(policy.EnvironmentURLs("a")) != 100 {
		t.Fatalf("valid policy at documented limits failed: %v", err)
	}
}

func TestBroadPublicRangesDoNotAuthorizeInternalDestinations(t *testing.T) {
	policy, err := Load(writePolicy(t, `{"targets":[{"environment_id":"a","url":"http://receiver.test/status","allowed_ips":["0.0.0.0/0","::/0"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	destination, _ := policy.Destination("a", "http://receiver.test/status")
	for _, tc := range []struct {
		ip      string
		allowed bool
	}{
		{"8.8.8.8", true},
		{"2606:4700:4700::1111", true},
		{"127.0.0.1", false},
		{"10.1.2.3", false},
		{"169.254.169.254", false},
		{"100.64.0.1", false},
		{"224.0.0.1", false},
		{"::1", false},
		{"fc00::1", false},
		{"64:ff9b::a00:1", false},
		{"2002:0a00:0001::", false},
	} {
		address := netip.MustParseAddr(tc.ip)
		if got := destination.allows(address); got != tc.allowed {
			t.Errorf("address %s: got %t, want %t", tc.ip, got, tc.allowed)
		}
	}
}

func TestDialPinsApprovedResolvedAddressAndRejectsMixedAnswers(t *testing.T) {
	policy, err := Load(writePolicy(t, `{"targets":[{"environment_id":"a","url":"http://receiver.test:8123/status","allowed_ips":["127.0.0.1/32","10.1.2.0/24"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	destination, _ := policy.Destination("a", "http://receiver.test:8123/status")
	for _, tc := range []struct {
		name    string
		ips     []net.IPAddr
		allowed bool
	}{
		{"loopback", []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, true},
		{"private", []net.IPAddr{{IP: net.ParseIP("10.1.2.9")}}, true},
		{"other private", []net.IPAddr{{IP: net.ParseIP("10.1.3.9")}}, false},
		{"metadata", []net.IPAddr{{IP: net.ParseIP("169.254.169.254")}}, false},
		{"mixed rebinding", []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}, {IP: net.ParseIP("10.1.3.9")}}, false},
		{"no addresses", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var dialed string
			lookup := func(context.Context, string) ([]net.IPAddr, error) { return tc.ips, nil }
			dial := func(_ context.Context, _, address string) (net.Conn, error) {
				dialed = address
				return nil, errors.New("synthetic dial")
			}
			_, _ = destination.dialContext(lookup, dial, nil)(context.Background(), "tcp", "receiver.test:8123")
			if tc.allowed && dialed != net.JoinHostPort(tc.ips[0].IP.String(), "8123") {
				t.Fatalf("dialed %q instead of the checked address", dialed)
			}
			if !tc.allowed && dialed != "" {
				t.Fatalf("blocked address was dialed: %q", dialed)
			}
		})
	}
}

func TestDialRechecksPolicyAfterResolution(t *testing.T) {
	policy, err := Load(writePolicy(t, `{"targets":[{"environment_id":"a","url":"http://receiver.test:8123/status","allowed_ips":["127.0.0.1/32"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	destination, _ := policy.Destination("a", "http://receiver.test:8123/status")
	lookup := func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}
	dialed := false
	dial := func(context.Context, string, string) (net.Conn, error) { dialed = true; return nil, nil }
	recheck := func(context.Context) (Destination, error) { return Destination{}, errors.New("revoked") }
	_, err = destination.dialContext(lookup, dial, recheck)(context.Background(), "tcp", "receiver.test:8123")
	if err == nil || dialed {
		t.Fatal("dial proceeded after authorization was revoked during resolution")
	}
	changedPolicy, err := Load(writePolicy(t, `{"targets":[{"environment_id":"a","url":"http://receiver.test:8123/status","allowed_ips":["10.0.0.0/8"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	changed, _ := changedPolicy.Destination("a", "http://receiver.test:8123/status")
	recheck = func(context.Context) (Destination, error) { return changed, nil }
	_, err = destination.dialContext(lookup, dial, recheck)(context.Background(), "tcp", "receiver.test:8123")
	if err == nil || dialed {
		t.Fatal("dial proceeded after the approved address range changed")
	}
}
