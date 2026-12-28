package routeros

import (
	"fmt"
	"strings"
)

// validateL2tpClients takes an address, or a network with its length. RouterOS refuses an IPv4 network with bits of a
// host in it and one with a netmask, and makes 2001:db8::/64 of 2001:db8::77/64 (measured on 7.24.8, 7.25.3 and 7.26rc4).
func validateL2tpClients(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	network, negated, ok := parseNetwork(v)
	_, length, _ := strings.Cut(v, "/")
	switch {
	case !ok || negated || strings.Contains(length, "."):
		return nil, []error{fmt.Errorf("%s = %q must be an IP address, or a network such as 192.0.2.0/24 or 2001:db8::/64", k, v)}
	case network.Addr().Is4() && network.Masked() != network:
		return nil, []error{fmt.Errorf("%s = %q has bits of a host, which RouterOS refuses: write %q", k, v, network.Masked())}
	}
	return nil, nil
}
