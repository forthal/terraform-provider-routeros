package routeros

import (
	"fmt"
	"net"
	"net/netip"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// multicastGroup is a group as RouterOS writes it: an IP address in its short form, or a MAC address in capitals.
func multicastGroup(s string) (group string, multicast bool) {
	if a, err := netip.ParseAddr(s); err == nil {
		return a.String(), a.IsMulticast()
	}
	if a, err := net.ParseMAC(normalizeMac(s)); err == nil && len(a) == 6 {
		return normalizeMac(s), a[0]&1 == 1
	}
	return "", false
}

func multicastGroupEqual(_, old, new string, _ *schema.ResourceData) bool {
	o, ok := multicastGroup(old)
	n, okNew := multicastGroup(new)
	return ok && okNew && o == n
}

func validateMulticastGroup(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	if _, ok := multicastGroup(v); !ok {
		return nil, []error{fmt.Errorf("%s: %q is no multicast group: an IPv4 address of 224.0.0.0/4, an IPv6 address of "+
			"ff00::/8, or a MAC address whose first byte is odd, such as 01:00:5E:00:00:01", k, v)}
	}
	return nil, nil
}
