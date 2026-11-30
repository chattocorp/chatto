package http_server

import (
	"fmt"
	"net/netip"
	"strings"
)

// validateTrustedProxies rejects a proxy list that Gin must not get: an entry
// that is not an IP address or a CIDR prefix, and an IPv4-mapped prefix that
// is wider than the IPv4 address space. Gin applies the list; see
// SetTrustedProxies in NewHTTPServer.
func validateTrustedProxies(entries []string) error {
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			if _, addrErr := netip.ParseAddr(entry); addrErr != nil {
				return fmt.Errorf("invalid trusted proxy %q: expected IP address or CIDR", entry)
			}
			continue
		}
		if prefix.Addr().Is4In6() && prefix.Bits() < 96 {
			return fmt.Errorf("invalid trusted proxy %q: IPv4-mapped CIDR prefix must be at least /96", entry)
		}
	}
	return nil
}
