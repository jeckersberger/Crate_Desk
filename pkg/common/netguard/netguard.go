// Package netguard restricts outgoing connections whose host is chosen by a
// user (for example mail servers) to public addresses. The check runs on the
// already resolved address right before connecting, so DNS rebinding cannot
// redirect a connection to an internal service.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"syscall"
	"time"
)

// ErrBlocked is returned when a host resolves to an address that is not allowed.
var ErrBlocked = errors.New("destination address is not allowed")

// Special-purpose ranges that net/netip does not classify itself.
var reserved = mustPrefixes(
	"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24",
	"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
	"::/8", // includes IPv4-compatible (::7f00:1) and translated (64:ff9b::) addresses
	"100::/64", "2001::/23", "2001:db8::/32", "2002::/16", "fec0::/10",
)

// Guard dials TCP connections to public addresses and explicitly allowed networks.
type Guard struct {
	allowed []netip.Prefix
	timeout time.Duration
}

// New parses a comma-separated list of networks (CIDR or single addresses)
// that may be reached although they are private. An empty list allows none.
func New(allowedNetworks string, timeout time.Duration) (*Guard, error) {
	guard := &Guard{timeout: timeout}
	for _, raw := range strings.Split(allowedNetworks, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			addr, addrErr := netip.ParseAddr(raw)
			if addrErr != nil {
				return nil, fmt.Errorf("invalid allowed network %q", raw)
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		guard.allowed = append(guard.allowed, prefix.Masked())
	}
	return guard, nil
}

// Allowed reports whether the address may be contacted.
func (g *Guard) Allowed(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	for _, prefix := range g.allowed {
		if prefix.Contains(addr) {
			return true
		}
	}
	if !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return false
	}
	for _, prefix := range reserved {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

// DialContext connects like net.Dialer but refuses addresses that are not allowed.
func (g *Guard) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	dialer := &net.Dialer{
		Timeout: g.timeout,
		Control: func(_, resolved string, _ syscall.RawConn) error {
			target, err := netip.ParseAddrPort(resolved)
			if err != nil || !g.Allowed(target.Addr()) {
				return ErrBlocked
			}
			return nil
		},
	}
	return dialer.DialContext(ctx, network, address)
}

func mustPrefixes(values ...string) []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		prefixes = append(prefixes, netip.MustParsePrefix(value))
	}
	return prefixes
}
