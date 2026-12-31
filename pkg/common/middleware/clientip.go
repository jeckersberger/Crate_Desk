package middleware

import (
	"net"
	"net/http"
	"strings"
)

// ClientIP returns the address of the caller for quotas, sessions and logs.
//
// X-Forwarded-For counts only when the connection comes from the internal
// network, that is from the gateway. The gateway replaces headers sent by the
// caller unless the sender is one of its trusted proxies. The entries are read
// from the right, because everything further left may be invented; the first
// public address is the caller. Without one, the gateway's own entry is used.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer := net.ParseIP(host)
	if peer == nil || !internalIP(peer) {
		return host
	}
	entries := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	nearest := ""
	for i := len(entries) - 1; i >= 0; i-- {
		ip := net.ParseIP(strings.TrimSpace(entries[i]))
		if ip == nil {
			break
		}
		if nearest == "" {
			nearest = ip.String()
		}
		if !internalIP(ip) {
			return ip.String()
		}
	}
	if nearest != "" {
		return nearest
	}
	return host
}

// SharedAddress reports whether an address may stand for many people: internal
// addresses are often those of a tunnel or container network, not of a device.
func SharedAddress(address string) bool {
	ip := net.ParseIP(address)
	return ip == nil || internalIP(ip)
}

// ClientNetwork is the key for quotas. A single IPv6 connection owns a whole
// /64 network, so its addresses count together.
func ClientNetwork(address string) string {
	ip := net.ParseIP(address)
	if ip == nil || ip.To4() != nil {
		return address
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

func internalIP(ip net.IP) bool {
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
}
