// Package callbackpolicy restricts scoped callback destinations to administrator-approved addresses.
package callbackpolicy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/tools"
)

// MaxPolicyBytes bounds operator and workspace-managed receiver policies.
const MaxPolicyBytes = 65536

// Policy is an immutable snapshot of the configured environment destinations.
type Policy struct{ targets map[targetKey]Destination }

type targetKey struct{ environmentID, rawURL string }

// Destination is a single URL and the ranges to which it may resolve.
type Destination struct {
	rawURL string
	host   string
	port   string
	ranges []netip.Prefix
}

type policyFile struct {
	Targets []struct {
		EnvironmentID string   `json:"environment_id"`
		URL           string   `json:"url"`
		AllowedIPs    []string `json:"allowed_ips"`
	} `json:"targets"`
}

// Load reads and validates a bounded administrator-managed policy file.
func Load(path string) (Policy, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return Policy{}, errors.New("callback policy must be a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return Policy{}, fmt.Errorf("read callback policy: %w", err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, MaxPolicyBytes+1))
	if err != nil || len(data) > MaxPolicyBytes {
		return Policy{}, errors.New("callback policy cannot be read or is too large")
	}
	return Parse(data)
}

// Parse validates a policy document without reading or resolving any destination.
func Parse(data []byte) (Policy, error) {
	if len(data) > MaxPolicyBytes || qa.ValidateStrictJSON(context.Background(), data, MaxPolicyBytes) != nil {
		return Policy{}, errors.New("invalid callback policy JSON")
	}
	// The struct decoder also matches field names case-insensitively. A policy
	// has one root field and at most three fields per target, so additional case
	// variants must be rejected before they can override an approval.
	var shape map[string][]map[string]json.RawMessage
	if json.Unmarshal(data, &shape) != nil || len(shape) != 1 {
		return Policy{}, errors.New("invalid callback policy fields")
	}
	for _, targets := range shape {
		for _, target := range targets {
			if len(target) > 3 {
				return Policy{}, errors.New("invalid callback policy fields")
			}
		}
	}
	var input policyFile
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return Policy{}, errors.New("invalid callback policy JSON")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Policy{}, errors.New("callback policy must contain one JSON object")
	}
	if input.Targets == nil || len(input.Targets) > 100 {
		return Policy{}, errors.New("invalid callback targets")
	}
	result := Policy{targets: make(map[targetKey]Destination, len(input.Targets))}
	for _, target := range input.Targets {
		if target.EnvironmentID == "" || len(target.EnvironmentID) > 128 || strings.TrimSpace(target.EnvironmentID) != target.EnvironmentID {
			return Policy{}, errors.New("invalid callback environment")
		}
		key := targetKey{environmentID: target.EnvironmentID, rawURL: target.URL}
		if _, exists := result.targets[key]; exists {
			return Policy{}, errors.New("duplicate callback target")
		}
		destination, err := parseDestination(target.URL, target.AllowedIPs)
		if err != nil {
			return Policy{}, err
		}
		result.targets[key] = destination
	}
	return result, nil
}

func parseDestination(raw string, allowed []string) (Destination, error) {
	parsed, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || strings.TrimSpace(raw) != raw ||
		parsed == nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Opaque != "" || parsed.Hostname() == "" || parsed.User != nil || strings.Contains(raw, "#") ||
		strings.Contains(parsed.Hostname(), "%") || len(allowed) == 0 || len(allowed) > 32 {
		return Destination{}, errors.New("invalid callback destination")
	}
	for _, r := range parsed.Hostname() {
		if r > 127 {
			return Destination{}, errors.New("callback hostname must use ASCII")
		}
	}
	port := parsed.Port()
	if port == "" {
		port = "80"
		if parsed.Scheme == "https" {
			port = "443"
		}
	} else if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return Destination{}, errors.New("invalid callback port")
	}
	destination := Destination{rawURL: raw, host: parsed.Hostname(), port: port}
	for _, entry := range allowed {
		prefix, err := netip.ParsePrefix(entry)
		if err != nil || prefix.Addr().Is4In6() || prefix.Addr().Zone() != "" {
			return Destination{}, errors.New("invalid callback address range")
		}
		destination.ranges = append(destination.ranges, prefix.Masked())
	}
	return destination, nil
}

// Destination returns the approved destination only for an exact environment and URL match.
func (p Policy) Destination(environmentID, rawURL string) (Destination, bool) {
	destination, ok := p.targets[targetKey{environmentID: environmentID, rawURL: rawURL}]
	return destination, ok
}

// EnvironmentURLs returns the approved URLs for one environment in stable order.
func (p Policy) EnvironmentURLs(environmentID string) []string {
	var urls []string
	for key := range p.targets {
		if key.environmentID == environmentID {
			urls = append(urls, key.rawURL)
		}
	}
	sort.Strings(urls)
	return urls
}

var localRanges = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("::1/128"), netip.MustParsePrefix("fc00::/7"),
}

func (d Destination) allows(address netip.Addr) bool {
	address = address.Unmap()
	if !address.IsValid() || address.Zone() != "" {
		return false
	}
	local := address.IsLoopback() || address.IsPrivate()
	if !local && tools.IsInternalIP(net.IP(address.AsSlice())) {
		return false
	}
	for _, allowed := range d.ranges {
		if !allowed.Contains(address) {
			continue
		}
		if !local {
			return true
		}
		// Broad public ranges cannot implicitly opt in to private or loopback destinations.
		for _, block := range localRanges {
			if block.Contains(address) && allowed.Bits() >= block.Bits() && block.Contains(allowed.Addr()) {
				return true
			}
		}
	}
	return false
}

// DialContextRechecked revalidates authorization and destination ranges after DNS resolution.
func (d Destination) DialContextRechecked(ctx context.Context, network, address string, recheck func(context.Context) (Destination, error)) (net.Conn, error) {
	return d.dialContext(net.DefaultResolver.LookupIPAddr, (&net.Dialer{}).DialContext, recheck)(ctx, network, address)
}

func (d Destination) dialContext(
	lookup func(context.Context, string) ([]net.IPAddr, error),
	dial func(context.Context, string, string) (net.Conn, error),
	recheck func(context.Context) (Destination, error),
) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil || !strings.EqualFold(host, d.host) || port != d.port || (network != "tcp" && network != "tcp4" && network != "tcp6") {
			return nil, errors.New("callback address does not match policy")
		}
		ips, err := lookup(ctx, host)
		if err != nil || len(ips) == 0 {
			return nil, errors.New("callback destination could not be resolved")
		}
		for _, ip := range ips {
			address, ok := netip.AddrFromSlice(ip.IP)
			if !ok || ip.Zone != "" || !d.allows(address) {
				return nil, errors.New("callback address is not permitted")
			}
		}
		if recheck != nil {
			current, err := recheck(ctx)
			if err != nil {
				return nil, err
			}
			if current.rawURL != d.rawURL || current.host != d.host || current.port != d.port {
				return nil, errors.New("callback destination authorization changed")
			}
			for _, ip := range ips {
				address, _ := netip.AddrFromSlice(ip.IP)
				if !current.allows(address) {
					return nil, errors.New("callback address authorization changed")
				}
			}
		}
		return dial(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
	}
}
