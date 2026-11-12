// Package websession manages local sign-in and authenticated request contexts.
package websession

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

func secureOrigin(raw string, allowInsecureHTTP bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("must be an absolute URL without user info, query, or fragment")
	}
	if u.Path != "" && u.Path != "/" {
		return nil, errors.New("must be an origin without a path")
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	loopback := strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
	if u.Scheme != "https" && !(u.Scheme == "http" && (loopback || allowInsecureHTTP)) {
		return nil, errors.New("must use HTTPS except on localhost")
	}
	return u, nil
}
