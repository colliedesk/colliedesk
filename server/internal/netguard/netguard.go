// Package netguard keeps server-side fetches of URLs taken from outside data (an importer's source
// system, a customer's email) away from the host's own network and cloud metadata services.
package netguard

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"syscall"
)

// ErrBlockedAddress is returned when a connection would reach a non-public address.
var ErrBlockedAddress = errors.New("refusing to connect to a private, loopback or link-local address")

// reservedNetworks are special-purpose ranges that net.IP methods do not
// cover: CGNAT, benchmarking, IETF protocol assignments, the former class E,
// NAT64 (which can embed any IPv4 address, including private ones), 6to4,
// Teredo and documentation prefixes, the deprecated IPv4-compatible ::/96, site-local fec0::/10 and the
// discard prefix 100::/64.
var reservedNetworks = func() []*net.IPNet {
	var networks []*net.IPNet
	for _, cidr := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4",
		"64:ff9b::/96", "64:ff9b:1::/48", "2002::/16", "2001::/32", "2001:db8::/32",
		"::/96", "fec0::/10", "100::/64"} {
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			panic(err)
		}
		networks = append(networks, network)
	}
	return networks
}()

// Blocked says whether ip is loopback, private (RFC 1918, and fc00::/7 which holds fd00:ec2::254),
// link-local (169.254.169.254), multicast, unspecified or in one of the reserved ranges above.
func Blocked(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return true
	}
	for _, network := range reservedNetworks {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

// Control is a net.Dialer Control function. It runs after DNS resolution on every connection,
// including each redirect hop, so a name that resolves (or later re-resolves) to a blocked address
// cannot be dialled. Addresses in allow ("host:port") pass; tests use that for a local server.
func Control(allow map[string]bool) func(network, address string, c syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		if allow[address] {
			return nil
		}
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return fmt.Errorf("%w: %s", ErrBlockedAddress, address)
		}
		ip := net.ParseIP(host)
		if ip == nil || Blocked(ip) {
			return fmt.Errorf("%w: %s", ErrBlockedAddress, host)
		}
		return nil
	}
}

// CheckURL says why an address a workspace typed may not be dialled: it names a private or loopback
// address or localhost (blocked), or is not https (insecure). It catches what is plain in the address
// before anything is saved; Control checks the address again at every connection, after DNS.
func CheckURL(parsed *url.URL) (blocked, insecure bool) {
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	blocked = (ip != nil && Blocked(ip)) || strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost")
	return blocked, parsed.Scheme != "https"
}

// PublicOrigin says whether origin (a server's APP_ORIGIN) is an address a person on the internet can open:
// http or https, a host that is not localhost (nor a .localhost name) and not an address Blocked lists.
// The default http://localhost:8080 of a server nobody configured is not one.
func PublicOrigin(origin string) bool {
	parsed, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil && Blocked(ip) {
		return false
	}
	return true
}

// LinkableOrigin says whether a link to origin can be sent to a customer: a public origin, or, when the
// operator runs the server on a network of its own (privateNetwork), an address on that network the
// customers there can open. Never this machine itself (localhost, a loopback or unspecified address): no
// customer opens it, whatever the network (an end-to-end build allows it, e2e_origin.go).
func LinkableOrigin(origin string, privateNetwork bool) bool {
	if PublicOrigin(origin) {
		return true
	}
	parsed, err := url.Parse(strings.TrimSpace(origin))
	if !privateNetwork || err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	ip := net.ParseIP(host)
	local := host == "localhost" || strings.HasSuffix(host, ".localhost") || (ip != nil && (ip.IsLoopback() || ip.IsUnspecified()))
	return !local || e2eLoopbackOrigin
}
