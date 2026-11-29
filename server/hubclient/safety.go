package hubclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
)

// Everything a home server learns from the network (peer URLs, error messages) comes from strangers. These helpers keep it
// from turning the server against its own network or its owner's log.

// privateSuffixes are hostnames that only mean something inside a home or company network (as in the directory's check).
var privateSuffixes = []string{".local", ".lan", ".home", ".internal", ".intranet", ".corp", ".localdomain", ".home.arpa", ".localhost", ".test", ".invalid", ".example"}

// IsPublicShareURL says whether a peer's share URL may be used. Two forms:
//   - https://host[:port][/path], where host is a public DNS name (not localhost or a home-network name) or a public IP;
//   - quic://IP:port, a public IP with a port and nothing else (the peer protocol over QUIC, hub design section 5.3).
//
// No domain name is needed: peers are identified by their keys. The directory checks the same; this is checked again in
// case it did not, and PeerHTTPClient checks the address actually dialled.
func IsPublicShareURL(s string) bool {
	u, err := url.Parse(s)
	if err != nil || len(s) > 300 || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return false
	}

	host := strings.ToLower(u.Hostname())

	if u.Scheme == "quic" {
		port, err := strconv.Atoi(u.Port())

		return err == nil && port >= 1 && port <= 65535 && (u.Path == "" || u.Path == "/") && isPublicIPLiteral(host)
	}

	if u.Scheme != "https" {
		return false
	}

	if _, err := netip.ParseAddr(host); err == nil {
		return isPublicIPLiteral(host)
	}

	if host == "" || host == "localhost" || !strings.Contains(host, ".") || strings.HasPrefix(host, "0x") {
		return false
	}

	if strings.Trim(host, "0123456789.") == "" {
		return false // all digits and dots: an IP address in some spelling
	}

	for _, p := range privateSuffixes {
		if strings.HasSuffix(host, p) {
			return false
		}
	}

	for _, r := range host {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-') {
			return false
		}
	}

	return true
}

// isPublicIPLiteral says whether a URL host is a public IP written plainly: four decimal parts for IPv4 (netip refuses
// leading zeros and short forms such as 127.1), or an IPv6 global unicast address (2000::/3, which also refuses IPv4-mapped
// addresses), and public by IsPublicAddr. Mirrors isPublicIpLiteral in the directory.
func isPublicIPLiteral(host string) bool {
	a, err := netip.ParseAddr(host)
	if err != nil || a.Zone() != "" {
		return false
	}

	if a.Is6() && !globalUnicast.Contains(a) {
		return false
	}

	return IsPublicAddr(a)
}

var globalUnicast = netip.MustParsePrefix("2000::/3")

// IsPublicAddr says whether an address is on the public internet: not loopback, private (RFC 1918, fc00::/7), link-local,
// carrier-grade NAT (100.64/10), multicast, unspecified or otherwise reserved.
func IsPublicAddr(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsInterfaceLocalMulticast() || a.IsMulticast() || a.IsUnspecified() {
		return false
	}

	for _, p := range reservedPrefixes {
		if p.Contains(a) {
			return false
		}
	}

	return true
}

var reservedPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24",
		"240.0.0.0/4", "255.255.255.255/32", "64:ff9b:1::/48", "100::/64", "2001:db8::/32", "2001:2::/48",
	} {
		out = append(out, netip.MustParsePrefix(s))
	}

	return out
}()

// ErrNotPublic is returned when a peer's address is inside a private network.
var ErrNotPublic = errors.New("the peer's address is not a public internet address")

// PeerHTTPClient is the HTTP client for talking to other home servers. It only connects to public addresses, checked on
// the address actually dialled (after DNS), so a peer whose name resolves to a router or NAS on this LAN, at first or
// later (DNS rebinding), is refused. It follows no redirects and gives up after timeout.
func PeerHTTPClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || !IsPublicAddr(ap.Addr()) {
				return fmt.Errorf("%w: %s", ErrNotPublic, address)
			}

			return nil
		},
	}

	tr := &http.Transport{
		Proxy:                  nil, // never through a proxy that could reach the LAN on the peer's behalf
		DialContext:            func(ctx context.Context, n, a string) (net.Conn, error) { return dialer.DialContext(ctx, n, a) },
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  20 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
		MaxIdleConnsPerHost:    2,
	}

	return &http.Client{Transport: tr, Timeout: timeout, CheckRedirect: noRedirects}
}

// noRedirects stops a client from following a redirect: a signed request must not be forwarded to another host, and a peer
// must not bounce a fetch to somewhere else.
func noRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// clean makes text from the network safe for one log line: control characters (line breaks, terminal escapes) become
// spaces, and it is cut to max characters.
func clean(s string, max int) string {
	out := []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == ' ' || r == ' ' {
			return ' '
		}

		return r
	}, s))

	if len(out) > max {
		return string(out[:max]) + "..."
	}

	return string(out)
}
